package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
)

// 05 §7 代码打印：队列表格（预览 PDF、重打、取消）、打印站卡片、规则设置（每队页数上限、单次页数上限、是否打印封面）。
// 状态：QUEUED 排队 → PRINTED 已打印（打印站回执）→ DELIVERED 已送达（扫码核销）；REJECTED 已取消（不计入配额）。

type printConfig struct {
	MaxTeamPages   int  `json:"max_team_pages"`
	MaxSinglePages int  `json:"max_single_pages"`
	CoverPage      bool `json:"cover_page"`
	CooldownSec    int  `json:"cooldown_sec"`
}

func (s *Server) loadPrintConfig(cid string) printConfig {
	cfg := printConfig{MaxTeamPages: 20, MaxSinglePages: 10, CoverPage: true}
	var raw string
	var legacyMax, cooldown int
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(print_config,''), COALESCE(code_print_max_pages,0), COALESCE(code_print_cooldown_sec,0) FROM contests WHERE id = ?`, cid).Scan(&raw, &legacyMax, &cooldown)
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.CooldownSec == 0 {
		cfg.CooldownSec = cooldown
	}
	return cfg
}

func (s *Server) handlePrintBoard(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	subj := s.resolveRequestSubject(r)
	cfg := s.loadPrintConfig(cid)
	jobs := []map[string]any{}
	used := map[string]int{}
	rows, err := s.Store.DB.Query(`SELECT p.id, p.team_id, COALESCE(t.name,''), p.room_id, p.room_name, p.seat_code, p.filename, p.language, p.page_count, p.status,
		p.reprint_count, p.created_at, COALESCE(p.printed_at,''), COALESCE(p.delivered_at,'')
		FROM print_jobs p LEFT JOIN teams t ON t.id = p.team_id AND t.contest_id = p.contest_id
		WHERE p.contest_id = ? ORDER BY p.created_at DESC LIMIT 1000`, cid)
	if err == nil {
		for rows.Next() {
			var id, tid, tname, rid, rname, seat, fn, lang, st, cat, pat, dat string
			var pc, rc int
			if rows.Scan(&id, &tid, &tname, &rid, &rname, &seat, &fn, &lang, &pc, &st, &rc, &cat, &pat, &dat) != nil {
				continue
			}
			if rid != "" && subj != nil && !subj.AllowsRoom(rid) {
				continue
			}
			if st != "REJECTED" {
				used[tid] += pc
			}
			jobs = append(jobs, map[string]any{"id": id, "team_id": tid, "team_name": tname, "room_id": rid, "room_name": rname, "seat_code": seat, "filename": fn, "language": lang,
				"page_count": pc, "status": st, "reprint_count": rc, "created_at": cat, "printed_at": pat, "delivered_at": dat, "pdf_url": "/api/v1/prints/" + id + "/pdf"})
		}
		rows.Close()
	}
	for _, j := range jobs {
		j["team_used_pages"] = used[j["team_id"].(string)]
	}
	// 打印站：气球 / 代码打印客户端按机房汇总
	type printer struct {
		ClientID string `json:"client_id"`
		Name     string `json:"name"`
		Type     string `json:"type"`
		Online   bool   `json:"online"`
		PaperOut bool   `json:"paper_out"`
		Paused   bool   `json:"paused"`
		Queue    int    `json:"queue"`
	}
	stations := map[string]*struct {
		RoomID   string    `json:"room_id"`
		RoomName string    `json:"room_name"`
		Backlog  int       `json:"backlog"`
		Printers []printer `json:"printers"`
	}{}
	order := []string{}
	roomNames := map[string]string{}
	if rr, err := s.Store.DB.Query(`SELECT id, name FROM rooms`); err == nil {
		for rr.Next() {
			var id, n string
			if rr.Scan(&id, &n) == nil {
				roomNames[id] = n
			}
		}
		rr.Close()
	}
	if dr, err := s.Store.DB.Query(`SELECT client_id, name, client_type, room_id, status, COALESCE(telemetry_json,'{}'), last_seen_at FROM devices
		WHERE client_type IN ('code_printer','balloon_printer') AND (contest_id = ? OR contest_id = '') ORDER BY room_id, client_id`, cid); err == nil {
		now := time.Now()
		for dr.Next() {
			var p printer
			var rid, st, tele, seen string
			if dr.Scan(&p.ClientID, &p.Name, &p.Type, &rid, &st, &tele, &seen) != nil {
				continue
			}
			t, _ := time.Parse(time.RFC3339, seen)
			p.Online = st == "online" && now.Sub(t) < 2*time.Minute
			var tm map[string]any
			_ = json.Unmarshal([]byte(tele), &tm)
			p.PaperOut, _ = tm["paper_out"].(bool)
			p.Paused, _ = tm["paused"].(bool)
			if q, ok := tm["queue_depth"].(float64); ok {
				p.Queue = int(q)
			} else if q, ok := tm["pending"].(float64); ok {
				p.Queue = int(q)
			}
			stn := stations[rid]
			if stn == nil {
				stn = &struct {
					RoomID   string    `json:"room_id"`
					RoomName string    `json:"room_name"`
					Backlog  int       `json:"backlog"`
					Printers []printer `json:"printers"`
				}{RoomID: rid, RoomName: roomNames[rid]}
				if stn.RoomName == "" {
					stn.RoomName = "未分配机房"
				}
				stations[rid] = stn
				order = append(order, rid)
			}
			stn.Printers = append(stn.Printers, p)
		}
		dr.Close()
	}
	for _, j := range jobs {
		if j["status"] == "QUEUED" {
			if stn := stations[j["room_id"].(string)]; stn != nil {
				stn.Backlog++
			}
		}
	}
	stList := []any{}
	for _, k := range order {
		stList = append(stList, stations[k])
	}
	respondJSON(w, http.StatusOK, map[string]any{"jobs": jobs, "stations": stList, "config": cfg})
}

func (s *Server) handleReprintCode(w http.ResponseWriter, r *http.Request) {
	cid, id := r.PathValue("cid"), r.PathValue("id")
	var st, rid string
	if s.Store.DB.QueryRow(`SELECT status, room_id FROM print_jobs WHERE id = ? AND contest_id = ?`, id, cid).Scan(&st, &rid) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "打印任务不存在"})
		return
	}
	if subj := s.resolveRequestSubject(r); rid != "" && (subj == nil || !subj.AllowsRoom(rid)) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的打印管理权限"})
		return
	}
	if st == "REJECTED" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "已取消的任务不能重打"})
		return
	}
	res, err := s.LogiSvc.ReprintCodeJob(id)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.auditFromReq(r, cid, "重打代码", "print", id, "", "low")
	respondJSON(w, http.StatusOK, res)
}

func (s *Server) handleCancelCodePrint(w http.ResponseWriter, r *http.Request) {
	cid, id := r.PathValue("cid"), r.PathValue("id")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	var st, rid string
	if s.Store.DB.QueryRow(`SELECT status, room_id FROM print_jobs WHERE id = ? AND contest_id = ?`, id, cid).Scan(&st, &rid) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "打印任务不存在"})
		return
	}
	if subj := s.resolveRequestSubject(r); rid != "" && (subj == nil || !subj.AllowsRoom(rid)) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的打印管理权限"})
		return
	}
	if st != "QUEUED" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "只有排队中的任务可以取消"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE print_jobs SET status = 'REJECTED' WHERE id = ? AND status = 'QUEUED'`, id)
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "print", Payload: map[string]any{"id": id, "status": "REJECTED"}})
	s.auditFromReq(r, cid, "取消代码打印", "print", id, strings.TrimSpace(req.Reason), "low")
	respondJSON(w, http.StatusOK, map[string]string{"status": "REJECTED"})
}

func (s *Server) handleSavePrintConfig(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var cfg printConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if cfg.MaxTeamPages < 1 || cfg.MaxTeamPages > 500 || cfg.MaxSinglePages < 1 || cfg.MaxSinglePages > 200 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "页数上限应为正整数（每队不超过 500 页，单次不超过 200 页）"})
		return
	}
	if cfg.MaxSinglePages > cfg.MaxTeamPages {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "单次页数上限不能大于每队页数上限"})
		return
	}
	if cfg.CooldownSec < 0 || cfg.CooldownSec > 3600 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "提交间隔应在 0–3600 秒"})
		return
	}
	b, _ := json.Marshal(cfg)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET print_config = ?, code_print_max_pages = ?, code_print_cooldown_sec = ? WHERE id = ?`, string(b), cfg.MaxTeamPages, cfg.CooldownSec, cid)
	s.auditFromReq(r, cid, "修改打印规则", "contest", cid, string(b), "low")
	respondJSON(w, http.StatusOK, cfg)
}
