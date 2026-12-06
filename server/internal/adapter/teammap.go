package adapter

import (
	"encoding/json"
	"sync"
	"time"
)

// 队伍映射：评测系统里的队伍编号 → 本系统队伍编号（控制台“评测系统对接 → 队伍映射”）。
// 已映射的上游队伍事件不再覆盖本地队伍资料；提交、澄清里的队伍编号改写为本地编号。

type teamMapCache struct {
	at time.Time
	m  map[string]string
}

var (
	tmMu    sync.Mutex
	tmCache = map[string]teamMapCache{}
)

// TeamMapLoader 由 API 层注入，返回某场比赛的映射。
type TeamMapLoader func(contestID string) map[string]string

func (r *Runner) SetTeamMapLoader(f TeamMapLoader) {
	r.mu.Lock()
	r.teamMap = f
	r.mu.Unlock()
}

// InvalidateTeamMap 在映射修改后调用。
func InvalidateTeamMap(contestID string) {
	tmMu.Lock()
	delete(tmCache, contestID)
	tmMu.Unlock()
}

func (r *Runner) mapFor(contestID string) map[string]string {
	r.mu.RLock()
	f := r.teamMap
	r.mu.RUnlock()
	if f == nil {
		return nil
	}
	tmMu.Lock()
	c, ok := tmCache[contestID]
	tmMu.Unlock()
	if ok && time.Since(c.at) < 5*time.Second {
		return c.m
	}
	m := f(contestID)
	tmMu.Lock()
	tmCache[contestID] = teamMapCache{at: time.Now(), m: m}
	tmMu.Unlock()
	return m
}

// rewriteTeams 返回改写后的数据；skip=true 表示该事件不需要导入（已映射到本地队伍的上游队伍资料）。
func (r *Runner) rewriteTeams(contestID, evType string, data json.RawMessage) (json.RawMessage, bool) {
	m := r.mapFor(contestID)
	if len(m) == 0 {
		return data, false
	}
	var obj map[string]any
	if json.Unmarshal(data, &obj) != nil {
		return data, false
	}
	switch evType {
	case "teams":
		if id, _ := obj["id"].(string); id != "" {
			if local, ok := m[id]; ok && local != "" {
				return data, true
			}
		}
		return data, false
	case "submissions":
		if !swapField(obj, "team_id", m) {
			return data, false
		}
	case "clarifications":
		a := swapField(obj, "from_team_id", m)
		b := swapField(obj, "to_team_id", m)
		if !a && !b {
			return data, false
		}
	default:
		return data, false
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return data, false
	}
	return out, false
}

func swapField(obj map[string]any, key string, m map[string]string) bool {
	v, _ := obj[key].(string)
	if v == "" {
		return false
	}
	if local, ok := m[v]; ok && local != "" && local != v {
		obj[key] = local
		return true
	}
	return false
}
