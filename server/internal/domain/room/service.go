package room

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/pdfutil"
	"xcpc-hub/server/internal/printtpl"
	"xcpc-hub/server/internal/scan"
	"xcpc-hub/server/internal/storage"
)

type Service struct {
	Store   *storage.Store
	CDS     *cds.Engine
	CtrlHub *control.Hub
	Signer  *scan.Signer
}

func NewService(store *storage.Store, cdsEng *cds.Engine, ctrlHub *control.Hub, signer *scan.Signer) *Service {
	return &Service{Store: store, CDS: cdsEng, CtrlHub: ctrlHub, Signer: signer}
}

type BatchSeatSpec struct {
	RoomID      string  `json:"room_id"`
	RoomName    string  `json:"room_name"`
	FloorZ      int     `json:"floor_z"`
	Rows        int     `json:"rows"`
	Cols        int     `json:"cols"`
	Prefix      string  `json:"prefix"`      // e.g. "302-"
	Direction   string  `json:"direction"`   // "horizontal" (default) | "vertical"
	StartNum    int     `json:"start_num"`   // default 1
	PadDigits   int     `json:"pad_digits"`  // default 3
	SnakeOrder  bool    `json:"snake_order"` // serpentine numbering across rows or cols
	IPPrefix    string  `json:"ip_prefix"`   // e.g. "192.168.30."
	IPStartHost int     `json:"ip_start_host"`
	StartX      float64 `json:"start_x"`
	StartY      float64 `json:"start_y"`
	StepX       float64 `json:"step_x"`
	StepY       float64 `json:"step_y"`
}

