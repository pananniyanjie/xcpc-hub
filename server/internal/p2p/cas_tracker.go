package p2p

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"xcpc-hub/server/internal/storage"
)

type ChunkMeta struct {
	Index  int    `json:"index"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

type FileEntry struct {
	RelPath string      `json:"rel_path"`
	Size    int64       `json:"size"`
	SHA256  string      `json:"sha256"`
	Chunks  []ChunkMeta `json:"chunks"`
}

type PackageManifest struct {
	AppID       string      `json:"app_id"`
	Version     string      `json:"version"`
	Platform    string      `json:"platform"`
	EntryExe    string      `json:"entry_exe"`
	TotalSize   int64       `json:"total_size"`
	ChunkSize   int         `json:"chunk_size"`
	Files       []FileEntry `json:"files"`
	PublishedAt string      `json:"published_at"`
	Signature   string      `json:"signature"`
}

type PeerNode struct {
	ClientID   string          `json:"client_id"`
	SubnetCIDR string          `json:"subnet_cidr"`
	RoomID     string          `json:"room_id"`
	PeerURL    string          `json:"peer_url"` // e.g. http://192.168.30.12:19527
	Chunks     map[string]bool `json:"-"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

type Metrics struct {
	OriginDownloads int64   `json:"origin_downloads"`
	PeerRedirects   int64   `json:"peer_redirects"`
	P2PHitRatio     float64 `json:"p2p_hit_ratio"`
	ActivePeers     int     `json:"active_peers"`
}

type Manager struct {
	mu                  sync.RWMutex
	store               *storage.Store
	chunksDir           string
	chunkSize           int
	maxSeedersPerSubnet int
	signKey             []byte
	peers               map[string]*PeerNode
	subnetActiveOrigin  map[string]int
	originDownloads     atomic.Int64
	peerRedirects       atomic.Int64
}

func NewManager(store *storage.Store, dataDir string, chunkSize, maxSeeders int, signSecret string) (*Manager, error) {
	chunksDir := filepath.Join(dataDir, "cas_chunks")
	if err := os.MkdirAll(chunksDir, 0755); err != nil {
		return nil, err
	}
	if chunkSize <= 0 {
		chunkSize = 2 * 1024 * 1024
	}
	if maxSeeders <= 0 {
		maxSeeders = 2
	}
	return &Manager{
		store:               store,
		chunksDir:           chunksDir,
		chunkSize:           chunkSize,
		maxSeedersPerSubnet: maxSeeders,
		signKey:             []byte(signSecret),
		peers:               make(map[string]*PeerNode),
		subnetActiveOrigin:  make(map[string]int),
	}, nil
}

// PublishDirectory slices an application directory into content-addressed chunks and stores a signed manifest.
func (m *Manager) PublishDirectory(appID, version, platform, entryExe, srcDir string) (*PackageManifest, error) {
	var files []FileEntry
	var totalSize int64

	err := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)

		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		fileHasher := sha256.New()
		buf := make([]byte, m.chunkSize)
		var chunks []ChunkMeta
		idx := 0
		for {
			n, rerr := f.Read(buf)
			if n > 0 {
				slice := buf[:n]
				fileHasher.Write(slice)
				cSum := sha256.Sum256(slice)
				cHex := hex.EncodeToString(cSum[:])
				chunkPath := filepath.Join(m.chunksDir, cHex)
				if _, statErr := os.Stat(chunkPath); os.IsNotExist(statErr) {
					if werr := os.WriteFile(chunkPath, slice, 0644); werr != nil {
						return werr
					}
				}
				chunks = append(chunks, ChunkMeta{Index: idx, SHA256: cHex, Size: n})
				idx++
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				return rerr
			}
		}

		files = append(files, FileEntry{
			RelPath: rel,
			Size:    info.Size(),
			SHA256:  hex.EncodeToString(fileHasher.Sum(nil)),
			Chunks:  chunks,
		})
		totalSize += info.Size()
		return nil
	})
	if err != nil {
		return nil, err
	}

	manifest := &PackageManifest{
		AppID:       appID,
		Version:     version,
		Platform:    platform,
		EntryExe:    entryExe,
		TotalSize:   totalSize,
		ChunkSize:   m.chunkSize,
		Files:       files,
		PublishedAt: time.Now().Format(time.RFC3339),
	}
	manifest.Signature = m.signManifest(manifest)

	raw, _ := json.Marshal(manifest)
	_, err = m.store.DB.Exec(`
		INSERT INTO cas_manifests (app_id, version, platform, entry_exe, total_size, manifest_json, published_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(app_id, version) DO UPDATE SET
			platform=excluded.platform, entry_exe=excluded.entry_exe,
			total_size=excluded.total_size, manifest_json=excluded.manifest_json, published_at=excluded.published_at
	`, appID, version, platform, entryExe, totalSize, string(raw), manifest.PublishedAt)
	if err != nil {
		return nil, err
	}
	return manifest, nil
}

