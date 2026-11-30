package api

import (
	"path/filepath"
	"testing"

	"xcpc-hub/server/internal/config"
	"xcpc-hub/server/internal/storage"
)

func TestResolveLabIdentityRestoreAndConflictDetection(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "lab_identity.db")
	st, err := storage.Open("sqlite", dbPath, "admin", "admin123")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	cfg := config.Load()
	srv, err := NewServer(cfg, st)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}

	cid := "labtest2026"
	_, _ = st.DB.Exec(`INSERT INTO contests (id, name, exam_stage) VALUES (?, 'Lab Test', 'PRE_LOCKED')`, cid)
	_, _ = st.DB.Exec(`INSERT INTO rooms (id, name, code) VALUES ('room_a', 'Lab 302', '302')`)
	_, _ = st.DB.Exec(`INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx, status) VALUES ('seat_a1', 'room_a', '302-001', 1, 1, 'ok')`)

	// 1. First boot binds MAC & IP onto seat_a1
	res1, seat1 := srv.resolveLabIdentity(cid, "pc_112233_15", "fp_aaa111", "aa:bb:cc:11:22:33", "10.30.2.15", "10.30.2.0/24", "seat_a1")
	if seat1 != "seat_a1" || res1.Warning != "" {
		t.Fatalf("expected clean initial bind to seat_a1, got seat=%q warn=%q", seat1, res1.Warning)
	}

	// Verify seat learned bound_mac & bound_ip
	var boundMac, boundIP string
	if err := st.DB.QueryRow(`SELECT bound_mac, bound_ip FROM seats WHERE id = 'seat_a1'`).Scan(&boundMac, &boundIP); err != nil {
		t.Fatalf("query seat: %v", err)
	}
	if boundMac != "aa:bb:cc:11:22:33" || boundIP != "10.30.2.15" {
		t.Fatalf("expected seat to learn MAC/IP, got mac=%q ip=%q", boundMac, boundIP)
	}

	// 2. Simulate Deep Freeze reboot + device table cleared: PC recovers seat automatically via bound_mac
	_, _ = st.DB.Exec(`DELETE FROM devices WHERE client_id = 'pc_112233_15'`)
	res2, seat2 := srv.resolveLabIdentity(cid, "pc_112233_15", "fp_aaa111", "aa:bb:cc:11:22:33", "10.30.2.15", "10.30.2.0/24", "")
	if seat2 != "seat_a1" || res2.MatchedBy != "seat_bound_mac" || res2.Warning != "" {
		t.Fatalf("expected restore recovery via seat_bound_mac, got seat=%q matched=%q warn=%q", seat2, res2.MatchedBy, res2.Warning)
	}

	// 3. Simulate cloned mother-disk collision: a DIFFERENT online client_id reports the same MAC
	res3, _ := srv.resolveLabIdentity(cid, "pc_clone_99", "fp_aaa111", "aa:bb:cc:11:22:33", "10.30.2.99", "10.30.2.0/24", "")
	if res3.Warning == "" {
		t.Fatalf("expected DUPLICATE_FINGERPRINT warning for cloned MAC collision")
	}
	var dupAlertCount int
	_ = st.DB.QueryRow(`SELECT COUNT(*) FROM proctor_alerts WHERE contest_id = ? AND alert_type = 'DUPLICATE_FINGERPRINT'`, cid).Scan(&dupAlertCount)
	if dupAlertCount < 1 {
		t.Fatalf("expected DUPLICATE_FINGERPRINT proctor alert to be recorded")
	}

	// 4. Simulate static IP conflict with distinct MAC
	res4, _ := srv.resolveLabIdentity(cid, "pc_ip_dup", "fp_bbb222", "aa:bb:cc:44:55:66", "10.30.2.15", "10.30.2.0/24", "")
	if res4.Warning == "" {
		t.Fatalf("expected IP_CONFLICT warning for duplicate static IP")
	}
	var ipAlertCount int
	_ = st.DB.QueryRow(`SELECT COUNT(*) FROM proctor_alerts WHERE contest_id = ? AND alert_type = 'IP_CONFLICT'`, cid).Scan(&ipAlertCount)
	if ipAlertCount < 1 {
		t.Fatalf("expected IP_CONFLICT proctor alert to be recorded")
	}
}
