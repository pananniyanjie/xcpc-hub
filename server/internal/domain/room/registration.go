package room

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"xcpc-hub/server/internal/control"
)

// RegistrationSeatItem represents a seat entry in the fullscreen SEAT_REGISTRATION volunteer UI.
type RegistrationSeatItem struct {
	SeatID       string   `json:"seat_id"`
	RoomID       string   `json:"room_id"`
	RoomName     string   `json:"room_name"`
	SeatCode     string   `json:"seat_code"`
	Status       string   `json:"status"`
	IsBound      bool     `json:"is_bound"`
	DeviceID     string   `json:"device_id"`
	DeviceIP     string   `json:"device_ip"`
	DeviceStatus string   `json:"device_status"`
	TeamID       string   `json:"team_id"`
	TeamName     string   `json:"team_name"`
	Organization string   `json:"organization"`
	ClassName    string   `json:"class_name"`
	Members      []string `json:"members"`
}

// RegistrationSeatsSnapshot is the real-time sorted snapshot pushed to all exam clients in SEAT_REGISTRATION mode.
type RegistrationSeatsSnapshot struct {
	ContestID    string                 `json:"contest_id"`
	ExamStage    string                 `json:"exam_stage"`
	Total        int                    `json:"total"`
	BoundCount   int                    `json:"bound_count"`
	UnboundCount int                    `json:"unbound_count"`
	Unbound      []RegistrationSeatItem `json:"unbound"`
	Bound        []RegistrationSeatItem `json:"bound"`
	UpdatedAt    string                 `json:"updated_at"`
}

// ClaimSeatResult describes the outcome of a Last-Writer-Wins registration claim.
type ClaimSeatResult struct {
	Seat             RegistrationSeatItem      `json:"seat"`
	ReleasedDeviceID string                    `json:"released_device_id,omitempty"`
	Snapshot         RegistrationSeatsSnapshot `json:"snapshot"`
}

