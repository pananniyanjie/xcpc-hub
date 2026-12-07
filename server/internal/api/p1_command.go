package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"
)

// handleCommandScreen GET /api/v1/contests/{cid}/screen/command —— 指挥大屏聚合数据（原型 screen-command.html）。
//
// 含监考与设备信息，必须是登录的工作人员（总览/监考墙/大屏控制权限之一）；
// 机位、告警、工单按账号的机房范围过滤。
func (s *Server) handleCommandScreen(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	subj := s.resolveRequestSubject(r)
	allows := func(room string) bool { return subj == nil || room == "" || subj.AllowsRoom(room) }

	var name, formal, startTime, stage string
	var durSec, frzSec int
	if err := s.Store.DB.QueryRow(`SELECT name, formal_name, start_time, duration_sec, freeze_duration_sec, exam_stage FROM contests WHERE id = ?`, cid).
		Scan(&name, &formal, &startTime, &durSec, &frzSec, &stage); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	now := s.NTP.Now()

	// ---- 检录与参赛 ----
	var offline, checkedIn, withAC, visibleTeams int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(hidden,0) = 0 AND COALESCE(participation_way,'offline') = 'offline'`, cid).Scan(&offline)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(hidden,0) = 0 AND COALESCE(participation_way,'offline') = 'offline' AND checkin_stage IN ('COUNTDOWN_LOCKED','RUNNING')`, cid).Scan(&checkedIn)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(hidden,0) = 0`, cid).Scan(&visibleTeams)
	_ = s.Store.DB.QueryRow(`
		SELECT COUNT(DISTINCT s.team_id) FROM judgements j JOIN submissions s ON s.contest_id = j.contest_id AND s.id = j.submission_id
		JOIN teams t ON t.contest_id = s.contest_id AND t.id = s.team_id
		WHERE j.contest_id = ? AND j.judgement_type_id = 'AC' AND COALESCE(t.hidden,0) = 0`, cid).Scan(&withAC)

	// ---- 提交趋势（每 10 分钟，按比赛相对时间） ----
	type bucket struct {
		Min int `json:"min"`
		Sub int `json:"sub"`
		AC  int `json:"ac"`
	}
	elapsedMin := 0
	if st, ok := ParseContestTime(startTime); ok && now.After(st) {
		elapsedMin = int(now.Sub(st).Minutes())
		if elapsedMin > durSec/60 {
			elapsedMin = durSec / 60
		}
	}
	nb := elapsedMin/10 + 1
	if nb > 60 {
		nb = 60
	}
	trend := make([]bucket, nb)
	for i := range trend {
		trend[i].Min = i * 10
	}
	var totalSub, totalAC int
	if rows, err := s.Store.DB.Query(`
		SELECT s.contest_time, COALESCE(j.judgement_type_id,'')
		FROM submissions s LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		WHERE s.contest_id = ?`, cid); err == nil {
		for rows.Next() {
			var ct, verdict string
			if rows.Scan(&ct, &verdict) != nil {
				continue
			}
			totalSub++
			if verdict == "AC" {
				totalAC++
			}
			i := int(relTimeSeconds(ct)) / 600
			if i < 0 {
				i = 0
			}
			if i >= len(trend) {
				i = len(trend) - 1
			}
			trend[i].Sub++
			if verdict == "AC" {
				trend[i].AC++
			}
		}
		rows.Close()
	}

	// ---- 气球与打印 ----
	var balTotal, balDone int
	var balAvg float64
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN status = 'DELIVERED' THEN 1 END) FROM balloon_tasks WHERE contest_id = ?`, cid).Scan(&balTotal, &balDone)
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(AVG((julianday(delivered_at) - julianday(created_at)) * 86400), 0) FROM balloon_tasks
		WHERE contest_id = ? AND status = 'DELIVERED' AND delivered_at IS NOT NULL AND delivered_at != ''`, cid).Scan(&balAvg)
	var prtTotal, prtDone int
	var prtAvg float64
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN status IN ('PRINTED','DELIVERED') THEN 1 END) FROM print_jobs WHERE contest_id = ? AND status != 'REJECTED'`, cid).Scan(&prtTotal, &prtDone)
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(AVG((julianday(printed_at) - julianday(created_at)) * 86400), 0) FROM print_jobs
		WHERE contest_id = ? AND printed_at IS NOT NULL AND printed_at != ''`, cid).Scan(&prtAvg)
	type station struct {
		RoomID   string `json:"room_id"`
		RoomName string `json:"room_name"`
		Paused   bool   `json:"paused"`
		PaperOut bool   `json:"paper_out"`
		Online   int    `json:"online"`
		Total    int    `json:"total"`
	}
	stations := []station{}
	stIdx := map[string]int{}
	roomVec := map[string]string{}
	if rows, err := s.Store.DB.Query(`SELECT id, name, COALESCE(print_paused,0), COALESCE(vector_elements,'[]') FROM rooms WHERE COALESCE(enabled,1) = 1 ORDER BY name`); err == nil {
		for rows.Next() {
			var st station
			var p int
			var vec string
			if rows.Scan(&st.RoomID, &st.RoomName, &p, &vec) == nil && allows(st.RoomID) {
				st.Paused = p == 1
				if !json.Valid([]byte(vec)) {
					vec = "[]"
				}
				roomVec[st.RoomID] = vec
				stIdx[st.RoomID] = len(stations)
				stations = append(stations, st)
			}
		}
		rows.Close()
	}
	if rows, err := s.Store.DB.Query(`SELECT room_id, status, COALESCE(telemetry_json,'{}') FROM devices WHERE client_type = 'balloon_printer' AND (contest_id = ? OR contest_id = '')`, cid); err == nil {
		for rows.Next() {
			var rid, st, tele string
			if rows.Scan(&rid, &st, &tele) != nil {
				continue
			}
			if i, ok := stIdx[rid]; ok {
				stations[i].Total++
				if st == "online" {
					stations[i].Online++
				}
				if containsTrue(tele, "paper_out") {
					stations[i].PaperOut = true
				}
			}
		}
		rows.Close()
	}
	// 只保留真正有打印机或已暂停的打印站
	activeStations := []station{}
	for _, st := range stations {
		if st.Total > 0 || st.Paused {
			activeStations = append(activeStations, st)
		}
	}

	// ---- 场馆态势（机位墙） ----
	seats, _, _ := s.computeSeatWall(cid, "all", nil)
	type seatDot struct {
		Code     string  `json:"code"`
		State    string  `json:"state"`
		Row      int     `json:"row"`
		Col      int     `json:"col"`
		PosX     float64 `json:"pos_x"`
		PosY     float64 `json:"pos_y"`
		TeamName string  `json:"team_name,omitempty"`
	}
	type roomView struct {
		ID       string          `json:"id"`
		Name     string          `json:"name"`
		Elements json.RawMessage `json:"vector_elements"`
		Seats    []seatDot       `json:"seats"`
		Danger   int             `json:"danger"`
		Warn     int             `json:"warn"`
	}
	roomName := map[string]string{}
	for _, st := range stations {
		roomName[st.RoomID] = st.RoomName
	}
	floatVal := func(v interface{}) float64 {
		switch f := v.(type) {
		case float64:
			return f
		case float32:
			return float64(f)
		case int:
			return float64(f)
		case int64:
			return float64(f)
		}
		return 0
	}
	roomMap := map[string]*roomView{}
	order := []string{}
	summary := map[string]int{"normal": 0, "warn": 0, "danger": 0, "offline": 0, "idle": 0}
	for _, st := range seats {
		rid, _ := st["room_id"].(string)
		if _, ok := stIdx[rid]; !ok || !allows(rid) {
			continue
		}
		rv := roomMap[rid]
		if rv == nil {
			vec := roomVec[rid]
			if vec == "" {
				vec = "[]"
			}
			rv = &roomView{ID: rid, Name: roomName[rid], Elements: json.RawMessage(vec)}
			if rv.Name == "" {
				rv.Name = rid
			}
			roomMap[rid] = rv
			order = append(order, rid)
		}
		state, _ := st["wall_state"].(string)
		switch state {
		case "danger":
			rv.Danger++
			summary["danger"]++
		case "warn":
			rv.Warn++
			summary["warn"]++
		case "offline":
			summary["offline"]++
		case "normal":
			summary["normal"]++
		default:
			summary["idle"]++
		}
		code, _ := st["seat_code"].(string)
		tname, _ := st["team_name"].(string)
		rv.Seats = append(rv.Seats, seatDot{
			Code: code, State: state,
			Row: intOf(st["row_idx"]), Col: intOf(st["col_idx"]),
			PosX: floatVal(st["pos_x"]), PosY: floatVal(st["pos_y"]),
			TeamName: tname,
		})
	}
	rooms := []roomView{}
	for _, rid := range order {
		rv := roomMap[rid]
		hasPos := false
		hasRC := false
		for _, sd := range rv.Seats {
			if sd.PosX != 0 || sd.PosY != 0 {
				hasPos = true
			}
			if sd.Row != 0 || sd.Col != 0 {
				hasRC = true
			}
		}
		if !hasPos {
			for i := range rv.Seats {
				r, c := rv.Seats[i].Row, rv.Seats[i].Col
				if !hasRC {
					r, c = i/10, i%10
				}
				rv.Seats[i].PosX = float64(c) * 112
				rv.Seats[i].PosY = float64(r) * 80
			}
			rv.Elements = json.RawMessage("[]")
		}
		rooms = append(rooms, *rv)
	}

	// ---- 告警与求助 ----
	type event struct {
		Kind     string `json:"kind"` // alert | ticket
		Level    string `json:"level"`
		Title    string `json:"title"`
		SeatCode string `json:"seat_code"`
		TeamName string `json:"team_name"`
		Status   string `json:"status"`
		At       string `json:"at"`
		ID       string `json:"id"`
	}
	events := []event{}
	var alertDanger, alertWarn, openTickets int
	var focus *event
	// 待处置的高危告警（08 §3：多条并存时按时间轮流聚焦，处置完毕后恢复）
	focusList := []event{}
	if rows, err := s.Store.DB.Query(`
		SELECT a.id, a.room_id, a.seat_code, COALESCE(t.name,''), a.severity, a.title, a.status, a.created_at
		FROM proctor_alerts a LEFT JOIN teams t ON t.contest_id = a.contest_id AND t.id = a.team_id
		WHERE a.contest_id = ? AND a.status IN ('OPEN','ACKNOWLEDGED')
		ORDER BY a.created_at DESC LIMIT 300`, cid); err == nil {
		for rows.Next() {
			var e event
			var rid, sev string
			if rows.Scan(&e.ID, &rid, &e.SeatCode, &e.TeamName, &sev, &e.Title, &e.Status, &e.At) != nil || !allows(rid) {
				continue
			}
			e.Kind = "alert"
			high := sev == "CRITICAL" || sev == "HIGH"
			if high {
				e.Level = "danger"
			} else {
				e.Level = "warn"
			}
			if e.Status == "OPEN" {
				if high {
					alertDanger++
				} else {
					alertWarn++
				}
			}
			if high && e.Status == "OPEN" {
				if focus == nil {
					ec := e
					focus = &ec
				}
				if len(focusList) < 20 {
					focusList = append(focusList, e)
				}
			}
			if len(events) < 12 {
				events = append(events, e)
			}
		}
		rows.Close()
	}
	// 查询按时间倒序，轮流聚焦按发生先后
	for i, j := 0, len(focusList)-1; i < j; i, j = i+1, j-1 {
		focusList[i], focusList[j] = focusList[j], focusList[i]
	}
	if rows, err := s.Store.DB.Query(`
		SELECT k.id, k.room_id, k.seat_code, COALESCE(t.name,''), k.message, k.status, k.created_at
		FROM floor_tickets k LEFT JOIN teams t ON t.contest_id = k.contest_id AND t.id = k.team_id
		WHERE k.contest_id = ? ORDER BY k.created_at DESC LIMIT 100`, cid); err == nil {
		n := 0
		for rows.Next() {
			var e event
			var rid string
			if rows.Scan(&e.ID, &rid, &e.SeatCode, &e.TeamName, &e.Title, &e.Status, &e.At) != nil || !allows(rid) {
				continue
			}
			if e.Status == "OPEN" {
				openTickets++
			}
			if n < 8 {
				e.Kind, e.Level = "ticket", "ticket"
				events = append(events, e)
				n++
			}
		}
		rows.Close()
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].At > events[j].At })
	if len(events) > 8 {
		events = events[:8]
	}

	// ---- 终端与服务 ----
	var examOn, examTotal, prnOn, prnTotal, scrOn, scrTotal, liveFeeds int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN status='online' THEN 1 END), COUNT(CASE WHEN status='online' AND COALESCE(hls_stream_url,'') != '' THEN 1 END) FROM devices WHERE contest_id = ? AND client_type = 'exam'`, cid).Scan(&examTotal, &examOn, &liveFeeds)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN status='online' THEN 1 END) FROM devices WHERE (contest_id = ? OR contest_id = '') AND client_type IN ('balloon_printer','code_printer')`, cid).Scan(&prnTotal, &prnOn)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN status='online' THEN 1 END) FROM devices WHERE (contest_id = ? OR contest_id = '') AND client_type IN ('screen','command')`, cid).Scan(&scrTotal, &scrOn)
	t0 := time.Now()
	var one int
	dbOK := s.Store.DB.QueryRow(`SELECT 1`).Scan(&one) == nil
	dbMs := float64(time.Since(t0).Microseconds()) / 1000

	upstream := map[string]interface{}{"type": "manual", "running": false}
	var upType string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(upstream_type,'manual') FROM contests WHERE id = ?`, cid).Scan(&upType)
	upstream["type"] = upType
	if s.Adapter != nil {
		for _, st := range s.Adapter.AllStatuses() {
			if st.ContestID != cid {
				continue
			}
			upstream["running"] = st.Running
			upstream["last_error"] = st.LastError
			if !st.LastSyncAt.IsZero() {
				upstream["lag_sec"] = float64(time.Since(st.LastSyncAt).Milliseconds()/100) / 10
			}
		}
	}
	ntp := s.NTP.Status()

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"participation_mode": s.participationMode(cid),
		"contest": map[string]interface{}{
			"name": name, "formal_name": formal, "start_time": startTime, "duration_sec": durSec,
			"freeze_duration_sec": frzSec, "exam_stage": stage, "frozen": s.CDS.IsContestFrozenForPublic(cid),
		},
		"checkin": map[string]interface{}{
			"offline_teams": offline, "checked_in": checkedIn, "absent": max0(offline - checkedIn),
			"teams": visibleTeams, "with_ac": withAC, "zero_solved": max0(visibleTeams - withAC),
		},
		"trend": map[string]interface{}{"buckets": trend, "total_sub": totalSub, "total_ac": totalAC},
		"logistics": map[string]interface{}{
			"balloon_total": balTotal, "balloon_done": balDone, "balloon_avg_sec": int(balAvg),
			"print_total": prtTotal, "print_done": prtDone, "print_avg_sec": int(prtAvg),
			"stations": activeStations,
		},
		"venue":  map[string]interface{}{"rooms": rooms, "summary": summary},
		"alerts": map[string]interface{}{"danger": alertDanger, "warn": alertWarn, "tickets": openTickets, "events": events, "focus": focus, "focus_list": focusList},
		"system": map[string]interface{}{
			"exam_online": examOn, "exam_total": examTotal, "printer_online": prnOn, "printer_total": prnTotal,
			"screen_online": scrOn, "screen_total": scrTotal, "live_feeds": liveFeeds,
			"uptime_sec": int(time.Since(s.StartedAt).Seconds()), "db_ok": dbOK, "db_ms": dbMs,
			"upstream": upstream, "ntp_offset_ms": ntp.OffsetMs, "ntp_upstream_online": ntp.UpstreamOnline,
		},
		"server_time": now.Format(time.RFC3339),
	})
}

func max0(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

// containsTrue 粗略判断遥测 JSON 中某个布尔字段为 true。
func containsTrue(raw, key string) bool {
	m := map[string]interface{}{}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return false
	}
	v, _ := m[key].(bool)
	return v
}
