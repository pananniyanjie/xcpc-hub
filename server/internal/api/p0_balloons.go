package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
)

// 气球派送页（原型 console-balloons.html）：看板与统计、打印站状态、领取/改派/撤销送达、派送设置、导出。

type balloonRow struct {
	ID           string `json:"id"`
	ProblemLabel string `json:"problem_label"`
	RGB          string `json:"rgb"`
	ColorName    string `json:"color_name"`
	RoomID       string `json:"room_id"`
	RoomName     string `json:"room_name"`
	SeatCode     string `json:"seat_code"`
	TeamID       string `json:"team_id"`
	TeamName     string `json:"team_name"`
	OrgName      string `json:"org_name"`
	FirstBlood   bool   `json:"is_first_blood"`
	Status       string `json:"status"`
	Rider        string `json:"rider_id"`
	Reprints     int    `json:"reprint_count"`
	CreatedAt    string `json:"created_at"`
	PrintedAt    string `json:"printed_at"`
	DeliveredAt  string `json:"delivered_at"`
}

// balloonTimeoutMin 读取赛事配置中的气球超时阈值（默认 10 分钟），与总览指标一致。
func (s *Server) balloonTimeoutMin(cid string) int {
	var raw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(balloon_config,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw)
	var cfg struct {
		TimeoutMin int `json:"timeout_min"`
	}
	_ = json.Unmarshal([]byte(raw), &cfg)
	if cfg.TimeoutMin <= 0 {
		return 10
	}
	return cfg.TimeoutMin
}

func (s *Server) riderName(r *http.Request) string {
	if subj := s.resolveRequestSubject(r); subj != nil {
		if subj.DisplayName != "" {
			return subj.DisplayName
		}
		return subj.Username
	}
	return "staff"
}

func (s *Server) queryBalloons(r *http.Request, cid string) []balloonRow {
	subj := s.resolveRequestSubject(r)
	rows, err := s.Store.DB.Query(`
		SELECT b.id, b.problem_label, b.rgb, b.color_name, b.room_id, COALESCE(NULLIF(b.room_name,''), rm.name, b.room_id), b.seat_code,
		       b.team_id, COALESCE(t.name,''), COALESCE(o.name, t.department_name, ''), b.is_first_blood, b.status, b.rider_id,
		       b.reprint_count, b.created_at, COALESCE(b.printed_at,''), COALESCE(b.delivered_at,'')
		FROM balloon_tasks b
		LEFT JOIN teams t ON t.contest_id = b.contest_id AND t.id = b.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN rooms rm ON rm.id = b.room_id
		WHERE b.contest_id = ?
		ORDER BY b.created_at ASC
	`, cid)
	out := []balloonRow{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var b balloonRow
		var fb int
		if rows.Scan(&b.ID, &b.ProblemLabel, &b.RGB, &b.ColorName, &b.RoomID, &b.RoomName, &b.SeatCode, &b.TeamID, &b.TeamName,
			&b.OrgName, &fb, &b.Status, &b.Rider, &b.Reprints, &b.CreatedAt, &b.PrintedAt, &b.DeliveredAt) != nil {
			continue
		}
		if subj != nil && b.RoomID != "" && !subj.AllowsRoom(b.RoomID) {
			continue
		}
		b.FirstBlood = fb == 1
		out = append(out, b)
	}
	return out
}

