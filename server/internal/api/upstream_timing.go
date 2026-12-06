package api

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// 从评测系统读取赛事时间（开始时间、时长、封榜时长、罚时），供“赛事设置”一键填入。
// 来源：已连接的评测系统（CLICS /contests/{id} 与 /state），或上传的 event-feed.ndjson（读取 contest / state 记录）。
// 只返回预览，不直接写库；前端确认后走 PATCH /contests/{cid} 保存。

type upstreamTiming struct {
	Source         string `json:"source"`
	Name           string `json:"name"`
	StartTime      string `json:"start_time"`
	DurationSec    int    `json:"duration_sec"`
	FreezeSec      int    `json:"freeze_duration_sec"`
	PenaltyMinutes int    `json:"penalty_minutes"`
	// 实际状态（如有）：用于核对
	Started string `json:"started,omitempty"`
	Frozen  string `json:"frozen,omitempty"`
	Ended   string `json:"ended,omitempty"`
}

// relSec 解析 CLICS 相对时间 “h:mm:ss(.sss)” 或秒数。
func relSec(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		x = strings.TrimSpace(x)
		neg := strings.HasPrefix(x, "-")
		x = strings.TrimPrefix(x, "-")
		parts := strings.Split(x, ":")
		if len(parts) != 3 {
			f, _ := strconv.ParseFloat(x, 64)
			return int(f)
		}
		h, _ := strconv.ParseFloat(parts[0], 64)
		m, _ := strconv.ParseFloat(parts[1], 64)
		s, _ := strconv.ParseFloat(parts[2], 64)
		t := int(h*3600 + m*60 + s)
		if neg {
			t = -t
		}
		return t
	}
	return 0
}

func (t *upstreamTiming) applyContest(m map[string]any) {
	if n, _ := m["formal_name"].(string); n != "" {
		t.Name = n
	} else if n, _ := m["name"].(string); n != "" {
		t.Name = n
	}
	if st, _ := m["start_time"].(string); st != "" {
		t.StartTime = normalizeTime(st)
	}
	if d := relSec(m["duration"]); d > 0 {
		t.DurationSec = d
	}
	if f := relSec(m["scoreboard_freeze_duration"]); f >= 0 {
		t.FreezeSec = f
	}
	if p, ok := m["penalty_time"].(float64); ok {
		t.PenaltyMinutes = int(p)
	} else if p, ok := m["penalty_time"].(string); ok {
		t.PenaltyMinutes = relSec(p) / 60
	}
}

func (t *upstreamTiming) applyState(m map[string]any) {
	str := func(k string) string { v, _ := m[k].(string); return normalizeTime(v) }
	t.Started, t.Frozen, t.Ended = str("started"), str("frozen"), str("ended")
	// 没有计划开始时间时，用实际开始 / 结束推算
	if t.StartTime == "" && t.Started != "" {
		t.StartTime = t.Started
	}
	if t.DurationSec == 0 && t.Started != "" && t.Ended != "" {
		if a, err1 := time.Parse(time.RFC3339, t.Started); err1 == nil {
			if b, err2 := time.Parse(time.RFC3339, t.Ended); err2 == nil && b.After(a) {
				t.DurationSec = int(b.Sub(a).Seconds())
			}
		}
	}
	if t.FreezeSec == 0 && t.Frozen != "" && t.Ended != "" {
		if a, err1 := time.Parse(time.RFC3339, t.Frozen); err1 == nil {
			if b, err2 := time.Parse(time.RFC3339, t.Ended); err2 == nil && b.After(a) {
				t.FreezeSec = int(b.Sub(a).Seconds())
			}
		}
	}
}

// normalizeTime 把 “2025-11-21T12:30:00.000+08:00” 这类时间统一为 RFC3339。
func normalizeTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z0700", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format(time.RFC3339)
		}
	}
	return s
}

// timingFromNDJSON 扫描事件流中的 contest / state 记录（兼容数组打包的离线格式）。
func timingFromNDJSON(r io.Reader) upstreamTiming {
	t := upstreamTiming{Source: "file", PenaltyMinutes: 20}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 256*1024), 16*1024*1024)
	var state map[string]any
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.Contains(line, `"contest"`) && !strings.Contains(line, `"contests"`) && !strings.Contains(line, `"state"`) {
			continue
		}
		var env struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal([]byte(line), &env) != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(env.Data, &m) != nil {
			var arr []map[string]any
			if json.Unmarshal(env.Data, &arr) != nil || len(arr) == 0 {
				continue
			}
			m = arr[0]
		}
		switch env.Type {
		case "contest", "contests":
			t.applyContest(m)
		case "state":
			state = m // 以最后一条为准
		}
	}
	if state != nil {
		t.applyState(state)
	}
	return t
}

// handleUpstreamTiming POST /api/v1/contests/{cid}/upstream/timing
//   - multipart file=event-feed.ndjson：从文件读取；
//   - 否则从已保存（或请求体中给出）的评测系统连接读取。
func (s *Server) handleUpstreamTiming(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "文件格式错误"})
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择事件文件"})
			return
		}
		defer f.Close()
		t := timingFromNDJSON(f)
		if t.StartTime == "" && t.DurationSec == 0 {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "文件中没有赛事时间信息（缺少 contest / state 记录）"})
			return
		}
		respondJSON(w, http.StatusOK, t)
		return
	}
	_, cfg := s.loadUpstreamCfg(cid)
	var req struct {
		BaseURL    string  `json:"base_url"`
		ExtContest string  `json:"ext_contest_id"`
		Username   string  `json:"username"`
		Password   *string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.BaseURL != "" {
		cfg.BaseURL, cfg.ExtContest, cfg.Username = strings.TrimSpace(req.BaseURL), strings.TrimSpace(req.ExtContest), strings.TrimSpace(req.Username)
	}
	if req.Password != nil {
		cfg.Password = *req.Password
	}
	if cfg.BaseURL == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请先填写评测系统地址，或上传事件文件"})
		return
	}
	t := upstreamTiming{Source: "upstream", PenaltyMinutes: 20}
	get := func(url string) (map[string]any, error) {
		resp, _, err := s.upstreamGet(cfg, url)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, &httpStatusErr{resp.StatusCode}
		}
		var m map[string]any
		err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m)
		return m, err
	}
	m, err := get(cfg.feedBase(cid))
	if err != nil {
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": "读取评测系统赛事信息失败：" + err.Error()})
		return
	}
	t.applyContest(m)
	if st, err := get(cfg.feedBase(cid) + "/state"); err == nil {
		t.applyState(st)
	}
	respondJSON(w, http.StatusOK, t)
}

type httpStatusErr struct{ code int }

func (e *httpStatusErr) Error() string { return "HTTP " + strconv.Itoa(e.code) }
