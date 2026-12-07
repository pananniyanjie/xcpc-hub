package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

// handleExamDeviceStatus GET /api/v1/contests/{cid}/device-status?client_id=
// 考试端“代码打印 / 求助”页的服务器状态：打印配额、已用页数、最近的打印任务、本机未结束的求助。
// 此前考试端只在本地累加已用页数（重启即清零、与服务器配额不一致），求助状态也只存在本地。
func (s *Server) handleExamDeviceStatus(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	if clientID == "" || !s.deviceInContest(r, clientID, cid) {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "设备凭据无效，请重启考试端"})
		return
	}
	team, _, _ := s.deviceSeatTeam(cid, clientID)

	// 配额：与提交打印时的校验（logistics.SubmitCodePrint）同一来源
	var maxPages, cooldownSec int
	var cfgRaw string
	_ = s.Store.DB.QueryRow(`SELECT code_print_max_pages, code_print_cooldown_sec, COALESCE(print_config,'') FROM contests WHERE id = ?`, cid).Scan(&maxPages, &cooldownSec, &cfgRaw)
	cfg := struct {
		MaxTeamPages   int `json:"max_team_pages"`
		MaxSinglePages int `json:"max_single_pages"`
		CooldownSec    int `json:"cooldown_sec"`
	}{}
	_ = json.Unmarshal([]byte(cfgRaw), &cfg)
	if cfg.MaxTeamPages > 0 {
		maxPages = cfg.MaxTeamPages
	}
	if cfg.CooldownSec > 0 {
		cooldownSec = cfg.CooldownSec
	}
	if maxPages <= 0 {
		maxPages = 50
	}

	used := 0
	jobs := []map[string]interface{}{}
	if team != "" {
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(SUM(page_count), 0) FROM print_jobs WHERE contest_id = ? AND team_id = ? AND status != 'REJECTED'`, cid, team).Scan(&used)
		if rows, err := s.Store.DB.Query(`SELECT id, filename, page_count, status, created_at FROM print_jobs
			WHERE contest_id = ? AND team_id = ? ORDER BY created_at DESC LIMIT 10`, cid, team); err == nil {
			for rows.Next() {
				var id, fn, st, cat string
				var pages int
				if rows.Scan(&id, &fn, &pages, &st, &cat) == nil {
					jobs = append(jobs, map[string]interface{}{"id": id, "filename": fn, "pages": pages, "status": st, "created_at": cat})
				}
			}
			rows.Close()
		}
	}

	var ticket map[string]interface{}
	var tid, cat, st, asg, created string
	if err := s.Store.DB.QueryRow(`SELECT id, category, status, COALESCE(assignee,''), created_at FROM floor_tickets
		WHERE contest_id = ? AND device_id = ? AND status != 'RESOLVED' ORDER BY created_at DESC LIMIT 1`, cid, clientID).Scan(&tid, &cat, &st, &asg, &created); err == nil {
		ticket = map[string]interface{}{"id": tid, "category": cat, "status": st, "assignee": asg, "created_at": created}
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"print": map[string]interface{}{
			"max_team_pages":   maxPages,
			"max_single_pages": cfg.MaxSinglePages,
			"cooldown_sec":     cooldownSec,
			"used_pages":       used,
			"jobs":             jobs,
			"bound":            team != "",
		},
		"active_ticket": ticket,
	})
}
