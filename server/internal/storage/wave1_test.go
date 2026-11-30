package storage_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"xcpc-hub/server/internal/export"
	"xcpc-hub/server/internal/ntp"
	"xcpc-hub/server/internal/p2p"
	"xcpc-hub/server/internal/scan"
	"xcpc-hub/server/internal/storage"
)

func TestWave1Foundation(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.db")

	store, err := storage.Open("sqlite", dbPath, "admin", "secret123")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	// 1. Scan code sign & verify (including DEV rolling window)
	now := time.Unix(1764489600, 0)
	signer := scan.NewSigner("test-hmac-key", func() time.Time { return now })
	devCode := signer.Generate(scan.TypeDevice, "C01", "dev_machine_01")
	parsed, err := signer.Verify(devCode)
	if err != nil || parsed.EntityID != "dev_machine_01" || parsed.Type != scan.TypeDevice {
		t.Fatalf("verify dev code failed: %v, parsed=%+v", err, parsed)
	}

	expiredSigner := scan.NewSigner("test-hmac-key", func() time.Time { return now.Add(15 * time.Minute) })
	if _, err := expiredSigner.Verify(devCode); err == nil {
		t.Fatalf("expected expired DEV QR code to fail verification")
	}

	balCode := signer.Generate(scan.TypeBalloon, "C01", "bal_99")
	if _, err := expiredSigner.Verify(balCode); err != nil {
		t.Fatalf("paper BAL code should remain valid across time: %v", err)
	}

	// 2. CAS chunking & LAN P2P Swarm Tracker seeder throttling
	pkgDir := filepath.Join(tmp, "sample-pkg")
	_ = os.MkdirAll(pkgDir, 0755)
	payload := make([]byte, 1500)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	_ = os.WriteFile(filepath.Join(pkgDir, "app.bin"), payload, 0644)

	mgr, err := p2p.NewManager(store, tmp, 512, 2, "manifest-key")
	if err != nil {
		t.Fatalf("new p2p manager: %v", err)
	}
	manifest, err := mgr.PublishDirectory("exam-client", "2.0.0", "windows-x64", "app.bin", pkgDir)
	if err != nil || len(manifest.Files) != 1 || len(manifest.Files[0].Chunks) != 3 {
		t.Fatalf("unexpected manifest: err=%v manifest=%+v", err, manifest)
	}

	firstChunk := manifest.Files[0].Chunks[0].SHA256
	mgr.AnnouncePeer("peer_a", "192.168.30.0/24", "room_302", "http://192.168.30.11:19527", []string{firstChunk})
	peers := mgr.QueryPeersForChunk("peer_b", "192.168.30.0/24", "room_302", firstChunk)
	if len(peers) != 1 {
		t.Fatalf("expected 1 LAN peer, got %v", peers)
	}

	if !mgr.AcquireSeederSlot("192.168.30.0/24") || !mgr.AcquireSeederSlot("192.168.30.0/24") {
		t.Fatalf("expected 2 seeder slots to succeed")
	}
	if mgr.AcquireSeederSlot("192.168.30.0/24") {
		t.Fatalf("expected 3rd concurrent seeder in same subnet to be throttled")
	}
	mgr.ReleaseSeederSlot("192.168.30.0/24")

	// 3. Excel export engine
	xlsxBytes, err := export.BuildXLSX("Teams", []string{"Seat", "Team"}, [][]string{{"302-001", "Team Alpha"}})
	if err != nil || len(xlsxBytes) < 1000 {
		t.Fatalf("xlsx export failed: err=%v len=%d", err, len(xlsxBytes))
	}

	// 4. Embedded NTP server start/stop
	ntpSvc := ntp.NewService("127.0.0.1:0", []string{"127.0.0.1:1"}, 300)
	if err := ntpSvc.Start(); err != nil {
		t.Fatalf("start ntp: %v", err)
	}
	defer ntpSvc.Stop()
	if ntpSvc.Now().IsZero() {
		t.Fatalf("ntp Now() returned zero")
	}
}