// handleBalloonBoard GET /contests/{cid}/balloons/board
func (s *Server) handleBalloonBoard(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	list := s.queryBalloons(r, cid)
	now := s.NTP.Now()
	timeout := s.balloonTimeoutMin(cid)

	// 平均送达时长：近 30 分钟内送达的（创建 → 送达），以及上一时段对比
	var cur, prev time.Duration
	var curN, prevN, overdue int
	for _, b := range list {
		ct, e1 := time.Parse(time.RFC3339, b.CreatedAt)
		if b.Status != "DELIVERED" {
			if e1 == nil && now.Sub(ct) >= time.Duration(timeout)*time.Minute {
				overdue++
			}
			continue
		}
		dt, e2 := time.Parse(time.RFC3339, b.DeliveredAt)
		if e1 != nil || e2 != nil || dt.Before(ct) {
			continue
		}
		switch age := now.Sub(dt); {
		case age <= 30*time.Minute:
			cur += dt.Sub(ct)
			curN++
		case age <= 60*time.Minute:
			prev += dt.Sub(ct)
			prevN++
		}
	}
	avg := func(d time.Duration, n int) int {
		if n == 0 {
			return -1
		}
		return int((d / time.Duration(n)).Seconds())
	}

	// 打印站：按机房汇总在线打印机、暂停状态与积压
	var signoff string
	var contestPaused int
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(balloon_signoff_mode,'MANUAL_SIGN'), balloon_print_paused FROM contests WHERE id = ?`, cid).Scan(&signoff, &contestPaused)
	type printer struct {
		ClientID string `json:"client_id"`
		Online   bool   `json:"online"`
		PaperOut bool   `json:"paper_out"`
		Paused   bool   `json:"paused"`
		Queue    int    `json:"queue"`
	}
	type station struct {
		RoomID   string    `json:"room_id"`
		RoomName string    `json:"room_name"`
		Paused   bool      `json:"paused"`
		Backlog  int       `json:"backlog"`
		Printers []printer `json:"printers"`
	}
	stations := map[string]*station{}
	get := func(rid, name string) *station {
		if st, ok := stations[rid]; ok {
			return st
		}
		st := &station{RoomID: rid, RoomName: name, Printers: []printer{}}
		stations[rid] = st
		return st
	}
	subj := s.resolveRequestSubject(r)
	live := map[string]bool{}
	for _, c := range s.CtrlHub.OnlineSnapshot() {
		live[c.ClientID] = true
	}
	if rows, err := s.Store.DB.Query(`
		SELECT d.client_id, d.room_id, COALESCE(rm.name, d.room_id), d.status, COALESCE(d.telemetry_json,'{}'), d.last_seen_at
		FROM devices d LEFT JOIN rooms rm ON rm.id = d.room_id
		WHERE d.client_type = 'balloon_printer' AND (d.contest_id = ? OR d.contest_id = '')`, cid); err == nil {
		for rows.Next() {
			var p printer
			var rid, rname, status, tele, lsa string
			if rows.Scan(&p.ClientID, &rid, &rname, &status, &tele, &lsa) != nil {
				continue
			}
			if subj != nil && rid != "" && !subj.AllowsRoom(rid) {
				continue
			}
			p.Online = status == "online"
			if ls, e := time.Parse(time.RFC3339, lsa); p.Online && e == nil && now.Sub(ls) > 30*time.Second {
				p.Online = live[p.ClientID]
			}
			var t struct {
				PaperOut bool `json:"paper_out"`
				Paused   bool `json:"paused"`
				Queue    int  `json:"pending_queue_count"`
			}
			_ = json.Unmarshal([]byte(tele), &t)
			p.PaperOut, p.Paused, p.Queue = t.PaperOut, t.Paused, t.Queue
			if rid == "" {
				rname = "全场"
			}
			st := get(rid, rname)
			st.Printers = append(st.Printers, p)
		}
		rows.Close()
	}
	for _, b := range list {
		if b.Status == "PENDING" {
			get(b.RoomID, b.RoomName).Backlog++
		}
	}
	if rows, err := s.Store.DB.Query(`SELECT id, print_paused FROM rooms`); err == nil {
		for rows.Next() {
			var id string
			var pp int
			if rows.Scan(&id, &pp) == nil {
				if st, ok := stations[id]; ok {
					st.Paused = pp == 1
				}
			}
		}
		rows.Close()
	}
	stList := make([]*station, 0, len(stations))
	for _, st := range stations {
		if contestPaused == 1 {
			st.Paused = true
		}
		stList = append(stList, st)
	}
	sort.Slice(stList, func(i, j int) bool { return stList[i].RoomName < stList[j].RoomName })

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"tasks":            list,
		"timeout_min":      timeout,
		"signoff_mode":     signoff,
		"contest_paused":   contestPaused == 1,
		"avg_delivery_sec": avg(cur, curN),
		"prev_avg_sec":     avg(prev, prevN),
		"overdue":          overdue,
		"stations":         stList,
		"server_time":      now.Format(time.RFC3339),
	})
}

func (s *Server) loadBalloon(w http.ResponseWriter, r *http.Request) (id, cid, status, rider, deliveredAt string, ok bool) {
	id = r.PathValue("id")
	var roomID string
	if err := s.Store.DB.QueryRow(`SELECT contest_id, status, rider_id, room_id, COALESCE(delivered_at,'') FROM balloon_tasks WHERE id = ?`, id).
		Scan(&cid, &status, &rider, &roomID, &deliveredAt); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "气球任务不存在"})
		return
	}
	if subj := s.resolveRequestSubject(r); subj != nil && roomID != "" && !subj.AllowsRoom(roomID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的操作权限"})
		return
	}
	ok = true
	return
}

func (s *Server) publishBalloon(cid, id string) {
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "balloon", Payload: s.LogiSvc.GetBalloonTaskDetail(id)})
}

// handleClaimBalloon POST /balloons/{id}/claim —— 志愿者领取派送任务。
func (s *Server) handleClaimBalloon(w http.ResponseWriter, r *http.Request) {
	id, cid, status, rider, _, ok := s.loadBalloon(w, r)
	if !ok {
		return
	}
	me := s.riderName(r)
	switch {
	case status == "DELIVERED":
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该气球已送达"})
		return
	case status == "CLAIMED" && rider != me:
		respondJSON(w, http.StatusConflict, map[string]string{"error": rider + " 已领取该任务"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE balloon_tasks SET status = 'CLAIMED', rider_id = ? WHERE id = ? AND status != 'DELIVERED'`, me, id)
	s.publishBalloon(cid, id)
	respondJSON(w, http.StatusOK, map[string]string{"id": id, "status": "CLAIMED", "rider_id": me})
}

