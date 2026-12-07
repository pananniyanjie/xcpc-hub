package api

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// 05 §21 客户端分发：发布新版本（上传安装包 → 版本号与更新说明 → 推送范围），各机房更新进度。
// 安装包切成分片后由服务器和同机房已更新的机器共同分发（局域网分发）。

type distApp struct {
	ID, Name, ClientType string
}

var distApps = []distApp{
	{"exam-client", "考试端", "exam"},
	{"balloon-client", "气球端", "balloon_printer"},
	{"print-client", "代码打印端", "code_printer"},
	{"launcher", "启动器", ""},
}

func distAppByID(id string) *distApp {
	for i := range distApps {
		if distApps[i].ID == id {
			return &distApps[i]
		}
	}
	return nil
}

type clientRelease struct {
	AppID       string   `json:"app_id"`
	Version     string   `json:"version"`
	Notes       string   `json:"notes"`
	Scope       string   `json:"scope"`
	RoomIDs     []string `json:"room_ids"`
	PublishedBy string   `json:"published_by"`
	PublishedAt string   `json:"published_at"`
	TotalSize   int64    `json:"total_size"`
	FileCount   int      `json:"file_count"`
}

func (s *Server) listReleases(appID string) []clientRelease {
	out := []clientRelease{}
	rows, err := s.Store.DB.Query(`SELECT r.app_id, r.version, r.notes, r.scope, r.room_ids, r.published_by, r.published_at, COALESCE(m.total_size,0), COALESCE(m.manifest_json,'')
		FROM client_releases r LEFT JOIN cas_manifests m ON m.app_id=r.app_id AND m.version=r.version
		WHERE r.app_id = ? ORDER BY r.published_at DESC`, appID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c clientRelease
		var rooms, mj string
		if rows.Scan(&c.AppID, &c.Version, &c.Notes, &c.Scope, &rooms, &c.PublishedBy, &c.PublishedAt, &c.TotalSize, &mj) != nil {
			continue
		}
		_ = json.Unmarshal([]byte(rooms), &c.RoomIDs)
		if c.RoomIDs == nil {
			c.RoomIDs = []string{}
		}
		var m struct {
			Files []any `json:"files"`
		}
		_ = json.Unmarshal([]byte(mj), &m)
		c.FileCount = len(m.Files)
		out = append(out, c)
	}
	return out
}

// releaseForRoom 选出某机房应安装的版本：最新的“全部”版本，或包含该机房的灰度版本（取较新者）。
func (s *Server) releaseForRoom(appID, roomID string) string {
	for _, c := range s.listReleases(appID) {
		if c.Scope != "rooms" {
			return c.Version
		}
		for _, r := range c.RoomIDs {
			if r == roomID && roomID != "" {
				return c.Version
			}
		}
	}
	return ""
}

