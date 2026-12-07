package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"

	"xcpc-hub/server/internal/control"
)

// 就绪清单的两项运行检测（17 号验收报告建议）：
//   - 考试机录屏正常：全部在线考试机的录屏进程在运行，且 60 秒内产生过本地分片（由考试端心跳上报 telemetry.video）。
//   - 指令通道正常：对全部在线考试机下发一次无害的“刷新配置”，回执 100% 为“已执行”。

// videoHealth 是考试端心跳中 telemetry.video 的内容（见 clients/exam-client hls_recorder.healthStats）。
type videoHealth struct {
	Recording         bool   `json:"recording"`
	LastSegmentAgeSec *int   `json:"last_segment_age_sec"`
	CacheSec          int    `json:"cache_sec"`
	PushKbps          int    `json:"push_kbps"`
	Pushing           bool   `json:"pushing"`
	Error             string `json:"error"`
}

// parseVideoHealth 从设备遥测中取出录屏健康度；旧版本客户端没有该字段时返回 nil。
func parseVideoHealth(telemetry json.RawMessage) *videoHealth {
	if len(telemetry) == 0 {
		return nil
	}
	var t struct {
		Video *videoHealth `json:"video"`
	}
	if json.Unmarshal(telemetry, &t) != nil {
		return nil
	}
	return t.Video
}

// healthy 录屏进程在运行且最近 60 秒内有分片。
func (v *videoHealth) healthy() bool {
	return v != nil && v.Recording && v.LastSegmentAgeSec != nil && *v.LastSegmentAgeSec <= 60
}

// problem 用于界面提示的中文原因。
func (v *videoHealth) problem() string {
	switch {
	case v == nil:
		return "客户端版本过旧，未上报录屏状态"
	case !v.Recording:
		if v.Error != "" {
			return v.Error
		}
		return "录屏进程未运行"
	case v.LastSegmentAgeSec == nil:
		return "尚未产生录像分片"
	case *v.LastSegmentAgeSec > 60:
		return fmt.Sprintf("已 %d 秒没有新的录像分片", *v.LastSegmentAgeSec)
	}
	return ""
}

func (s *Server) onlineExamClients(cid string) []control.HelloPayload {
	var out []control.HelloPayload
	if s.CtrlHub == nil {
		return out
	}
	for _, c := range s.CtrlHub.OnlineSnapshot() {
		if c.ClientType == "exam" && c.ContestID == cid {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClientID < out[j].ClientID })
	return out
}

func (s *Server) readinessVideoItem(cid string) (status, summary string) {
	clients := s.onlineExamClients(cid)
	if len(clients) == 0 {
		return "todo", "暂无在线考试机，考试机上线后自动检测"
	}
	var bad []string
	for _, c := range clients {
		if v := parseVideoHealth(c.Telemetry); !v.healthy() {
			name := c.Name
			if name == "" {
				name = c.ClientID
			}
			bad = append(bad, fmt.Sprintf("%s（%s）", name, v.problem()))
		}
	}
	if len(bad) == 0 {
		return "done", fmt.Sprintf("%d 台在线考试机录屏正常", len(clients))
	}
	shown := bad
	if len(shown) > 3 {
		shown = shown[:3]
	}
	more := ""
	if len(bad) > 3 {
		more = fmt.Sprintf(" 等 %d 台", len(bad))
	}
	return "warn", fmt.Sprintf("%d / %d 台录屏异常：%s%s", len(bad), len(clients), joinCN(shown), more)
}

func joinCN(items []string) string {
	out := ""
	for i, s := range items {
		if i > 0 {
			out += "、"
		}
		out += s
	}
	return out
}

const readinessCheckMarker = "readiness_check"

func (s *Server) readinessCommandItem(cid string) (status, summary string) {
	var cmdID, createdAt string
	err := s.Store.DB.QueryRow(`SELECT id, created_at FROM remote_commands
		WHERE contest_id = ? AND action = 'REFRESH_CONFIG' AND payload_json LIKE ?
		ORDER BY created_at DESC LIMIT 1`, cid, "%"+readinessCheckMarker+"%").Scan(&cmdID, &createdAt)
	if err != nil || cmdID == "" {
		return "todo", "尚未检测：将向全部在线考试机下发一次“刷新配置”并核对回执"
	}
	var total, executed, failed, pending int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN status='EXECUTED' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='FAILED' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status IN ('PENDING','SENT','DELIVERED') THEN 1 ELSE 0 END),0)
		FROM command_receipts WHERE command_id = ?`, cmdID).Scan(&total, &executed, &failed, &pending)
	at := createdAt
	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		at = t.Local().Format("15:04")
		if pending > 0 && time.Since(t) < 30*time.Second {
			return "todo", fmt.Sprintf("检测中：%d / %d 台已执行", executed, total)
		}
	}
	if total > 0 && executed == total {
		return "done", fmt.Sprintf("%s 检测：%d 台考试机回执全部为“已执行”", at, total)
	}
	return "warn", fmt.Sprintf("%s 检测：%d / %d 台已执行，%d 台失败，%d 台未确认", at, executed, total, failed, pending)
}

// handleReadinessCommandCheck POST /contests/{cid}/readiness/command-check：
// 对全部在线考试机下发一次“刷新配置”，用回执检验指令通道。
func (s *Server) handleReadinessCommandCheck(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	clients := s.onlineExamClients(cid)
	if len(clients) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "暂无在线考试机，无法检测指令通道"})
		return
	}
	targets := make([]control.CommandTarget, 0, len(clients))
	for _, c := range clients {
		targets = append(targets, control.CommandTarget{
			ClientID: c.ClientID, ClientType: c.ClientType, ContestID: c.ContestID, RoomID: c.RoomID, SeatID: c.SeatID,
		})
	}
	by := "就绪检测"
	if subj := s.resolveRequestSubject(r); subj != nil {
		by = subj.DisplayName
	}
	cmdID, online, _, err := s.CtrlHub.DispatchBatchCommand(cid, targets, "REFRESH_CONFIG", map[string]bool{readinessCheckMarker: true}, false, by)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "下发检测指令失败"})
		return
	}
	s.auditFromReq(r, cid, "就绪检测：指令通道", "command", cmdID, fmt.Sprintf("%d 台考试机", len(targets)), "low")
	respondJSON(w, http.StatusOK, map[string]interface{}{"command_id": cmdID, "targets": len(targets), "online": online})
}

// liveVideoProblem 某台在线考试机上报的录屏问题（实时调阅窗口用来说明为什么看不到画面）；没有问题或未上报时返回空串。
func (s *Server) liveVideoProblem(clientID string) string {
	if s.CtrlHub == nil || clientID == "" {
		return ""
	}
	for _, c := range s.CtrlHub.OnlineSnapshot() {
		if c.ClientID != clientID {
			continue
		}
		v := parseVideoHealth(c.Telemetry)
		if v == nil || v.Recording {
			return ""
		}
		return "考试机录屏未运行：" + v.problem()
	}
	return ""
}
