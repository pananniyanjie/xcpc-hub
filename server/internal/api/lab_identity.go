package api

import (
	"fmt"
	"strings"
	"time"
)

// IdentityResolution describes how a lab PC identity (MAC + IP fingerprint) was matched.
type IdentityResolution struct {
	MatchedBy string // existing_device | seat_bound_mac | seat_bound_ip | new
	Warning   string
}

// resolveLabIdentity implements university-lab-grade machine identity rules:
//  1. Restore-card invariance: the fingerprint is derived from physical MAC + LAN IP only (stateless on client),
//     so after a Deep-Freeze reboot the same PC reports the same identity and is automatically re-bound to its seat.
//  2. Seat recovery: if the device record is unknown (e.g. server DB rebuilt or new contest), the seat is recovered
//     from seats.bound_mac first (most stable), then seats.bound_ip.
//  3. Clone/duplicate detection: two ONLINE devices reporting the same MAC (cloned mother disk with spoofed MAC)
//     or the same IP (static IP conflict) raise a proctor alert instead of silently overwriting each other.
func (s *Server) resolveLabIdentity(cid, clientID, machineFP, mac, ip, subnet, requestedSeat string) (IdentityResolution, string) {
	res := IdentityResolution{MatchedBy: "new"}
	seatID := requestedSeat

	// --- Duplicate / clone detection against other online devices ---
	if mac != "" && mac != "00:00:00:00:00:00" {
		var otherID string
		_ = s.Store.DB.QueryRow(`
			SELECT client_id FROM devices
			WHERE client_id != ? AND status = 'online' AND client_type = 'exam'
			  AND LOWER(telemetry_json) LIKE ?
			LIMIT 1`, clientID, "%\"mac\":\""+mac+"\"%").Scan(&otherID)
		if otherID == "" {
			_ = s.Store.DB.QueryRow(`SELECT client_id FROM devices WHERE client_id != ? AND status='online' AND client_type='exam' AND machine_fp = ? LIMIT 1`,
				clientID, machineFP).Scan(&otherID)
		}
		if otherID != "" {
			res.Warning = fmt.Sprintf("检测到重复机器指纹（MAC %s 与在线设备 %s 冲突），疑似母盘克隆或网卡伪造，请工作人员扫码确认机位", mac, otherID)
			_, _ = s.Proctor.RecordAlert(cid, "", "", "", clientID, "HIGH", "DUPLICATE_FINGERPRINT", res.Warning,
				map[string]string{"mac": mac, "ip": ip, "conflict_with": otherID}, "", 0)
		}
	}
	if ip != "" && !strings.HasPrefix(ip, "127.") {
		var otherID string
		_ = s.Store.DB.QueryRow(`SELECT client_id FROM devices WHERE client_id != ? AND status='online' AND client_type='exam' AND ip_addr = ? LIMIT 1`,
			clientID, ip).Scan(&otherID)
		if otherID != "" && res.Warning == "" {
			res.Warning = fmt.Sprintf("检测到 IP 冲突（%s 已被在线设备 %s 使用），请检查机房静态 IP 分配", ip, otherID)
			_, _ = s.Proctor.RecordAlert(cid, "", "", "", clientID, "WATCH", "IP_CONFLICT", res.Warning,
				map[string]string{"mac": mac, "ip": ip, "conflict_with": otherID}, "", 0)
		}
	}

	// --- Seat recovery chain: existing device record -> seat.bound_mac -> seat.bound_ip ---
	if seatID == "" {
		_ = s.Store.DB.QueryRow(`SELECT seat_id FROM devices WHERE client_id = ? AND seat_id != ''`, clientID).Scan(&seatID)
		if seatID != "" {
			res.MatchedBy = "existing_device"
		}
	}
	if seatID == "" && mac != "" {
		_ = s.Store.DB.QueryRow(`SELECT id FROM seats WHERE LOWER(bound_mac) = ? LIMIT 1`, mac).Scan(&seatID)
		if seatID != "" {
			res.MatchedBy = "seat_bound_mac"
		}
	}
	if seatID == "" && ip != "" && res.Warning == "" {
		_ = s.Store.DB.QueryRow(`SELECT id FROM seats WHERE bound_ip = ? LIMIT 1`, ip).Scan(&seatID)
		if seatID != "" {
			res.MatchedBy = "seat_bound_ip"
		}
	}

	var roomID string
	if seatID != "" {
		_ = s.Store.DB.QueryRow(`SELECT room_id FROM seats WHERE id = ?`, seatID).Scan(&roomID)
		// Learn MAC/IP onto seat so future restores & server rebuilds recover instantly.
		// Never overwrite an existing different MAC while a conflict warning is active.
		if res.Warning == "" {
			_, _ = s.Store.DB.Exec(`
				UPDATE seats SET
					bound_mac = CASE WHEN bound_mac = '' THEN ? ELSE bound_mac END,
					bound_ip  = CASE WHEN bound_ip  = '' THEN ? ELSE bound_ip  END
				WHERE id = ?`, mac, ip, seatID)
		}
		_, _ = s.Store.DB.Exec(`UPDATE seat_assignments SET device_id = ? WHERE contest_id = ? AND seat_id = ?`, clientID, cid, seatID)
	}

	tele := fmt.Sprintf(`{"mac":"%s","ip":"%s","subnet":"%s","matched_by":"%s"}`, mac, ip, subnet, res.MatchedBy)
	_, _ = s.Store.DB.Exec(`
		INSERT INTO devices (client_id, client_type, machine_fp, subnet_cidr, ip_addr, room_id, seat_id, contest_id, status, telemetry_json, last_seen_at)
		VALUES (?, 'exam', ?, ?, ?, ?, ?, ?, 'online', ?, ?)
		ON CONFLICT(client_id) DO UPDATE SET
			machine_fp = excluded.machine_fp,
			subnet_cidr = excluded.subnet_cidr,
			ip_addr = excluded.ip_addr,
			room_id = CASE WHEN excluded.room_id != '' THEN excluded.room_id ELSE devices.room_id END,
			seat_id = CASE WHEN excluded.seat_id != '' THEN excluded.seat_id ELSE devices.seat_id END,
			contest_id = excluded.contest_id,
			telemetry_json = excluded.telemetry_json,
			last_seen_at = excluded.last_seen_at
	`, clientID, machineFP, subnet, ip, roomID, seatID, cid, tele, time.Now().Format(time.RFC3339))

	return res, seatID
}