func (m *Manager) GetLatestManifest(appID string) (*PackageManifest, error) {
	var raw string
	err := m.store.DB.QueryRow(`
		SELECT manifest_json FROM cas_manifests WHERE app_id = ? ORDER BY published_at DESC LIMIT 1
	`, appID).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var out PackageManifest
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (m *Manager) ListLatestPackages() ([]PackageManifest, error) {
	rows, err := m.store.DB.Query(`
		SELECT m.manifest_json
		FROM cas_manifests m
		INNER JOIN (
			SELECT app_id, MAX(published_at) AS max_pub
			FROM cas_manifests GROUP BY app_id
		) latest ON m.app_id = latest.app_id AND m.published_at = latest.max_pub
		ORDER BY m.app_id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []PackageManifest
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err == nil {
			var pm PackageManifest
			if json.Unmarshal([]byte(raw), &pm) == nil {
				list = append(list, pm)
			}
		}
	}
	return list, nil
}

func (m *Manager) AnnouncePeer(clientID, subnetCIDR, roomID, peerURL string, chunkHashes []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.peers[clientID]
	if !ok {
		p = &PeerNode{ClientID: clientID, Chunks: make(map[string]bool)}
		m.peers[clientID] = p
	}
	p.SubnetCIDR = subnetCIDR
	p.RoomID = roomID
	p.PeerURL = peerURL
	p.UpdatedAt = time.Now()
	for _, h := range chunkHashes {
		p.Chunks[h] = true
	}
}

// QueryPeersForChunk returns LAN peer URLs in the same subnet or room that already hold chunkSHA256.
func (m *Manager) QueryPeersForChunk(requesterID, subnetCIDR, roomID, chunkSHA256 string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cutoff := time.Now().Add(-2 * time.Minute)
	var peers []string
	for id, p := range m.peers {
		if id == requesterID || p.UpdatedAt.Before(cutoff) || p.PeerURL == "" {
			continue
		}
		sameScope := (subnetCIDR != "" && p.SubnetCIDR == subnetCIDR) || (roomID != "" && p.RoomID == roomID)
		if sameScope && p.Chunks[chunkSHA256] {
			peers = append(peers, fmt.Sprintf("%s/chunks/%s", p.PeerURL, chunkSHA256))
		}
	}
	if len(peers) > 0 {
		m.peerRedirects.Add(1)
	}
	return peers
}

func (m *Manager) AcquireSeederSlot(subnetKey string) bool {
	if subnetKey == "" {
		subnetKey = "default"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.subnetActiveOrigin[subnetKey] >= m.maxSeedersPerSubnet {
		return false
	}
	m.subnetActiveOrigin[subnetKey]++
	m.originDownloads.Add(1)
	return true
}

func (m *Manager) ReleaseSeederSlot(subnetKey string) {
	if subnetKey == "" {
		subnetKey = "default"
	}
	m.mu.Lock()
	if m.subnetActiveOrigin[subnetKey] > 0 {
		m.subnetActiveOrigin[subnetKey]--
	}
	m.mu.Unlock()
}

func (m *Manager) ChunkFilePath(sha256Hex string) string {
	return filepath.Join(m.chunksDir, filepath.Base(sha256Hex))
}

func (m *Manager) Stats() Metrics {
	orig := m.originDownloads.Load()
	peer := m.peerRedirects.Load()
	total := orig + peer
	ratio := 0.0
	if total > 0 {
		ratio = float64(peer) * 100.0 / float64(total)
	}
	m.mu.RLock()
	cutoff := time.Now().Add(-2 * time.Minute)
	active := 0
	for _, p := range m.peers {
		if p.UpdatedAt.After(cutoff) {
			active++
		}
	}
	m.mu.RUnlock()
	return Metrics{
		OriginDownloads: orig,
		PeerRedirects:   peer,
		P2PHitRatio:     ratio,
		ActivePeers:     active,
	}
}

func (m *Manager) signManifest(pm *PackageManifest) string {
	mac := hmac.New(sha256.New, m.signKey)
	mac.Write([]byte(fmt.Sprintf("%s|%s|%d|%s|%s", pm.AppID, pm.Version, pm.TotalSize, pm.PublishedAt, pm.EntryExe)))
	for _, f := range pm.Files {
		mac.Write([]byte(f.RelPath + ":" + f.SHA256))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// GetManifest 读取指定版本的清单。
func (m *Manager) GetManifest(appID, version string) (*PackageManifest, error) {
	var raw string
	if err := m.store.DB.QueryRow(`SELECT manifest_json FROM cas_manifests WHERE app_id = ? AND version = ?`, appID, version).Scan(&raw); err != nil {
		return nil, err
	}
	var out PackageManifest
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type servedSample struct {
	at time.Time
	n  int64
}

var (
	servedMu  sync.Mutex
	servedLog []servedSample
)

// RecordServed 记录服务器直接发出的分片字节数，用于统计下载速率。
func (m *Manager) RecordServed(n int64) {
	servedMu.Lock()
	defer servedMu.Unlock()
	now := time.Now()
	servedLog = append(servedLog, servedSample{now, n})
	cut := 0
	for cut < len(servedLog) && now.Sub(servedLog[cut].at) > time.Minute {
		cut++
	}
	servedLog = servedLog[cut:]
}

// RecentRate 返回最近 30 秒服务器发出的平均字节速率（B/s）。
func (m *Manager) RecentRate() float64 {
	servedMu.Lock()
	defer servedMu.Unlock()
	var sum int64
	for _, s := range servedLog {
		if time.Since(s.at) <= 30*time.Second {
			sum += s.n
		}
	}
	return float64(sum) / 30
}

// PeersByRoom 返回最近 2 分钟内活跃、可供同机房下载的缓存节点数（按机房）。
func (m *Manager) PeersByRoom() map[string]int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cutoff := time.Now().Add(-2 * time.Minute)
	out := map[string]int{}
	for _, p := range m.peers {
		if p.UpdatedAt.After(cutoff) && p.PeerURL != "" && len(p.Chunks) > 0 {
			out[p.RoomID]++
		}
	}
	return out
}
