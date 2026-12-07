package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 设备管理页（原型 console-devices.html）：带机房/队伍/网络策略生效状态的设备看板、设备详情、清单导出。

type deviceRow struct {
	ClientID      string          `json:"client_id"`
	ClientType    string          `json:"client_type"`
	Name          string          `json:"name"`
	IPAddr        string          `json:"ip_addr"`
	RoomID        string          `json:"room_id"`
	RoomName      string          `json:"room_name"`
	SeatID        string          `json:"seat_id"`
	SeatCode      string          `json:"seat_code"`
	TeamID        string          `json:"team_id"`
	TeamName      string          `json:"team_name"`
	OrgName       string          `json:"org_name"`
	Version       string          `json:"version"`
	Outdated      bool            `json:"outdated"`
	Online        bool            `json:"online"`
	PolicyState   string          `json:"policy_state"` // applied | stale | off | unknown | na
	GuardBackend  string          `json:"guard_backend"`
	PolicyVersion int             `json:"policy_version"`
	ExpectedPol   int             `json:"expected_policy_version"`
	BlockedCount  int             `json:"blocked_count"`
	Telemetry     json.RawMessage `json:"telemetry"`
	LastSeenAt    string          `json:"last_seen_at"`
}

// compareVersion 返回 a 与 b 的大小关系（按数字段比较，"2.10.0" > "2.9.1"）。
func compareVersion(a, b string) int {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func (s *Server) queryDevices(r *http.Request, cid string) ([]deviceRow, map[string]string) {
	subj := s.resolveRequestSubject(r)
	live := map[string]bool{}
	for _, c := range s.CtrlHub.OnlineSnapshot() {
		live[c.ClientID] = true
	}
	rows, err := s.Store.DB.Query(`
		SELECT d.client_id, d.client_type, d.name, d.ip_addr, d.room_id, COALESCE(rm.name, d.room_id), d.seat_id,
		       COALESCE(st.seat_code,''), COALESCE(t.id,''), COALESCE(t.name,''), COALESCE(o.name, t.department_name, ''),
		       d.version, d.status, COALESCE(d.telemetry_json,'{}'), d.last_seen_at
		FROM devices d
		LEFT JOIN seats st ON st.id = d.seat_id
		LEFT JOIN rooms rm ON rm.id = d.room_id
		LEFT JOIN seat_assignments sa ON sa.seat_id = d.seat_id AND sa.contest_id = ?
		LEFT JOIN teams t ON t.id = sa.team_id AND t.contest_id = sa.contest_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE d.contest_id = ? OR d.contest_id = ''
		ORDER BY d.client_type, d.room_id, st.seat_code, d.client_id
	`, cid, cid)
	out := []deviceRow{}
	if err != nil {
		return out, map[string]string{}
	}
	defer rows.Close()
	now := s.NTP.Now()
	for rows.Next() {
		var d deviceRow
		var status, tele string
		if rows.Scan(&d.ClientID, &d.ClientType, &d.Name, &d.IPAddr, &d.RoomID, &d.RoomName, &d.SeatID, &d.SeatCode,
			&d.TeamID, &d.TeamName, &d.OrgName, &d.Version, &status, &tele, &d.LastSeenAt) != nil {
			continue
		}
		if subj != nil && d.RoomID != "" && !subj.AllowsRoom(d.RoomID) {
			continue
		}
		d.Online = status == "online"
		if d.Online && d.LastSeenAt != "" {
			if ls, e := time.Parse(time.RFC3339, d.LastSeenAt); e == nil && now.Sub(ls) > 65*time.Second {
				d.Online = live[d.ClientID]
			}
		}
		if !json.Valid([]byte(tele)) {
			tele = "{}"
		}
		d.Telemetry = json.RawMessage(tele)
		out = append(out, d)
	}

	// 最新版本：同类设备中最高的版本号
	latest := map[string]string{}
	for _, d := range out {
		if d.Version != "" && compareVersion(d.Version, latest[d.ClientType]) > 0 {
			latest[d.ClientType] = d.Version
		}
	}
	// 网络策略：考试机上报的 network_policy_version 与当前机房生效版本比较
	polCache := map[string]struct {
		ver  int
		mode string
	}{}
	for i := range out {
		d := &out[i]
		d.Outdated = d.Version != "" && compareVersion(d.Version, latest[d.ClientType]) < 0
		if d.ClientType != "exam" {
			d.PolicyState = "na"
			continue
		}
		cached, ok := polCache[d.RoomID]
		if !ok {
			np := s.Proctor.GetNetworkPolicy(cid, d.RoomID)
			cached = struct {
				ver  int
				mode string
			}{ver: np.PolicyVersion, mode: np.EnforceMode}
			polCache[d.RoomID] = cached
		}
		exp := cached.ver
		d.ExpectedPol = exp
		var t struct {
			Enforced *bool  `json:"firewall_enforced"`
			Backend  string `json:"firewall_backend"`
			Stage    string `json:"stage"`
			Learning bool   `json:"self_learning_active"`
			Ver      int    `json:"network_policy_version"`
			Blocked  int    `json:"network_blocked_count"`
		}
		_ = json.Unmarshal(d.Telemetry, &t)
		d.PolicyVersion, d.BlockedCount, d.GuardBackend = t.Ver, t.Blocked, t.Backend
		relaxed := cached.mode != "MANDATORY" || t.Learning || t.Stage == "FREE_MODE" || t.Stage == "SEAT_REGISTRATION" || t.Stage == "ENDED_LOCKED"
		switch {
		case !d.Online || t.Enforced == nil:
			d.PolicyState = "unknown"
		case !*t.Enforced && !relaxed:
			d.PolicyState = "off"
		case t.Ver < exp && (!relaxed || t.Ver > 0):
			d.PolicyState = "stale"
		default:
			d.PolicyState = "applied"
		}
	}
	return out, latest
}

// handleDeviceBoard GET /contests/{cid}/devices/board
func (s *Server) handleDeviceBoard(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	list, latest := s.queryDevices(r, cid)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"devices":        list,
		"latest_version": latest,
		"policy_version": s.Proctor.GetNetworkPolicy(cid, "").PolicyVersion,
		"server_time":    s.NTP.Now().Format(time.RFC3339),
	})
}