// NaturalCompareSeatCode compares seat codes in ascending natural numeric order
// so "302-2" < "302-10" and "A-001" < "A-002" < "B-001".
func NaturalCompareSeatCode(a, b string) int {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	ia, ib := 0, 0
	for ia < len(ra) && ib < len(rb) {
		if unicode.IsDigit(ra[ia]) && unicode.IsDigit(rb[ib]) {
			ja := ia
			for ja < len(ra) && unicode.IsDigit(ra[ja]) {
				ja++
			}
			jb := ib
			for jb < len(rb) && unicode.IsDigit(rb[jb]) {
				jb++
			}
			na, _ := strconv.ParseInt(string(ra[ia:ja]), 10, 64)
			nb, _ := strconv.ParseInt(string(rb[ib:jb]), 10, 64)
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			if (ja - ia) != (jb - ib) {
				if (ja - ia) < (jb - ib) {
					return -1
				}
				return 1
			}
			ia, ib = ja, jb
			continue
		}
		if ra[ia] != rb[ib] {
			if ra[ia] < rb[ib] {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if len(ra) < len(rb) {
		return -1
	}
	if len(ra) > len(rb) {
		return 1
	}
	return 0
}

// ListRegistrationSeats returns all contest seats naturally sorted ascending, split into Unbound (default) and Bound tabs.
func (s *Service) ListRegistrationSeats(contestID, roomFilter string) (RegistrationSeatsSnapshot, error) {
	var stage string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(exam_stage, 'PRE_LOCKED') FROM contests WHERE id = ?`, contestID).Scan(&stage)

	q := `
		SELECT st.id, st.room_id, r.name, st.seat_code, st.status,
		       COALESCE(NULLIF(sa.device_id, ''), COALESCE(d.client_id, '')),
		       COALESCE(d.ip_addr, st.bound_ip, ''),
		       COALESCE(d.status, 'offline'),
		       COALESCE(sa.team_id, ''), COALESCE(t.name, ''), COALESCE(o.name, ''), COALESCE(t.class_name, '')
		FROM seats st
		JOIN rooms r ON r.id = st.room_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = ? AND sa.seat_id = st.id
		LEFT JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN devices d ON d.seat_id = st.id AND d.client_type = 'exam'
		WHERE st.status != 'disabled' AND COALESCE(r.enabled, 1) = 1
	`
	args := []interface{}{contestID}
	if roomFilter != "" {
		q += ` AND st.room_id = ?`
		args = append(args, roomFilter)
	}

	// Preload team members for big-font volunteer confirmation display
	// 先读完队员再打开机位结果集：两个结果集同时打开会占两个连接，签到高峰并发时连接池会卡死。
	membersByTeam := map[string][]string{}
	pRows, pErr := s.Store.DB.Query(`
		SELECT team_id, name FROM persons WHERE contest_id = ? AND role = 'contestant' ORDER BY id ASC
	`, contestID)
	if pErr == nil {
		for pRows.Next() {
			var tid, pname string
			if pRows.Scan(&tid, &pname) == nil {
				membersByTeam[tid] = append(membersByTeam[tid], pname)
			}
		}
		pRows.Close()
	}

	rows, err := s.Store.DB.Query(q, args...)
	if err != nil {
		return RegistrationSeatsSnapshot{}, err
	}
	defer rows.Close()

	var all []RegistrationSeatItem
	seenSeat := map[string]bool{}
	for rows.Next() {
		var it RegistrationSeatItem
		if err := rows.Scan(
			&it.SeatID, &it.RoomID, &it.RoomName, &it.SeatCode, &it.Status,
			&it.DeviceID, &it.DeviceIP, &it.DeviceStatus,
			&it.TeamID, &it.TeamName, &it.Organization, &it.ClassName,
		); err != nil {
			continue
		}
		if seenSeat[it.SeatID] {
			continue
		}
		seenSeat[it.SeatID] = true
		it.IsBound = strings.TrimSpace(it.DeviceID) != ""
		if it.TeamID != "" {
			it.Members = membersByTeam[it.TeamID]
		}
		if it.Members == nil {
			it.Members = []string{}
		}
		all = append(all, it)
	}

	sort.Slice(all, func(i, j int) bool {
		if c := NaturalCompareSeatCode(all[i].SeatCode, all[j].SeatCode); c != 0 {
			return c < 0
		}
		return all[i].SeatID < all[j].SeatID
	})

	unbound := make([]RegistrationSeatItem, 0, len(all))
	bound := make([]RegistrationSeatItem, 0, len(all))
	for _, it := range all {
		if it.IsBound {
			bound = append(bound, it)
		} else {
			unbound = append(unbound, it)
		}
	}

	return RegistrationSeatsSnapshot{
		ContestID:    contestID,
		ExamStage:    stage,
		Total:        len(all),
		BoundCount:   len(bound),
		UnboundCount: len(unbound),
		Unbound:      unbound,
		Bound:        bound,
		UpdatedAt:    time.Now().Format(time.RFC3339),
	}, nil
}

// ClaimSeatInRegistration executes a Last-Writer-Wins atomic seat claim during SEAT_REGISTRATION mode.
// If another machine previously held this seat, that old machine is automatically released and notified via WSS `SEAT_RELEASED`,
// and all connected clients receive `REGISTRATION_SEATS_UPDATED` in real time.
func (s *Service) ClaimSeatInRegistration(
	contestID, seatID, clientID, machineFP, mac, ip, subnet string,
	allowOutsideStage bool,
) (*ClaimSeatResult, error) {
	if seatID == "" || clientID == "" {
		return nil, errors.New("seat_id and client_id are required")
	}

	var stage string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(exam_stage, 'PRE_LOCKED') FROM contests WHERE id = ?`, contestID).Scan(&stage); err != nil {
		return nil, errors.New("contest not found")
	}
	if !allowOutsideStage && stage != "SEAT_REGISTRATION" {
		return nil, fmt.Errorf("contest is not in SEAT_REGISTRATION mode (current: %s)", stage)
	}

	var roomID, seatCode string
	if err := s.Store.DB.QueryRow(`SELECT room_id, seat_code FROM seats WHERE id = ?`, seatID).Scan(&roomID, &seatCode); err != nil {
		return nil, fmt.Errorf("seat not found: %w", err)
	}

	tx, err := s.Store.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 1. Find any previous device bound to target seat (Last-Writer-Wins takeover)
	var oldDevFromDevices, oldDevFromAssign sql.NullString
	_ = tx.QueryRow(`SELECT client_id FROM devices WHERE seat_id = ? AND client_id != ? LIMIT 1`, seatID, clientID).Scan(&oldDevFromDevices)
	_ = tx.QueryRow(`SELECT device_id FROM seat_assignments WHERE contest_id = ? AND seat_id = ?`, contestID, seatID).Scan(&oldDevFromAssign)

	releasedDeviceID := ""
	if oldDevFromDevices.Valid && oldDevFromDevices.String != "" && oldDevFromDevices.String != clientID {
		releasedDeviceID = oldDevFromDevices.String
	} else if oldDevFromAssign.Valid && oldDevFromAssign.String != "" && oldDevFromAssign.String != clientID {
		releasedDeviceID = oldDevFromAssign.String
	}

	// 2. If this client previously held a DIFFERENT seat, release its old seat cleanly
	var prevSeatID string
	_ = tx.QueryRow(`SELECT COALESCE(seat_id, '') FROM devices WHERE client_id = ?`, clientID).Scan(&prevSeatID)
	if prevSeatID != "" && prevSeatID != seatID {
		_, _ = tx.Exec(`UPDATE seat_assignments SET device_id = '' WHERE contest_id = ? AND seat_id = ? AND device_id = ?`,
			contestID, prevSeatID, clientID)
		_, _ = tx.Exec(`UPDATE seats SET bound_mac = '', bound_ip = '' WHERE id = ?`, prevSeatID)
	}

	// 3. Release any old machine that previously held the target seat
	if releasedDeviceID != "" {
		_, _ = tx.Exec(`UPDATE devices SET seat_id = '' WHERE client_id = ?`, releasedDeviceID)
	}
	_, _ = tx.Exec(`UPDATE devices SET seat_id = '' WHERE seat_id = ? AND client_id != ?`, seatID, clientID)

	// 4. Bind target seat to the new machine (MAC + IP + device_id)
	mac = strings.ToLower(strings.TrimSpace(mac))
	ip = strings.TrimSpace(ip)
	_, _ = tx.Exec(`UPDATE seats SET bound_mac = ?, bound_ip = ? WHERE id = ?`, mac, ip, seatID)
	_, _ = tx.Exec(`UPDATE seat_assignments SET device_id = ? WHERE contest_id = ? AND seat_id = ?`, clientID, contestID, seatID)

	now := time.Now().Format(time.RFC3339)
	_, err = tx.Exec(`
		INSERT INTO devices (client_id, client_type, name, machine_fp, subnet_cidr, ip_addr, room_id, seat_id, contest_id, status, last_seen_at)
		VALUES (?, 'exam', ?, ?, ?, ?, ?, ?, ?, 'online', ?)
		ON CONFLICT(client_id) DO UPDATE SET
			machine_fp = CASE WHEN excluded.machine_fp != '' THEN excluded.machine_fp ELSE devices.machine_fp END,
			subnet_cidr = CASE WHEN excluded.subnet_cidr != '' THEN excluded.subnet_cidr ELSE devices.subnet_cidr END,
			ip_addr = CASE WHEN excluded.ip_addr != '' THEN excluded.ip_addr ELSE devices.ip_addr END,
			room_id = excluded.room_id,
			seat_id = excluded.seat_id,
			contest_id = excluded.contest_id,
			status = 'online',
			last_seen_at = excluded.last_seen_at
	`, clientID, seatCode, machineFP, subnet, ip, roomID, seatID, contestID, now)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// 5. Build refreshed natural-sorted snapshot
	snap, err := s.ListRegistrationSeats(contestID, "")
	if err != nil {
		return nil, err
	}

	var claimed RegistrationSeatItem
	for _, b := range snap.Bound {
		if b.SeatID == seatID {
			claimed = b
			break
		}
	}

	// 6. Push real-time WSS notifications:
	//    (a) SEAT_RELEASED to the displaced machine so it drops back to unbound picker immediately
	//    (b) REGISTRATION_SEATS_UPDATED to all connected exam clients in this contest
	if s.CtrlHub != nil {
		if releasedDeviceID != "" {
			s.CtrlHub.DispatchCommand(contestID, control.Scope{Type: "CLIENT", Target: releasedDeviceID}, "SEAT_RELEASED", map[string]string{
				"contest_id":  contestID,
				"seat_id":     seatID,
				"seat_code":   seatCode,
				"taken_by":    clientID,
				"taken_by_ip": ip,
				"reason":      fmt.Sprintf("机位 %s 已被新终端 (%s) 重新登记接管，本机已自动释放", seatCode, clientID),
			}, "registration_claim")
		}
		s.CtrlHub.DispatchCommand(contestID, control.Scope{Type: "CONTEST", Target: contestID}, "REGISTRATION_SEATS_UPDATED", snap, "registration_claim")
	}

	return &ClaimSeatResult{
		Seat:             claimed,
		ReleasedDeviceID: releasedDeviceID,
		Snapshot:         snap,
	}, nil
}