// handleGetP2PManifest 启动器拉取清单。若发布记录带灰度范围，按请求的 room_id（或来源 IP 对应的设备机房）选择版本。
func (s *Server) handleGetP2PManifest(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("appId")
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM client_releases WHERE app_id = ?`, appID).Scan(&n)
	if n > 0 {
		room := r.URL.Query().Get("room_id")
		if room == "room_default" {
			room = ""
		}
		// 机房优先取启动器上报的 room_id，其次按设备编号查，最后按来源 IP 反查
		if cid := r.URL.Query().Get("client_id"); room == "" && cid != "" {
			_ = s.Store.DB.QueryRow(`SELECT room_id FROM devices WHERE client_id = ? AND room_id != ''`, cid).Scan(&room)
		}
		if room == "" {
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				ip = r.RemoteAddr
			}
			_ = s.Store.DB.QueryRow(`SELECT room_id FROM devices WHERE ip_addr = ? AND room_id != '' ORDER BY last_seen_at DESC LIMIT 1`, ip).Scan(&room)
		}
		if v := s.releaseForRoom(appID, room); v != "" {
			if pm, err := s.P2PMgr.GetManifest(appID, v); err == nil {
				respondJSON(w, http.StatusOK, pm)
				return
			}
		}
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "本机房暂无可用版本"})
		return
	}
	pm, err := s.P2PMgr.GetLatestManifest(appID)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "manifest not published yet"})
		return
	}
	respondJSON(w, http.StatusOK, pm)
}

// handleDistributionState GET /api/v1/distribution?contest_id=
func (s *Server) handleDistributionState(w http.ResponseWriter, r *http.Request) {
	type roomRow struct {
		RoomID  string `json:"room_id"`
		Name    string `json:"name"`
		Target  string `json:"target"`
		Total   int    `json:"total"`
		Updated int    `json:"updated"`
		Online  int    `json:"online"`
		Peers   int    `json:"peers"`
	}
	peers := s.P2PMgr.PeersByRoom()
	type roomInfo struct{ id, name string }
	rooms := []roomInfo{}
	if rs, err := s.Store.DB.Query(`SELECT id, name FROM rooms ORDER BY name`); err == nil {
		for rs.Next() {
			var x roomInfo
			if rs.Scan(&x.id, &x.name) == nil {
				rooms = append(rooms, x)
			}
		}
		rs.Close()
	}
	onlineCut := time.Now().Add(-90 * time.Second).Format(time.RFC3339)
	apps := []map[string]any{}
	for _, a := range distApps {
		rels := s.listReleases(a.ID)
		var latest any
		if len(rels) > 0 {
			latest = rels[0]
		} else if pm, err := s.P2PMgr.GetLatestManifest(a.ID); err == nil {
			// 早期通过命令行发布、没有发布记录的版本
			latest = clientRelease{AppID: a.ID, Version: pm.Version, Scope: "all", RoomIDs: []string{}, PublishedAt: pm.PublishedAt, TotalSize: pm.TotalSize, FileCount: len(pm.Files)}
		}
		roomRows := []roomRow{}
		if a.ClientType != "" {
			for _, rm := range rooms {
				target := s.releaseForRoom(a.ID, rm.id)
				if target == "" {
					if pm, err := s.P2PMgr.GetLatestManifest(a.ID); err == nil && len(rels) == 0 {
						target = pm.Version
					}
				}
				row := roomRow{RoomID: rm.id, Name: rm.name, Target: target, Peers: peers[rm.id]}
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN version = ? AND ? != '' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN last_seen_at >= ? THEN 1 ELSE 0 END),0)
					FROM devices WHERE client_type = ? AND room_id = ?`, target, target, onlineCut, a.ClientType, rm.id).Scan(&row.Total, &row.Updated, &row.Online)
				if row.Total > 0 {
					roomRows = append(roomRows, row)
				}
			}
		}
		if len(rels) > 10 {
			rels = rels[:10]
		}
		apps = append(apps, map[string]any{"id": a.ID, "name": a.Name, "tracks_devices": a.ClientType != "", "latest": latest, "history": rels, "rooms": roomRows})
	}
	st := s.P2PMgr.Stats()
	respondJSON(w, http.StatusOK, map[string]any{
		"apps": apps,
		"lan": map[string]any{
			"cache_nodes":      st.ActivePeers,
			"server_downloads": st.OriginDownloads,
			"lan_downloads":    st.PeerRedirects,
			"lan_ratio":        st.P2PHitRatio,
			"server_rate_bps":  s.P2PMgr.RecentRate(),
		},
	})
}

var versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,31}$`)

// handlePublishRelease POST /api/v1/distribution/{appId}/releases（multipart：file, version, notes, scope, room_ids）
func (s *Server) handlePublishRelease(w http.ResponseWriter, r *http.Request) {
	app := distAppByID(r.PathValue("appId"))
	if app == nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未知的客户端"})
		return
	}
	// 失败原因同时写进服务端日志：访问日志只有状态码，排查时看不到原因
	fail := func(code int, msg string) {
		log.Printf("[分发] 发布 %s 失败（%d）：%s", app.ID, code, msg)
		respondJSON(w, code, map[string]string{"error": msg})
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<30)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			fail(http.StatusRequestEntityTooLarge, "安装包超过 1GB，请精简后再上传")
		} else {
			fail(http.StatusBadRequest, "上传中断或表单格式错误："+err.Error())
		}
		return
	}
	version := strings.TrimSpace(r.FormValue("version"))
	notes := strings.TrimSpace(r.FormValue("notes"))
	scope := r.FormValue("scope")
	if !versionRe.MatchString(version) {
		fail(http.StatusBadRequest, fmt.Sprintf("版本号“%s”不合法：需以字母或数字开头，只能包含字母、数字和 . _ + -，最长 32 位", version))
		return
	}
	var exists int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM client_releases WHERE app_id = ? AND version = ?`, app.ID, version).Scan(&exists)
	if exists > 0 {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该版本号已发布过"})
		return
	}
	rooms := []string{}
	if scope == "rooms" {
		for _, x := range strings.Split(r.FormValue("room_ids"), ",") {
			if x = strings.TrimSpace(x); x != "" {
				rooms = append(rooms, x)
			}
		}
		if len(rooms) == 0 {
			fail(http.StatusBadRequest, "灰度发布需要选择机房")
			return
		}
	} else {
		scope = "all"
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		fail(http.StatusBadRequest, "请上传安装包")
		return
	}
	defer f.Close()

	dir, err := os.MkdirTemp(s.Cfg.DataDir, "release-*")
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer os.RemoveAll(dir)
	name := filepath.Base(hdr.Filename)
	entry := strings.TrimSpace(r.FormValue("entry_exe"))
	if strings.EqualFold(filepath.Ext(name), ".zip") {
		tmp := filepath.Join(dir, "_upload.zip")
		if err := saveTo(tmp, f); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		root := filepath.Join(dir, "pkg")
		firstExe, err := unzipSafe(tmp, root)
		if err != nil {
			fail(http.StatusBadRequest, "安装包解压失败："+err.Error())
			return
		}
		if entry == "" {
			entry = firstExe
		}
		dir = root
	} else {
		root := filepath.Join(dir, "pkg")
		_ = os.MkdirAll(root, 0755)
		if err := saveTo(filepath.Join(root, name), f); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if entry == "" {
			entry = name
		}
		dir = root
	}
	pm, err := s.P2PMgr.PublishDirectory(app.ID, version, "windows-x64", entry, dir)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "切分安装包失败：" + err.Error()})
		return
	}
	actor := ""
	if subj := s.resolveRequestSubject(r); subj != nil {
		actor = subj.DisplayName
		if actor == "" {
			actor = subj.Username
		}
	}
	roomsJSON, _ := json.Marshal(rooms)
	if _, err := s.Store.DB.Exec(`INSERT INTO client_releases (app_id, version, notes, scope, room_ids, published_by, published_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		app.ID, version, notes, scope, string(roomsJSON), actor, time.Now().Format("2006-01-02T15:04:05.000000Z07:00")); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	detail := "推送全部机房"
	if scope == "rooms" {
		detail = "灰度：" + strings.Join(rooms, ",")
	}
	s.auditFromReq(r, "", fmt.Sprintf("发布%s %s", app.Name, version), "client_release", app.ID, detail, "high")
	respondJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version, "total_size": pm.TotalSize, "files": len(pm.Files)})
}

// handlePromoteRelease POST /api/v1/distribution/{appId}/releases/{version}/promote —— 灰度版本推送到全部机房。
func (s *Server) handlePromoteRelease(w http.ResponseWriter, r *http.Request) {
	app := distAppByID(r.PathValue("appId"))
	version := r.PathValue("version")
	if app == nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未知的客户端"})
		return
	}
	res, err := s.Store.DB.Exec(`UPDATE client_releases SET scope='all', room_ids='[]' WHERE app_id = ? AND version = ?`, app.ID, version)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "版本不存在"})
		return
	}
	s.auditFromReq(r, "", fmt.Sprintf("%s %s 推送到全部机房", app.Name, version), "client_release", app.ID, version, "high")
	respondJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func saveTo(path string, src io.Reader) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, src)
	return err
}

// unzipSafe 解压到 dst，拒绝越出目录的路径；返回包内第一个 .exe 的相对路径。
func unzipSafe(src, dst string) (string, error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	firstExe := ""
	var total int64
	for _, f := range zr.File {
		rel := filepath.ToSlash(filepath.Clean(f.Name))
		if strings.HasPrefix(rel, "../") || rel == ".." || filepath.IsAbs(f.Name) || strings.Contains(f.Name, ":") {
			return "", fmt.Errorf("非法路径 %s", f.Name)
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0755)
			continue
		}
		total += int64(f.UncompressedSize64)
		if total > 4<<30 {
			return "", fmt.Errorf("解压后超过 4GB")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		err = saveTo(target, rc)
		rc.Close()
		if err != nil {
			return "", err
		}
		if firstExe == "" && strings.EqualFold(filepath.Ext(rel), ".exe") {
			firstExe = rel
		}
	}
	return firstExe, nil
}
