package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/domain/proctor"
)

// 网络策略方案：把一套“执行方式 + 网站 / 路径 / 内网地址白名单”存成有名字的方案（如“热身赛”“正式比赛”“全部放行”），
// 之后可一键切换到全部机房或指定机房。切换 = 保存为该范围的网络策略（版本号 +1、记录版本历史）并立即推送到考试机。

type networkPreset struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	EnforceMode    string   `json:"enforce_mode"`
	AllowedDomains []string `json:"allowed_domains"`
	AllowedURLs    []string `json:"allowed_urls"`
	AllowedCIDRs   []string `json:"allowed_cidrs"`
	UpdatedBy      string   `json:"updated_by"`
	UpdatedAt      string   `json:"updated_at"`
}

func (s *Server) loadNetworkPreset(cid, pid string) (*networkPreset, bool) {
	var p networkPreset
	var dom, urls, cidrs string
	err := s.Store.DB.QueryRow(`SELECT id, name, enforce_mode, allowed_domains, allowed_urls, allowed_cidrs, updated_by, updated_at
		FROM network_policy_presets WHERE id = ? AND contest_id = ?`, pid, cid).
		Scan(&p.ID, &p.Name, &p.EnforceMode, &dom, &urls, &cidrs, &p.UpdatedBy, &p.UpdatedAt)
	if err != nil {
		return nil, false
	}
	_ = json.Unmarshal([]byte(dom), &p.AllowedDomains)
	_ = json.Unmarshal([]byte(urls), &p.AllowedURLs)
	_ = json.Unmarshal([]byte(cidrs), &p.AllowedCIDRs)
	return &p, true
}

// GET /contests/{cid}/network-policy/presets
func (s *Server) handleListNetworkPresets(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := s.Store.DB.Query(`SELECT id FROM network_policy_presets WHERE contest_id = ? ORDER BY updated_at DESC, id ASC`, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取策略方案失败"})
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	out := []networkPreset{}
	for _, id := range ids {
		if p, ok := s.loadNetworkPreset(cid, id); ok {
			out = append(out, *p)
		}
	}
	respondJSON(w, http.StatusOK, out)
}

// POST /contests/{cid}/network-policy/presets（新建）、PUT .../presets/{pid}（修改）
func (s *Server) handleSaveNetworkPreset(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req networkPreset
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 30 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写方案名称（不超过 30 字）"})
		return
	}
	mode := strings.ToUpper(strings.TrimSpace(req.EnforceMode))
	if mode == "" {
		mode = "MANDATORY"
	}
	if _, ok := enforceModeCN[mode]; !ok {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "执行方式只能是严格白名单、仅记录或不限制"})
		return
	}
	pid := strings.TrimSpace(r.PathValue("pid"))
	if pid != "" {
		if _, ok := s.loadNetworkPreset(cid, pid); !ok {
			respondJSON(w, http.StatusNotFound, map[string]string{"error": "策略方案不存在"})
			return
		}
	}
	var dup string
	_ = s.Store.DB.QueryRow(`SELECT id FROM network_policy_presets WHERE contest_id = ? AND name = ? AND id <> ?`, cid, name, pid).Scan(&dup)
	if dup != "" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "已有同名方案，请换一个名称"})
		return
	}
	clean := func(in []string) string {
		out := []string{}
		seen := map[string]bool{}
		for _, v := range in {
			v = strings.TrimSpace(v)
			if v != "" && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	now := time.Now().Format(time.RFC3339)
	actor := s.actorName(r)
	if pid == "" {
		pid = cds.UniqID("npp")
		_, err := s.Store.DB.Exec(`INSERT INTO network_policy_presets (id, contest_id, name, enforce_mode, allowed_domains, allowed_urls, allowed_cidrs, updated_by, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, pid, cid, name, mode, clean(req.AllowedDomains), clean(req.AllowedURLs), clean(req.AllowedCIDRs), actor, now)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存策略方案失败"})
			return
		}
	} else {
		_, err := s.Store.DB.Exec(`UPDATE network_policy_presets SET name=?, enforce_mode=?, allowed_domains=?, allowed_urls=?, allowed_cidrs=?, updated_by=?, updated_at=?
			WHERE id = ? AND contest_id = ?`, name, mode, clean(req.AllowedDomains), clean(req.AllowedURLs), clean(req.AllowedCIDRs), actor, now, pid, cid)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存策略方案失败"})
			return
		}
	}
	s.auditFromReq(r, cid, "保存网络策略方案", "policy_preset", pid, name, "low")
	p, _ := s.loadNetworkPreset(cid, pid)
	respondJSON(w, http.StatusOK, p)
}

// DELETE /contests/{cid}/network-policy/presets/{pid}
func (s *Server) handleDeleteNetworkPreset(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	p, ok := s.loadNetworkPreset(cid, r.PathValue("pid"))
	if !ok {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "策略方案不存在"})
		return
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM network_policy_presets WHERE id = ? AND contest_id = ?`, p.ID, cid)
	s.auditFromReq(r, cid, "删除网络策略方案", "policy_preset", p.ID, p.Name, "low")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// POST /contests/{cid}/network-policy/presets/{pid}/apply  {room_ids: []}（空 = 全部机房）
func (s *Server) handleApplyNetworkPreset(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	p, ok := s.loadNetworkPreset(cid, r.PathValue("pid"))
	if !ok {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "策略方案不存在"})
		return
	}
	var req struct {
		RoomIDs []string `json:"room_ids"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	rooms := []string{}
	seen := map[string]bool{}
	for _, rid := range req.RoomIDs {
		rid = strings.TrimSpace(rid)
		if rid != "" && !seen[rid] {
			seen[rid] = true
			rooms = append(rooms, rid)
		}
	}
	if len(rooms) == 0 {
		rooms = []string{""} // 全部机房
	}
	type result struct {
		RoomID    string `json:"room_id"`
		Version   int    `json:"version"`
		Delivered int    `json:"delivered_devices"`
	}
	results := []result{}
	total := 0
	for _, rid := range rooms {
		saved, delivered, err := s.Proctor.SaveAndBroadcastNetworkPolicy(cid, rid, proctor.NetworkPolicy{
			ContestID: cid, RoomID: rid, EnforceMode: p.EnforceMode,
			AllowedDomains: p.AllowedDomains, AllowedURLs: p.AllowedURLs, AllowedCIDRs: p.AllowedCIDRs,
		}, s.actorName(r))
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		summary := fmt.Sprintf("切换为方案“%s”（%s）", p.Name, enforceModeCN[saved.EnforceMode])
		s.recordPolicyHistory(r, cid, rid, "network", saved.PolicyVersion, summary, saved)
		scope := "全部机房"
		if rid != "" {
			scope = rid
		}
		s.auditFromReq(r, cid, "切换网络策略方案", "policy", policyProfileID(cid, rid), fmt.Sprintf("%s → %s（v%d）", scope, p.Name, saved.PolicyVersion), "medium")
		results = append(results, result{RoomID: rid, Version: saved.PolicyVersion, Delivered: delivered})
		total += delivered
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"preset": p, "results": results, "delivered_devices": total})
}