// GenerateVectorRoomGrid creates or updates a vector room layout and batch-generates numbered seats with coordinates & optional IPs.
func (s *Service) GenerateVectorRoomGrid(spec BatchSeatSpec) (int, error) {
	if spec.RoomID == "" {
		return 0, errors.New("缺少机房信息，请重新填写")
	}
	if spec.Rows <= 0 {
		spec.Rows = 6
	}
	if spec.Cols <= 0 {
		spec.Cols = 8
	}
	if spec.Rows > 30 || spec.Cols > 30 {
		return 0, errors.New("排数和每排机位数最多为 30，请修改后重试")
	}
	if spec.StepX <= 0 {
		spec.StepX = 110
	}
	if spec.StepY <= 0 {
		spec.StepY = 85
	}
	if spec.StartX <= 0 {
		spec.StartX = 90
	}
	if spec.StartY <= 0 {
		spec.StartY = 120
	}
	if spec.RoomName == "" {
		spec.RoomName = spec.RoomID
	}
	if spec.FloorZ <= 0 {
		spec.FloorZ = 1
	}

	widthPx := int(spec.StartX*2 + float64(spec.Cols)*spec.StepX)
	heightPx := int(spec.StartY + float64(spec.Rows)*spec.StepY + 80)

	defaultVector := []map[string]interface{}{
		{"type": "podium", "x": widthPx/2 - 100, "y": 24, "w": 200, "h": 44, "label": "讲台 / 监考席"},
		{"type": "door", "x": 16, "y": 40, "w": 28, "h": 64, "label": "前门入口"},
	}
	vecJSON, _ := json.Marshal(defaultVector)

	tx, err := s.Store.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`
		INSERT INTO rooms (id, building_id, name, floor_z, width_px, height_px, rows_hint, cols_hint, vector_elements)
		VALUES (?, 'b_main', ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name, floor_z=excluded.floor_z, width_px=excluded.width_px,
			height_px=excluded.height_px, rows_hint=excluded.rows_hint, cols_hint=excluded.cols_hint
	`, spec.RoomID, spec.RoomName, spec.FloorZ, widthPx, heightPx, spec.Rows, spec.Cols, string(vecJSON))
	if err != nil {
		return 0, err
	}

	startNum := spec.StartNum
	if startNum <= 0 {
		startNum = 1
	}
	padDigits := spec.PadDigits
	if padDigits <= 0 {
		padDigits = 3
	}
	codeFmt := fmt.Sprintf("%%s%%0%dd", padDigits)

	seq := 0
	writeSeat := func(r, c int) error {
		seq++
		num := startNum + seq - 1
		seatCode := fmt.Sprintf(codeFmt, spec.Prefix, num)
		seatID := fmt.Sprintf("seat_%s_%03d", spec.RoomID, seq)
		px := spec.StartX + float64(c)*spec.StepX
		py := spec.StartY + float64(r)*spec.StepY
		ip := ""
		if spec.IPPrefix != "" && spec.IPStartHost > 0 {
			host := spec.IPStartHost + seq - 1
			if host < 255 {
				ip = fmt.Sprintf("%s%d", spec.IPPrefix, host)
			}
		}
		_, err := tx.Exec(`
			INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx, pos_x, pos_y, bound_ip, status)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'normal')
			ON CONFLICT(id) DO UPDATE SET
				seat_code=excluded.seat_code, row_idx=excluded.row_idx, col_idx=excluded.col_idx,
				pos_x=excluded.pos_x, pos_y=excluded.pos_y,
				bound_ip=CASE WHEN excluded.bound_ip != '' THEN excluded.bound_ip ELSE seats.bound_ip END
		`, seatID, spec.RoomID, seatCode, r, c, px, py, ip)
		return err
	}

		if spec.Direction == "vertical" {
		for c := 0; c < spec.Cols; c++ {
			for r := 0; r < spec.Rows; r++ {
				rowActual := r
				if spec.SnakeOrder && c%2 == 1 {
					rowActual = spec.Rows - 1 - r
				}
				if err := writeSeat(rowActual, c); err != nil {
					if strings.Contains(strings.ToLower(err.Error()), "unique") {
						return 0, errors.New("机位编号与已有机房冲突，请调整起始编号或设置前缀")
					}
					return 0, err
				}
			}
		}
	} else {
		for r := 0; r < spec.Rows; r++ {
			for c := 0; c < spec.Cols; c++ {
				colActual := c
				if spec.SnakeOrder && r%2 == 1 {
					colActual = spec.Cols - 1 - c
				}
				if err := writeSeat(r, colActual); err != nil {
					if strings.Contains(strings.ToLower(err.Error()), "unique") {
						return 0, errors.New("机位编号与已有机房冲突，请调整起始编号或设置前缀")
					}
					return 0, err
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return seq, nil
}

// AntiCheatAutoAssign assigns unassigned teams to normal seats while maximizing Manhattan distance between teams of the same school/class.
func (s *Service) AntiCheatAutoAssign(contestID string) (int, error) {
	type seatNode struct {
		ID   string
		Room string
		X, Y float64
	}
	sRows, err := s.Store.DB.Query(`
		SELECT s.id, s.room_id, s.pos_x, s.pos_y
		FROM seats s
		JOIN rooms r ON r.id = s.room_id
		WHERE s.status = 'normal' AND COALESCE(r.enabled, 1) = 1
		  AND NOT EXISTS (SELECT 1 FROM seat_assignments sa WHERE sa.contest_id = ? AND sa.seat_id = s.id)
		ORDER BY s.room_id, s.row_idx, s.col_idx
	`, contestID)
	if err != nil {
		return 0, err
	}
	var freeSeats []seatNode
	for sRows.Next() {
		var sn seatNode
		if sRows.Scan(&sn.ID, &sn.Room, &sn.X, &sn.Y) == nil {
			freeSeats = append(freeSeats, sn)
		}
	}
	sRows.Close()

	type teamItem struct {
		ID       string
		Affinity string
	}
	tRows, err := s.Store.DB.Query(`
		SELECT t.id, COALESCE(NULLIF(t.class_name, ''), NULLIF(t.org_id, ''), t.id)
		FROM teams t
		WHERE t.contest_id = ?
		  AND NOT EXISTS (SELECT 1 FROM seat_assignments sa WHERE sa.contest_id = ? AND sa.team_id = t.id)
		ORDER BY t.org_id, t.class_name, t.id
	`, contestID, contestID)
	if err != nil {
		return 0, err
	}
	var unassigned []teamItem
	for tRows.Next() {
		var ti teamItem
		if tRows.Scan(&ti.ID, &ti.Affinity) == nil {
			unassigned = append(unassigned, ti)
		}
	}
	tRows.Close()

	type placedNode struct {
		Room     string
		X, Y     float64
		Affinity string
	}
	var placed []placedNode
	usedSeat := make([]bool, len(freeSeats))
	now := time.Now().Format(time.RFC3339)
	assignedCount := 0

	for _, tm := range unassigned {
		bestIdx := -1
		bestMinDist := -1.0

		for idx, cand := range freeSeats {
			if usedSeat[idx] {
				continue
			}
			minDist := 1e9
			for _, p := range placed {
				if p.Affinity == tm.Affinity && p.Room == cand.Room {
					d := math.Abs(p.X-cand.X) + math.Abs(p.Y-cand.Y)
					if d < minDist {
						minDist = d
					}
				}
			}
			if minDist > bestMinDist {
				bestMinDist = minDist
				bestIdx = idx
			}
		}
		if bestIdx < 0 {
			break
		}
		usedSeat[bestIdx] = true
		chosen := freeSeats[bestIdx]
		_, err := s.Store.DB.Exec(`
			INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at)
			VALUES (?, ?, ?, ?)
		`, contestID, chosen.ID, tm.ID, now)
		if err == nil {
			placed = append(placed, placedNode{Room: chosen.Room, X: chosen.X, Y: chosen.Y, Affinity: tm.Affinity})
			assignedCount++
		}
	}
	return assignedCount, nil
}

// InheritFromContest copies teams, organizations, seat assignments, and device bindings from a warmup contest into an official contest.
func (s *Service) InheritFromContest(fromContestID, toContestID string) (int, error) {
	tx, err := s.Store.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	_, _ = tx.Exec(`
		INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name, short_name, category, country, logo_url)
		SELECT id, ?, icpc_id, name, formal_name, short_name, category, country, logo_url
		FROM organizations WHERE contest_id = ?
	`, toContestID, fromContestID)

	_, _ = tx.Exec(`
		INSERT OR IGNORE INTO teams (id, contest_id, icpc_id, org_id, name, display_name, department_name, class_name, coach_name, group_ids, is_star, is_girl_team, is_freshman, hidden, oj_username, oj_password, team_portal_pass, avatar_url, photo_url)
		SELECT id, ?, icpc_id, org_id, name, display_name, department_name, class_name, coach_name, group_ids, is_star, is_girl_team, is_freshman, hidden, oj_username, oj_password, team_portal_pass, avatar_url, photo_url
		FROM teams WHERE contest_id = ?
	`, toContestID, fromContestID)

	res, err := tx.Exec(`
		INSERT OR REPLACE INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at)
		SELECT ?, seat_id, team_id, device_id, ?
		FROM seat_assignments WHERE contest_id = ?
	`, toContestID, time.Now().Format(time.RFC3339), fromContestID)
	if err != nil {
		return 0, err
	}
	cnt, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(cnt), nil
}

// HotSwapSeat atomically moves a team to a new seat/spare PC and triggers all 8 cross-system updates in <1s.
func (s *Service) HotSwapSeat(contestID, teamID, newSeatID, newDeviceID string) error {
	var oldSeatID, oldDeviceID sql.NullString
	_ = s.Store.DB.QueryRow(`SELECT seat_id, device_id FROM seat_assignments WHERE contest_id=? AND team_id=?`,
		contestID, teamID).Scan(&oldSeatID, &oldDeviceID)

	var newSeatCode, newRoomID, newRoomName string
	err := s.Store.DB.QueryRow(`
		SELECT s.seat_code, s.room_id, r.name
		FROM seats s JOIN rooms r ON r.id = s.room_id
		WHERE s.id = ?
	`, newSeatID).Scan(&newSeatCode, &newRoomID, &newRoomName)
	if err != nil {
		return fmt.Errorf("target seat not found: %w", err)
	}

	tx, err := s.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// 1. Free old seat assignment & target seat conflicts, bind new seat
	_, _ = tx.Exec(`DELETE FROM seat_assignments WHERE contest_id=? AND (team_id=? OR seat_id=?)`, contestID, teamID, newSeatID)
	_, err = tx.Exec(`
		INSERT INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at)
		VALUES (?, ?, ?, ?, ?)
	`, contestID, newSeatID, teamID, newDeviceID, time.Now().Format(time.RFC3339))
	if err != nil {
		return err
	}

	// 2 & 3. Update devices table mapping
	if oldDeviceID.Valid && oldDeviceID.String != "" {
		_, _ = tx.Exec(`UPDATE devices SET seat_id='' WHERE client_id=?`, oldDeviceID.String)
	}
	if newDeviceID != "" {
		_, _ = tx.Exec(`UPDATE devices SET seat_id=?, room_id=?, contest_id=? WHERE client_id=?`,
			newSeatID, newRoomID, contestID, newDeviceID)
	}

	// 6 & 7. Reroute undelivered balloon tickets & queued print jobs to the new seat & room!
	_, _ = tx.Exec(`
		UPDATE balloon_tasks SET room_id=?, room_name=?, seat_code=?
		WHERE contest_id=? AND team_id=? AND status != 'DELIVERED'
	`, newRoomID, newRoomName, newSeatCode, contestID, teamID)

	_, _ = tx.Exec(`
		UPDATE print_jobs SET room_id=?, room_name=?, seat_code=?
		WHERE contest_id=? AND team_id=? AND status != 'DELIVERED'
	`, newRoomID, newRoomName, newSeatCode, contestID, teamID)

	if err := tx.Commit(); err != nil {
		return err
	}

	// Dispatch WSS lock to old broken PC and instant session takeover to new spare PC
	if s.CtrlHub != nil {
		if oldDeviceID.Valid && oldDeviceID.String != "" {
			s.CtrlHub.DispatchCommand(contestID, control.Scope{Type: "CLIENT", Target: oldDeviceID.String},
				"UNBIND_AND_LOCK", map[string]string{"reason": "已热换座至备用机 " + newSeatCode}, "hot_swap")
		}
		if newDeviceID != "" {
			s.CtrlHub.DispatchCommand(contestID, control.Scope{Type: "CLIENT", Target: newDeviceID},
				"HOT_TAKEOVER_SEAT", map[string]string{"contest_id": contestID, "team_id": teamID, "seat_id": newSeatID, "seat_code": newSeatCode}, "hot_swap")
		}
	}

	// 5 & 8. Emit live CLICS teams update so official Floor Map, Presentation Client & Web Screens update immediately
	if s.CDS != nil {
		if teams, err := s.CDS.BuildGraftedTeams(contestID, true); err == nil {
			for _, t := range teams {
				if t["id"] == teamID {
					tid := teamID
					_, _ = s.CDS.AppendEvent(contestID, "teams", &tid, t, false)
					break
				}
			}
		}
	}
	return nil
}

// LocateByQuery searches teams/persons by name, student_no, or seat_code and returns room vector floorplan + highlighted coordinates.
func (s *Service) LocateByQuery(contestID, query string) ([]map[string]interface{}, error) {
	like := "%" + query + "%"
	rows, err := s.Store.DB.Query(`
		SELECT t.id, t.name, t.display_name, t.class_name, COALESCE(o.name, ''),
		       COALESCE(st.id, ''), COALESCE(st.seat_code, ''), COALESCE(st.pos_x, 0), COALESCE(st.pos_y, 0),
		       COALESCE(r.id, ''), COALESCE(r.name, ''), COALESCE(r.width_px, 1200), COALESCE(r.height_px, 800), COALESCE(r.vector_elements, '[]')
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id
		LEFT JOIN seats st ON st.id = sa.seat_id
		LEFT JOIN rooms r ON r.id = st.room_id
		WHERE t.contest_id = ?
		  AND (t.name LIKE ? OR t.display_name LIKE ? OR t.icpc_id LIKE ? OR st.seat_code LIKE ?
		       OR EXISTS (SELECT 1 FROM persons p WHERE p.contest_id=t.contest_id AND p.team_id=t.id AND (p.name LIKE ? OR p.student_no LIKE ?)))
		LIMIT 30
	`, contestID, like, like, like, like, like, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []map[string]interface{}
	roomIds := map[string]bool{}
	for rows.Next() {
		var tid, tname, dname, cls, oname, sid, scode, rid, rname, vecRaw string
		var px, py float64
		var rw, rh int
		if rows.Scan(&tid, &tname, &dname, &cls, &oname, &sid, &scode, &px, &py, &rid, &rname, &rw, &rh, &vecRaw) == nil {
			if rid != "" {
				roomIds[rid] = true
			}
			results = append(results, map[string]interface{}{
				"team_id":         tid,
				"team_name":       tname,
				"display_name":    dname,
				"organization":    oname,
				"class_name":      cls,
				"seat_id":         sid,
				"seat_code":       scode,
				"pos_x":           px,
				"pos_y":           py,
				"room_id":         rid,
				"room_name":       rname,
				"room_width":      rw,
				"room_height":     rh,
				"vector_elements": json.RawMessage(vecRaw),
			})
		}
	}
	rows.Close()

	// Load full floorplan seats for matched enabled rooms so public SeatLookup renders RoomMap floorplan!
	roomSeatsCache := map[string][]map[string]interface{}{}
	roomEnabled := map[string]bool{}
	for rid := range roomIds {
		var en int
		if s.Store.DB.QueryRow(`SELECT COALESCE(enabled, 1) FROM rooms WHERE id = ?`, rid).Scan(&en) == nil && en == 0 {
			roomEnabled[rid] = false
			continue
		}
		roomEnabled[rid] = true
		sr, err := s.Store.DB.Query(`
			SELECT id, seat_code, row_idx, col_idx, pos_x, pos_y, status
			FROM seats
			WHERE room_id = ? AND status != 'disabled'
			ORDER BY row_idx, col_idx, seat_code
		`, rid)
		if err == nil {
			list := []map[string]interface{}{}
			for sr.Next() {
				var id, code, st string
				var rIdx, cIdx int
				var x, y float64
				if sr.Scan(&id, &code, &rIdx, &cIdx, &x, &y, &st) == nil {
					list = append(list, map[string]interface{}{
						"seat_id":   id,
						"seat_code": code,
						"row_idx":   rIdx,
						"col_idx":   cIdx,
						"pos_x":     x,
						"pos_y":     y,
						"status":    st,
					})
				}
			}
			sr.Close()
			roomSeatsCache[rid] = list
		}
	}
	filtered := make([]map[string]interface{}, 0, len(results))
	for _, it := range results {
		rid, _ := it["room_id"].(string)
		if rid != "" && !roomEnabled[rid] {
			continue
		}
		if rid != "" {
			it["room_seats"] = roomSeatsCache[rid]
		}
		filtered = append(filtered, it)
	}
	return filtered, nil
}

type StickerGridSpec struct {
	Cols      int     `json:"cols"`        // e.g. 2 or 3
	Rows      int     `json:"rows"`        // e.g. 5 or 7
	MarginXMM float64 `json:"margin_x_mm"` // left/right A4 margin
	MarginYMM float64 `json:"margin_y_mm"` // top/bottom A4 margin
	GapXMM    float64 `json:"gap_x_mm"`
	GapYMM    float64 `json:"gap_y_mm"`
	// 范围筛选（物料打印页）：为空表示全部
	RoomIDs []string `json:"room_ids"`
	OrgIDs  []string `json:"org_ids"`
	// 模板预览：覆盖已保存的贴纸模板，并只渲染前 Limit 条
	Template *printtpl.StickerTemplate `json:"-"`
	Limit    int                       `json:"-"`
}

// RenderMaterialsPDF generates printable UTF-8 CJK PDFs for:
// kind = "stickers" (A4 die-cut adhesive desk labels with SET QR) | "badges" (TEM QR contestant badges) | "passwords" | "signin" | "roster"
func (s *Service) RenderMaterialsPDF(contestID, kind string, spec StickerGridSpec) ([]byte, error) {
	var contestName string
	_ = s.Store.DB.QueryRow(`SELECT name FROM contests WHERE id = ?`, contestID).Scan(&contestName)
	if contestName == "" {
		contestName = contestID
	}

	q := `
		SELECT COALESCE(st.id, t.id), COALESCE(st.seat_code, 'UNASSIGNED'), COALESCE(r.name, '未分机房'),
		       t.id, t.name, COALESCE(o.name, ''), COALESCE(t.class_name, ''), t.oj_username, t.oj_password
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
		LEFT JOIN seats st ON st.id=sa.seat_id
		LEFT JOIN rooms r ON r.id=st.room_id
		WHERE t.contest_id = ? AND COALESCE(t.registration_status,'approved') = 'approved'`
	args := []any{contestID}
	inList := func(col string, vals []string) {
		if len(vals) == 0 {
			return
		}
		q += " AND " + col + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(vals)), ",") + ")"
		for _, v := range vals {
			args = append(args, v)
		}
	}
	inList("st.room_id", spec.RoomIDs)
	inList("t.org_id", spec.OrgIDs)
	if kind == "stickers" || kind == "roster" {
		// 桌签和门口名单只针对已排座的队伍
		q += " AND st.id IS NOT NULL"
	}
	q += " ORDER BY r.name, st.seat_code, t.id"
	rows, err := s.Store.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type item struct {
		SeatID, SeatCode, RoomName, TeamID, TeamName, OrgName, ClassName, User, Pass string
	}
	var items []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.SeatID, &it.SeatCode, &it.RoomName, &it.TeamID, &it.TeamName, &it.OrgName, &it.ClassName, &it.User, &it.Pass) == nil {
			items = append(items, it)
		}
	}

	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(false, 10)
	fontFam, hasCJK := pdfutil.BindCJKFont(pdf)
	safeText := func(s string) string {
		if hasCJK {
			return s
		}
		return s
	}

	switch kind {
	case "stickers":
		tpl, _ := printtpl.LoadSticker(s.Store.DB, contestID)
		if spec.Template != nil {
			tpl = *spec.Template
			tpl.Normalize()
		}
		if spec.Template != nil && len(items) == 0 {
			// 预览时尚无已排座选手：用示例数据
			items = append(items, item{SeatID: "preview", SeatCode: "A-01", RoomName: "1 号机房", TeamID: "team_demo", TeamName: "示例队伍", OrgName: "示例大学", ClassName: "计科 2401", User: "team001", Pass: "******"})
		}
		if spec.Limit > 0 && len(items) > spec.Limit {
			items = items[:spec.Limit]
		}
		if spec.Cols <= 0 {
			spec.Cols = tpl.Cols
		}
		if spec.Rows <= 0 {
			spec.Rows = tpl.Rows
		}
		// 模板按单元格坐标设计；行列与模板不同时按单元格比例缩放元素
		spec.MarginXMM, spec.MarginYMM, spec.GapXMM, spec.GapYMM = printtpl.StickerMarginX, printtpl.StickerMarginY, 0, 0
		cellW, cellH := printtpl.StickerCell(spec.Cols, spec.Rows)
		tplW, tplH := printtpl.StickerCell(tpl.Cols, tpl.Rows)
		perPage := spec.Cols * spec.Rows

		for idx, it := range items {
			posInPage := idx % perPage
			if posInPage == 0 {
				pdf.AddPage()
			}
			r := posInPage / spec.Cols
			c := posInPage % spec.Cols
			x := spec.MarginXMM + float64(c)*cellW
			y := spec.MarginYMM + float64(r)*cellH

			if tpl.Border {
				pdf.SetDrawColor(180, 180, 180)
				pdf.SetLineWidth(0.2)
				pdf.Rect(x, y, cellW, cellH, "D")
			}
			vars := map[string]string{
				"seat": it.SeatCode, "room": it.RoomName, "team": it.TeamName, "org": it.OrgName, "class": it.ClassName,
				"account": it.User, "password": it.Pass, "team_id": it.TeamID, "contest": contestName,
			}
			seatID, n := it.SeatID, idx
			pdf.ClipRect(x, y, cellW, cellH, false)
			printtpl.DrawElems(pdf, x, y, tpl.Elements, printtpl.DrawOpts{
				FontFam: fontFam, SX: cellW / tplW, SY: cellH / tplH, Vars: vars,
				QR: func(qx, qy, size float64) {
					setCode := s.Signer.Generate(scan.TypeSeat, contestID, seatID)
					if qrBytes, qerr := scan.RenderQRPNG(setCode, 180); qerr == nil {
						imgName := fmt.Sprintf("qr_set_%d", n)
						opt := gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
						pdf.RegisterImageOptionsReader(imgName, opt, bytes.NewReader(qrBytes))
						pdf.ImageOptions(imgName, qx, qy, size, size, false, opt, 0, "")
					}
				},
			})
			pdf.ClipEnd()
		}

	case "badges":
		// 2x4 A4 Contestant Badges with TEM QR code
		cols, rowsPer := 2, 4
		marginX, marginY, gapX, gapY := 10.0, 12.0, 6.0, 6.0
		cellW := (210.0 - 2*marginX - gapX) / float64(cols)
		cellH := (297.0 - 2*marginY - 3*gapY) / float64(rowsPer)
		perPage := cols * rowsPer
		for idx, it := range items {
			pos := idx % perPage
			if pos == 0 {
				pdf.AddPage()
			}
			r := pos / cols
			c := pos % cols
			x := marginX + float64(c)*(cellW+gapX)
			y := marginY + float64(r)*(cellH+gapY)

			pdf.SetDrawColor(37, 99, 235)
			pdf.SetLineWidth(0.6)
			pdf.Rect(x, y, cellW, cellH, "D")
			pdf.SetFillColor(30, 58, 138)
			pdf.Rect(x, y, cellW, 13, "F")

			pdf.SetTextColor(255, 255, 255)
			pdf.SetFont(fontFam, "B", 10)
			pdf.SetXY(x+4, y+3)
			pdf.CellFormat(cellW-8, 7, safeText(contestName+" · 参赛证"), "", 0, "C", false, 0, "")

			pdf.SetTextColor(15, 23, 42)
			pdf.SetFont(fontFam, "B", 16)
			pdf.SetXY(x+4, y+16)
			pdf.CellFormat(cellW-34, 8, safeText(it.TeamName), "", 0, "L", false, 0, "")

			pdf.SetFont(fontFam, "", 10)
			pdf.SetXY(x+4, y+26)
			pdf.CellFormat(cellW-34, 6, safeText("单位: "+it.OrgName), "", 0, "L", false, 0, "")
			pdf.SetXY(x+4, y+33)
			pdf.CellFormat(cellW-34, 6, safeText("机位: "+it.RoomName+" "+it.SeatCode), "", 0, "L", false, 0, "")
			pdf.SetXY(x+4, y+40)
			pdf.CellFormat(cellW-34, 6, safeText("编号: "+it.TeamID+"  账号: "+it.User), "", 0, "L", false, 0, "")

			temCode := s.Signer.Generate(scan.TypeTeamBadge, contestID, it.TeamID)
			if qrBytes, qerr := scan.RenderQRPNG(temCode, 180); qerr == nil {
				imgName := fmt.Sprintf("qr_tem_%d", idx)
				opt := gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
				pdf.RegisterImageOptionsReader(imgName, opt, bytes.NewReader(qrBytes))
				pdf.ImageOptions(imgName, x+cellW-29, y+17, 26, 26, false, opt, 0, "")
			}
		}

	case "passwords":
		perPage := 8
		for idx, it := range items {
			pos := idx % perPage
			if pos == 0 {
				pdf.AddPage()
			}
			y := 12.0 + float64(pos)*34.0
			pdf.SetDrawColor(120, 120, 120)
			pdf.SetDashPattern([]float64{2, 2}, 0)
			pdf.Rect(12, y, 186, 30, "D")
			pdf.SetDashPattern([]float64{}, 0)

			pdf.SetFont(fontFam, "B", 13)
			pdf.SetXY(16, y+5)
			pdf.CellFormat(178, 8, safeText(fmt.Sprintf("机位: %s (%s)   账号: %s   密码: %s", it.SeatCode, it.RoomName, it.User, it.Pass)), "", 0, "L", false, 0, "")
			pdf.SetFont(fontFam, "", 10)
			pdf.SetXY(16, y+16)
			pdf.CellFormat(178, 6, safeText(fmt.Sprintf("赛事: %s | 队伍: %s | 单位: %s", contestName, it.TeamName, it.OrgName)), "", 0, "L", false, 0, "")
		}

	default: // "signin" or "roster"
		perPage := 24
		sheetTitle := "签到表"
		if kind == "roster" {
			sheetTitle = "门口名单"
		}
		pos, lastRoom := 0, "<none>"
		for _, it := range items {
			// 门口名单每个机房单独起页，便于张贴
			if kind == "roster" && it.RoomName != lastRoom {
				pos = 0
			}
			lastRoom = it.RoomName
			if pos%perPage == 0 {
				pos = 0
				title := fmt.Sprintf("%s — %s", contestName, sheetTitle)
				if kind == "roster" {
					title = fmt.Sprintf("%s — %s — %s", contestName, it.RoomName, sheetTitle)
				}
				pdf.AddPage()
				pdf.SetFont(fontFam, "B", 13)
				pdf.SetXY(12, 10)
				pdf.CellFormat(186, 8, safeText(title), "", 0, "C", false, 0, "")
				pdf.SetFont(fontFam, "B", 10)
				pdf.SetXY(12, 20)
				pdf.CellFormat(32, 8, safeText("机位"), "1", 0, "C", false, 0, "")
				pdf.CellFormat(56, 8, safeText("队伍名称"), "1", 0, "C", false, 0, "")
				pdf.CellFormat(48, 8, safeText("学校 / 单位"), "1", 0, "C", false, 0, "")
				pdf.CellFormat(50, 8, safeText("签到签字 / 备注"), "1", 0, "C", false, 0, "")
			}
			y := 28.0 + float64(pos)*10.5
			pos++
			pdf.SetFont(fontFam, "", 9)
			pdf.SetXY(12, y)
			pdf.CellFormat(32, 10.5, safeText(it.SeatCode), "1", 0, "C", false, 0, "")
			pdf.CellFormat(56, 10.5, safeText(it.TeamName), "1", 0, "L", false, 0, "")
			pdf.CellFormat(48, 10.5, safeText(it.OrgName), "1", 0, "L", false, 0, "")
			pdf.CellFormat(50, 10.5, "", "1", 0, "C", false, 0, "")
		}
	}

	if pdf.PageCount() == 0 {
		pdf.AddPage()
		pdf.SetFont(fontFam, "", 12)
		pdf.Text(20, 30, safeText("暂无已报名参赛队伍。"))
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SwapTeamsSeats 互换两个参赛方的机位（赛中特殊情况：坐错位置、两人对调）。
// 两个参赛方都必须已排座；待送气球、排队打印随人迁移；两台考试机重新接管各自的新参赛方。
func (s *Service) SwapTeamsSeats(contestID, teamA, teamB string) error {
	if teamA == "" || teamB == "" || teamA == teamB {
		return fmt.Errorf("请选择两个不同的参赛方")
	}
	type pos struct{ seat, code, room, roomName, device string }
	load := func(tid string) (pos, error) {
		var p pos
		var dev sql.NullString
		err := s.Store.DB.QueryRow(`SELECT sa.seat_id, st.seat_code, st.room_id, r.name, sa.device_id
			FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id JOIN rooms r ON r.id = st.room_id
			WHERE sa.contest_id = ? AND sa.team_id = ?`, contestID, tid).Scan(&p.seat, &p.code, &p.room, &p.roomName, &dev)
		p.device = dev.String
		return p, err
	}
	a, err := load(teamA)
	if err != nil {
		return fmt.Errorf("第一个参赛方还没有排座")
	}
	b, err := load(teamB)
	if err != nil {
		return fmt.Errorf("第二个参赛方还没有排座")
	}
	// 机位上的考试机（按机位查，排座里的 device_id 可能为空）
	devOf := func(seat string) string {
		var c string
		_ = s.Store.DB.QueryRow(`SELECT client_id FROM devices WHERE seat_id = ? ORDER BY last_seen_at DESC LIMIT 1`, seat).Scan(&c)
		return c
	}
	devA, devB := devOf(a.seat), devOf(b.seat)
	tx, err := s.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Format(time.RFC3339)
	if _, err := tx.Exec(`DELETE FROM seat_assignments WHERE contest_id = ? AND team_id IN (?, ?)`, contestID, teamA, teamB); err != nil {
		return err
	}
	for _, row := range [][4]string{{b.seat, teamA, devB}, {a.seat, teamB, devA}} {
		if _, err := tx.Exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at) VALUES (?, ?, ?, ?, ?)`, contestID, row[0], row[1], row[2], now); err != nil {
			return err
		}
	}
	for _, mv := range []struct {
		tid string
		to  pos
	}{{teamA, b}, {teamB, a}} {
		_, _ = tx.Exec(`UPDATE balloon_tasks SET room_id=?, room_name=?, seat_code=? WHERE contest_id=? AND team_id=? AND status != 'DELIVERED'`, mv.to.room, mv.to.roomName, mv.to.code, contestID, mv.tid)
		_, _ = tx.Exec(`UPDATE print_jobs SET room_id=?, room_name=?, seat_code=? WHERE contest_id=? AND team_id=? AND status != 'DELIVERED'`, mv.to.room, mv.to.roomName, mv.to.code, contestID, mv.tid)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if s.CtrlHub != nil {
		for _, t := range []struct{ dev, tid, seat, code string }{{devB, teamA, b.seat, b.code}, {devA, teamB, a.seat, a.code}} {
			if t.dev != "" {
				s.CtrlHub.DispatchCommand(contestID, control.Scope{Type: "CLIENT", Target: t.dev},
					"HOT_TAKEOVER_SEAT", map[string]string{"contest_id": contestID, "team_id": t.tid, "seat_id": t.seat, "seat_code": t.code}, "seat_swap")
			}
		}
	}
	if s.CDS != nil {
		if teams, err := s.CDS.BuildGraftedTeams(contestID, true); err == nil {
			for _, t := range teams {
				if t["id"] == teamA || t["id"] == teamB {
					tid, _ := t["id"].(string)
					_, _ = s.CDS.AppendEvent(contestID, "teams", &tid, t, false)
				}
			}
		}
	}
	return nil
}
