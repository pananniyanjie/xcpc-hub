package p2p

import (
	"os"
	"path/filepath"
	"testing"

	"xcpc-hub/server/internal/storage"
)

func TestP2PCASSubnetIsolationAndSeederThrottling(t *testing.T) {
	tmp := t.TempDir()
	st, err := storage.Open("sqlite", filepath.Join(tmp, "p2p.db"), "admin", "admin123")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	mgr, err := NewManager(st, filepath.Join(tmp, "cas"), 1024, 2, "p2p-secret-2026")
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	// 1. Publish a directory of release files into CAS chunks
	srcDir := filepath.Join(tmp, "release")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "exam-client.exe"), make([]byte, 2500), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "config.json"), []byte(`{"v":2}`), 0o644)

	manifest, err := mgr.PublishDirectory("exam-client", "2.1.0", "windows-x64", "exam-client.exe", srcDir)
	if err != nil {
		t.Fatalf("publish dir: %v", err)
	}
	if len(manifest.Files) != 2 || manifest.Signature == "" {
		t.Fatalf("expected 2 files & non-empty signature, got %+v", manifest)
	}

	loaded, err := mgr.GetLatestManifest("exam-client")
	if err != nil || loaded.Version != "2.1.0" {
		t.Fatalf("get latest manifest failed: err=%v loaded=%+v", err, loaded)
	}
	chunkHash := loaded.Files[0].Chunks[0].SHA256

	// 2. Cross-subnet isolation: announce peers in 10.30.2.0/24 and 10.30.3.0/24
	mgr.AnnouncePeer("pc_302_a", "10.30.2.0/24", "room_302", "http://10.30.2.11:19800", []string{chunkHash})
	mgr.AnnouncePeer("pc_302_b", "10.30.2.0/24", "room_302", "http://10.30.2.12:19800", []string{chunkHash})
	mgr.AnnouncePeer("pc_303_a", "10.30.3.0/24", "room_303", "http://10.30.3.11:19800", []string{chunkHash})

	peersFor302 := mgr.QueryPeersForChunk("pc_302_a", "10.30.2.0/24", "room_302", chunkHash)
	expectedURL := "http://10.30.2.12:19800/chunks/" + chunkHash
	if len(peersFor302) != 1 || peersFor302[0] != expectedURL {
		t.Fatalf("expected only same-subnet peer %s (not self or 303), got %v", expectedURL, peersFor302)
	}
	peersFor304 := mgr.QueryPeersForChunk("pc_304_a", "10.30.4.0/24", "room_304", chunkHash)
	if len(peersFor304) != 0 {
		t.Fatalf("expected 0 peers for isolated subnet 10.30.4.0/24, got %v", peersFor304)
	}

	// 3. Same-subnet seeder concurrency throttling (maxSeeders = 2)
	if !mgr.AcquireSeederSlot("10.30.2.0/24") {
		t.Fatalf("slot 1 should succeed")
	}
	if !mgr.AcquireSeederSlot("10.30.2.0/24") {
		t.Fatalf("slot 2 should succeed")
	}
	if mgr.AcquireSeederSlot("10.30.2.0/24") {
		t.Fatalf("slot 3 should be throttled when maxSeeders=2")
	}
	// Different subnet has independent quota
	if !mgr.AcquireSeederSlot("10.30.3.0/24") {
		t.Fatalf("independent subnet slot should succeed")
	}
	mgr.ReleaseSeederSlot("10.30.2.0/24")
	if !mgr.AcquireSeederSlot("10.30.2.0/24") {
		t.Fatalf("slot should succeed after release")
	}
}