// handleAssignBalloon POST /balloons/{id}/assign {rider} —— 协调员改派；rider 为空表示退回待领取。
func (s *Server) handleAssignBalloon(w http.ResponseWriter, r *http.Request) {
	id, cid, status, rider, _, ok := s.loadBalloon(w, r)
	if !ok {
		return
	}
	var req struct {
		Rider string `json:"rider"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.Rider = strings.TrimSpace(req.Rider)
	if status == "DELIVERED" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该气球已送达，无需改派"})
		return
	}
	if req.Rider == "" {
		_, _ = s.Store.DB.Exec(`UPDATE balloon_tasks SET status = CASE WHEN printed_at IS NULL THEN 'PENDING' ELSE 'PRINTED' END, rider_id = '' WHERE id = ?`, id)
	} else {
		_, _ = s.Store.DB.Exec(`UPDATE balloon_tasks SET status = 'CLAIMED', rider_id = ? WHERE id = ?`, req.Rider, id)
	}
	detail := "退回待领取"
	if req.Rider != "" {
		detail = fmt.Sprintf("%s → %s", strings.TrimSpace(rider+" "), req.Rider)
	}
	s.auditFromReq(r, cid, "改派气球任务", "balloon", id, detail, "low")
	s.publishBalloon(cid, id)
	respondJSON(w, http.StatusOK, map[string]string{"id": id, "rider_id": req.Rider})
}

// handleUndeliverBalloon POST /balloons/{id}/undeliver —— 撤销误点的“送达”（10 分钟内，本人或协调员）。
func (s *Server) handleUndeliverBalloon(w http.ResponseWriter, r *http.Request) {
	id, cid, status, rider, deliveredAt, ok := s.loadBalloon(w, r)
	if !ok {
		return
	}
	if status != "DELIVERED" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该气球尚未送达"})
		return
	}
	subj := s.resolveRequestSubject(r)
	isManager := subj == nil || subj.HasPerm("balloon.manage")
	var deliveredBy string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(delivered_by,'') FROM balloon_tasks WHERE id = ?`, id).Scan(&deliveredBy)
	if me := s.riderName(r); rider != me && deliveredBy != me && !isManager {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "只能撤销自己标记的送达"})
		return
	}
	if dt, err := time.Parse(time.RFC3339, deliveredAt); err == nil && s.NTP.Now().Sub(dt) > 10*time.Minute {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "已超过 10 分钟，无法撤销"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE balloon_tasks SET status = CASE WHEN rider_id != '' THEN 'CLAIMED' WHEN printed_at IS NULL THEN 'PENDING' ELSE 'PRINTED' END, delivered_at = NULL, delivered_by = '' WHERE id = ?`, id)
	s.auditFromReq(r, cid, "撤销气球送达", "balloon", id, "", "low")
	s.publishBalloon(cid, id)
	respondJSON(w, http.StatusOK, map[string]string{"id": id})
}

// handleBalloonRiders GET /contests/{cid}/balloons/riders?room_id= —— 可接派送任务的工作人员及手上任务数。
func (s *Server) handleBalloonRiders(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	roomID := r.URL.Query().Get("room_id")
	busy := map[string]int{}
	if rows, err := s.Store.DB.Query(`SELECT rider_id, COUNT(*) FROM balloon_tasks WHERE contest_id = ? AND status = 'CLAIMED' AND rider_id != '' GROUP BY rider_id`, cid); err == nil {
		for rows.Next() {
			var a string
			var n int
			if rows.Scan(&a, &n) == nil {
				busy[a] = n
			}
		}
		rows.Close()
	}
	type rider struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Scope       string `json:"scope"`
		Busy        int    `json:"busy"`
	}
	out := []rider{}
	var names []string
	if rows, err := s.Store.DB.Query(`SELECT username FROM portal_users WHERE COALESCE(status,'active') != 'disabled' ORDER BY username`); err == nil {
		for rows.Next() {
			var u string
			if rows.Scan(&u) == nil {
				names = append(names, u)
			}
		}
		rows.Close()
	}
	for _, u := range names {
		subj := s.Store.ResolveSubject(u, cid)
		if subj == nil || !subj.HasPerm("balloon.deliver") || (roomID != "" && !subj.AllowsTarget("balloon.deliver", cid, roomID, "", "")) {
			continue
		}
		name := subj.DisplayName
		if name == "" {
			name = u
		}
		scope := "全部机房"
		if !subj.HasWildcard && len(subj.RoomScopes) > 0 && !containsStr(subj.RoomScopes, "all") && !containsStr(subj.RoomScopes, "*") {
			scope = strings.Join(s.roomNames(subj.RoomScopes), "、")
		}
		out = append(out, rider{Username: u, DisplayName: name, Scope: scope, Busy: busy[name]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Busy < out[j].Busy })
	respondJSON(w, http.StatusOK, map[string]interface{}{"riders": out})
}

// handleSaveBalloonSettings PUT /contests/{cid}/balloons/settings —— 签收方式与超时提醒阈值。
func (s *Server) handleSaveBalloonSettings(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		SignoffMode string `json:"signoff_mode"`
		TimeoutMin  int    `json:"timeout_min"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.SignoffMode != "MANUAL_SIGN" && req.SignoffMode != "AUTO_SIGN_ON_PRINT" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择签收方式"})
		return
	}
	if req.TimeoutMin < 1 || req.TimeoutMin > 120 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "超时提醒需在 1 ~ 120 分钟之间"})
		return
	}
	var raw string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(balloon_config,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw); err == sql.ErrNoRows {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	cfg := map[string]interface{}{}
	_ = json.Unmarshal([]byte(raw), &cfg)
	cfg["timeout_min"] = req.TimeoutMin
	b, _ := json.Marshal(cfg)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET balloon_signoff_mode = ?, balloon_config = ? WHERE id = ?`, req.SignoffMode, string(b), cid)
	s.auditFromReq(r, cid, "修改气球派送设置", "contest", cid, fmt.Sprintf("签收方式 %s · 超时 %d 分钟", req.SignoffMode, req.TimeoutMin), "low")
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "balloon", Payload: map[string]interface{}{"settings": true}})
	respondJSON(w, http.StatusOK, map[string]interface{}{"signoff_mode": req.SignoffMode, "timeout_min": req.TimeoutMin})
}

// handleExportBalloonsCSV GET /contests/{cid}/balloons.csv
func (s *Server) handleExportBalloonsCSV(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	list := s.queryBalloons(r, cid)
	statusCN := map[string]string{"PENDING": "待打印", "PRINTED": "待领取", "CLAIMED": "派送中", "DELIVERED": "已送达"}
	esc := func(v string) string {
		if strings.ContainsAny(v, ",\"\n") {
			return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
		}
		return v
	}
	var b strings.Builder
	b.WriteString(string(rune(0xFEFF)))
	b.WriteString("题目,颜色,一血,机房,机位,队伍,学校,状态,派送人,补打次数,通过时间,打印时间,送达时间,用时(秒)\n")
	for _, t := range list {
		fb := ""
		if t.FirstBlood {
			fb = "是"
		}
		dur := ""
		ct, e1 := time.Parse(time.RFC3339, t.CreatedAt)
		dt, e2 := time.Parse(time.RFC3339, t.DeliveredAt)
		if e1 == nil && e2 == nil {
			dur = fmt.Sprint(int(dt.Sub(ct).Seconds()))
		}
		f := []string{t.ProblemLabel, t.ColorName, fb, t.RoomName, t.SeatCode, t.TeamName, t.OrgName, statusCN[t.Status], t.Rider,
			fmt.Sprint(t.Reprints), t.CreatedAt, t.PrintedAt, t.DeliveredAt, dur}
		for i := range f {
			f[i] = esc(f[i])
		}
		b.WriteString(strings.Join(f, ",") + "\n")
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="balloons-%s.csv"`, cid))
	_, _ = w.Write([]byte(b.String()))
}