// handleDeviceDetail GET /contests/{cid}/devices/{id} —— 设备详情 + 最近指令。
func (s *Server) handleDeviceDetail(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	id := r.PathValue("id")
	list, latest := s.queryDevices(r, cid)
	var dev *deviceRow
	for i := range list {
		if list[i].ClientID == id {
			dev = &list[i]
			break
		}
	}
	if dev == nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "设备不存在或不在你的管辖机房"})
		return
	}
	type cmd struct {
		CommandID string `json:"command_id"`
		Action    string `json:"action"`
		Payload   string `json:"payload"`
		IssuedBy  string `json:"issued_by"`
		Status    string `json:"status"`
		Message   string `json:"message"`
		CreatedAt string `json:"created_at"`
		UpdatedAt string `json:"updated_at"`
	}
	cmds := []cmd{}
	rows, err := s.Store.DB.Query(`
		SELECT rc.id, rc.action, rc.payload_json, rc.issued_by, cr.status, cr.message, rc.created_at, cr.updated_at
		FROM command_receipts cr JOIN remote_commands rc ON rc.id = cr.command_id
		WHERE cr.client_id = ? ORDER BY rc.created_at DESC LIMIT 10
	`, id)
	if err == nil {
		for rows.Next() {
			var c cmd
			if rows.Scan(&c.CommandID, &c.Action, &c.Payload, &c.IssuedBy, &c.Status, &c.Message, &c.CreatedAt, &c.UpdatedAt) == nil {
				cmds = append(cmds, c)
			}
		}
		rows.Close()
	}
	var checkin string
	if dev.TeamID != "" {
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(checkin_stage,'') FROM teams WHERE id = ? AND contest_id = ?`, dev.TeamID, cid).Scan(&checkin)
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"device":          dev,
		"latest_version":  latest[dev.ClientType],
		"recent_commands": cmds,
		"checkin_stage":   checkin,
	})
}

// handleExportDevicesCSV GET /contests/{cid}/devices.csv?ids=a,b —— 导出设备清单（可只导出所选）。
func (s *Server) handleExportDevicesCSV(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	list, _ := s.queryDevices(r, cid)
	want := map[string]bool{}
	for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	typeCN := map[string]string{"exam": "考试机", "balloon_printer": "气球打印站", "code_printer": "代码打印站", "screen": "赛场大屏", "command": "指挥屏", "presentation": "演示端", "rider": "移动终端"}
	polCN := map[string]string{"applied": "已生效", "stale": "版本落后", "off": "未生效", "unknown": "未知", "na": "不适用"}
	esc := func(v string) string {
		if strings.ContainsAny(v, ",\"\n") {
			return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
		}
		return v
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].RoomName+list[i].SeatCode < list[j].RoomName+list[j].SeatCode })
	var b strings.Builder
	b.WriteString(string(rune(0xFEFF)))
	b.WriteString("设备标识,类型,机房,机位,队伍,学校,IP 地址,版本,在线,网络策略,最后心跳\n")
	for _, d := range list {
		if len(want) > 0 && !want[d.ClientID] {
			continue
		}
		online := "离线"
		if d.Online {
			online = "在线"
		}
		tn := typeCN[d.ClientType]
		if tn == "" {
			tn = d.ClientType
		}
		fields := []string{d.ClientID, tn, d.RoomName, d.SeatCode, d.TeamName, d.OrgName, d.IPAddr, d.Version, online, polCN[d.PolicyState], d.LastSeenAt}
		for i, f := range fields {
			fields[i] = esc(f)
		}
		b.WriteString(strings.Join(fields, ",") + "\n")
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="devices-%s.csv"`, cid))
	_, _ = w.Write([]byte(b.String()))
}
