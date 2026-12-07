package api

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"xcpc-hub/server/internal/export"
)

// 05 §19 数据导出：每项可选 Excel / CSV 和机房范围；“完整赛事归档”打包全部表格与 CLICS 事件流（ZIP）。

type exportDef struct {
	Key, Title string
	RoomScoped bool
}

var exportDefs = []exportDef{
	{"teams", "队伍名单", false}, {"seats", "排座表", true}, {"checkin", "签到记录", true}, {"balloons", "气球派送记录", true},
	{"prints", "打印记录", true}, {"alerts", "告警与研判记录", true}, {"tickets", "工单记录", true}, {"awards", "获奖名单", false}, {"audit", "操作日志", false},
}

var (
	lblCheckin = map[string]string{"PRE_LOCKED": "未签到", "SEAT_REGISTRATION": "登记机位", "ARRIVAL_CHECKIN": "已到场", "NOTICE_READING": "阅读须知", "IDENTITY_VERIFY": "身份核验", "COUNTDOWN_LOCKED": "已就绪", "RUNNING": "比赛中", "ENDED_LOCKED": "已结束"}
	lblBalloon = map[string]string{"PENDING": "待打印", "PRINTED": "待派送", "DISPATCHED": "派送中", "DELIVERED": "已送达", "CANCELLED": "已取消"}
	lblPrint   = map[string]string{"QUEUED": "排队", "PRINTED": "已打印", "DELIVERED": "已送达", "REJECTED": "已取消", "FAILED": "失败"}
	lblAlert   = map[string]string{"OPEN": "待处理", "ACKNOWLEDGED": "处理中", "CONFIRMED_CHEAT": "确认违规", "DISMISSED": "已忽略"}
	lblSev     = map[string]string{"CRITICAL": "严重", "HIGH": "高", "MEDIUM": "中", "WATCH": "关注", "LOW": "低"}
	lblTicket  = map[string]string{"OPEN": "待接单", "CLAIMED": "处理中", "RESOLVED": "已解决"}
	lblRisk    = map[string]string{"high": "高危", "medium": "中", "low": "低"}
)

// exportQueryErr 记录最近一次查询错误（测试用于发现 SQL 与表结构不一致）。
var exportQueryErr error

func lbl(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return k
}

// buildExportRows 返回表头和数据；rooms 为空表示全部机房。
func (s *Server) buildExportRows(cid, key string, rooms []string, allowRoom func(string) bool) ([]string, [][]string) {
	roomOK := func(rid string) bool {
		if allowRoom != nil && rid != "" && !allowRoom(rid) {
			return false
		}
		if len(rooms) == 0 {
			return true
		}
		for _, r := range rooms {
			if r == rid {
				return true
			}
		}
		return false
	}
	q := func(sql string, n int, args ...any) [][]string {
		out := [][]string{}
		rows, err := s.Store.DB.Query(sql, args...)
		if err != nil {
			exportQueryErr = err
			return out
		}
		defer rows.Close()
		for rows.Next() {
			vals := make([]any, n)
			strs := make([]string, n)
			for i := range vals {
				vals[i] = new(any)
			}
			if rows.Scan(vals...) != nil {
				continue
			}
			for i, v := range vals {
				x := *(v.(*any))
				switch t := x.(type) {
				case nil:
					strs[i] = ""
				case []byte:
					strs[i] = string(t)
				default:
					strs[i] = fmt.Sprint(t)
				}
			}
			out = append(out, strs)
		}
		return out
	}
	// 每行第 0 列为 room_id（机房筛选用），输出前去掉
	filter := func(rs [][]string) [][]string {
		out := [][]string{}
		for _, r := range rs {
			if roomOK(r[0]) {
				out = append(out, r[1:])
			}
		}
		return out
	}
	switch key {
	case "teams":
		rs := q(`SELECT t.id, t.name, COALESCE(o.name,''), t.department_name, t.class_name, '', t.coach_name,
				CASE WHEN COALESCE(t.participation_way,'offline')='online' THEN '线上' ELSE '线下' END, CASE WHEN t.is_star=1 THEN '是' ELSE '' END,
				COALESCE(rm.name,''), COALESCE(st.seat_code,''), t.oj_username
				FROM teams t LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
				LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id LEFT JOIN seats st ON st.id=sa.seat_id LEFT JOIN rooms rm ON rm.id=st.room_id
				WHERE t.contest_id=? AND COALESCE(t.registration_status,'approved')='approved' ORDER BY st.seat_code, t.id`, 12, cid)
		members := map[string][]string{}
		for _, p := range q(`SELECT team_id, name FROM persons WHERE contest_id=? AND role='contestant' ORDER BY id`, 2, cid) {
			members[p[0]] = append(members[p[0]], p[1])
		}
		for _, r := range rs {
			r[5] = strings.Join(members[r[0]], "、")
		}
		return []string{"队伍编号", "队名", "学校", "学院", "班级", "成员", "教练", "参赛方式", "打星", "机房", "机位", "评测账号"}, rs
	case "seats":
		return []string{"机房", "机位", "机位状态", "队伍", "学校", "考试机", "考试机状态"},
			filter(q(`SELECT st.room_id, rm.name, st.seat_code, st.status, COALESCE(t.name,''), COALESCE(o.name,''), COALESCE(d.client_id,''), COALESCE(d.status,'')
				FROM seats st JOIN rooms rm ON rm.id=st.room_id
				LEFT JOIN seat_assignments sa ON sa.contest_id=? AND sa.seat_id=st.id LEFT JOIN teams t ON t.contest_id=sa.contest_id AND t.id=sa.team_id
				LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id LEFT JOIN devices d ON d.seat_id=st.id
				ORDER BY rm.name, st.seat_code`, 8, cid))
	case "checkin":
		rs := filter(q(`SELECT COALESCE(st.room_id,''), COALESCE(rm.name,''), COALESCE(st.seat_code,''), t.name, COALESCE(o.name,''), t.checkin_stage, COALESCE(t.checked_in_at,'')
			FROM teams t LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
			LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id LEFT JOIN seats st ON st.id=sa.seat_id LEFT JOIN rooms rm ON rm.id=st.room_id
			WHERE t.contest_id=? AND COALESCE(t.participation_way,'offline')='offline' ORDER BY rm.name, st.seat_code`, 7, cid))
		for _, r := range rs {
			r[4] = lbl(lblCheckin, r[4])
		}
		return []string{"机房", "机位", "队伍", "学校", "签到状态", "签到时间"}, rs
	case "balloons":
		rs := filter(q(`SELECT b.room_id, b.room_name, b.seat_code, COALESCE(t.name, b.team_id), b.problem_label, b.color_name, CASE WHEN b.is_first_blood=1 THEN '是' ELSE '' END,
			b.status, b.reprint_count, b.created_at, COALESCE(b.delivered_at,'')
			FROM balloon_tasks b LEFT JOIN teams t ON t.contest_id=b.contest_id AND t.id=b.team_id WHERE b.contest_id=? ORDER BY b.created_at`, 11, cid))
		for _, r := range rs {
			r[6] = lbl(lblBalloon, r[6])
		}
		return []string{"机房", "机位", "队伍", "题目", "颜色", "一血", "状态", "重打次数", "创建时间", "送达时间"}, rs
	case "prints":
		rs := filter(q(`SELECT p.room_id, p.room_name, p.seat_code, COALESCE(t.name, p.team_id), p.filename, p.page_count, p.status, p.reprint_count, p.created_at, COALESCE(p.printed_at,''), COALESCE(p.delivered_at,'')
			FROM print_jobs p LEFT JOIN teams t ON t.contest_id=p.contest_id AND t.id=p.team_id WHERE p.contest_id=? ORDER BY p.created_at`, 11, cid))
		for _, r := range rs {
			r[5] = lbl(lblPrint, r[5])
		}
		return []string{"机房", "机位", "队伍", "文件名", "页数", "状态", "重打次数", "提交时间", "打印时间", "送达时间"}, rs
	case "alerts":
		rs := filter(q(`SELECT a.room_id, COALESCE(rm.name,''), a.seat_code, COALESCE(t.name, a.team_id), a.severity, a.title, a.hit_count, a.status,
			COALESCE(a.triage_note,''), COALESCE(a.verdict_action,''), COALESCE(a.verdict_reason,''), COALESCE(a.verdict_by,''), a.created_at, COALESCE(a.verdict_at,'')
			FROM proctor_alerts a LEFT JOIN rooms rm ON rm.id=a.room_id LEFT JOIN teams t ON t.contest_id=a.contest_id AND t.id=a.team_id
			WHERE a.contest_id=? ORDER BY a.created_at`, 14, cid))
		for _, r := range rs {
			r[3] = lbl(lblSev, r[3])
			r[6] = lbl(lblAlert, r[6])
		}
		return []string{"机房", "机位", "队伍", "级别", "告警", "触发次数", "状态", "研判备注", "裁定", "裁定理由", "裁定人", "发生时间", "裁定时间"}, rs
	case "tickets":
		rs := filter(q(`SELECT f.room_id, COALESCE(rm.name,''), f.seat_code, COALESCE(t.name, f.team_id), f.category, f.message, f.status, f.assignee, COALESCE(f.resolution,''),
			f.created_at, COALESCE(f.accepted_at,''), COALESCE(f.resolved_at,'')
			FROM floor_tickets f LEFT JOIN rooms rm ON rm.id=f.room_id LEFT JOIN teams t ON t.contest_id=f.contest_id AND t.id=f.team_id
			WHERE f.contest_id=? ORDER BY f.created_at`, 12, cid))
		for _, r := range rs {
			r[5] = lbl(lblTicket, r[5])
		}
		return []string{"机房", "机位", "队伍", "类型", "内容", "状态", "处理人", "处理结果", "发起时间", "接单时间", "解决时间"}, rs
	case "awards":
		out := [][]string{}
		for _, a := range q(`SELECT citation, award_tier, team_ids_json FROM awards WHERE contest_id=? ORDER BY sort_order`, 3, cid) {
			var tids []string
			_ = json.Unmarshal([]byte(a[2]), &tids)
			for _, tid := range tids {
				var tname, oname string
				_ = s.Store.DB.QueryRow(`SELECT t.name, COALESCE(o.name,'') FROM teams t LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id WHERE t.contest_id=? AND t.id=?`, cid, tid).Scan(&tname, &oname)
				out = append(out, []string{a[0], a[1], tname, oname})
			}
		}
		return []string{"奖项", "等级", "队伍", "学校"}, out
	case "audit":
		rs := q(`SELECT created_at, actor_name, actor_username, actor_roles, action, target_type, target_id, detail, risk_level, ip_addr FROM audit_logs WHERE contest_id=? ORDER BY created_at`, 10, cid)
		for _, r := range rs {
			r[8] = lbl(lblRisk, r[8])
		}
		return []string{"时间", "操作人", "账号", "角色", "操作", "对象类型", "对象", "详情", "风险", "来源 IP"}, rs
	}
	return nil, nil
}

func csvBytes(headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	buf.WriteString("\ufeff") // Excel 打开 UTF-8 CSV 不乱码
	w := csv.NewWriter(&buf)
	_ = w.Write(headers)
	_ = w.WriteAll(rows)
	w.Flush()
	return buf.Bytes()
}

func attachName(name string) string {
	return fmt.Sprintf(`attachment; filename="export.%s"; filename*=UTF-8''%s`, strings.TrimPrefix(name[strings.LastIndex(name, "."):], "."), url.PathEscape(name))
}

func (s *Server) handleExportData(w http.ResponseWriter, r *http.Request) {
	cid, key := r.PathValue("cid"), r.PathValue("resource")
	format := r.URL.Query().Get("format")
	rooms := []string{}
	for _, x := range strings.Split(r.URL.Query().Get("room_ids"), ",") {
		if x = strings.TrimSpace(x); x != "" {
			rooms = append(rooms, x)
		}
	}
	subj := s.resolveRequestSubject(r)
	allow := func(rid string) bool { return subj != nil && subj.AllowsRoom(rid) }
	var cname string
	_ = s.Store.DB.QueryRow(`SELECT name FROM contests WHERE id = ?`, cid).Scan(&cname)
	if cname == "" {
		cname = cid
	}
	stamp := s.NTP.Now().Format("20060102-1504")

	if key == "archive" {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		readme := []string{cname + " · 赛事归档", "导出时间：" + s.NTP.Now().Format("2006-01-02 15:04:05"), ""}
		for _, d := range exportDefs {
			h, rs := s.buildExportRows(cid, d.Key, nil, allow)
			f, _ := zw.Create(d.Title + ".csv")
			_, _ = f.Write(csvBytes(h, rs))
			readme = append(readme, fmt.Sprintf("%s.csv  %d 行", d.Title, len(rs)))
		}
		// CLICS 事件流：评测系统同步和本系统产生的全部事件
		if rows, err := s.Store.DB.Query(`SELECT token, event_type, COALESCE(entity_id,''), data_json FROM clics_events WHERE contest_id = ? ORDER BY seq`, cid); err == nil {
			f, _ := zw.Create("event-feed.ndjson")
			n := 0
			for rows.Next() {
				var tok, typ, id, data string
				if rows.Scan(&tok, &typ, &id, &data) != nil {
					continue
				}
				line, _ := json.Marshal(map[string]any{"token": tok, "type": typ, "id": id, "data": json.RawMessage(data)})
				_, _ = f.Write(append(line, '\n'))
				n++
			}
			rows.Close()
			readme = append(readme, fmt.Sprintf("event-feed.ndjson  %d 个事件（CLICS 格式）", n))
		}
		f, _ := zw.Create("说明.txt")
		_, _ = f.Write([]byte(strings.Join(readme, "\r\n")))
		_ = zw.Close()
		s.auditFromReq(r, cid, "导出完整赛事归档", "export", "archive", "", "medium")
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", attachName(fmt.Sprintf("%s_赛事归档_%s.zip", cname, stamp)))
		_, _ = w.Write(buf.Bytes())
		return
	}
	var def *exportDef
	for i := range exportDefs {
		if exportDefs[i].Key == key {
			def = &exportDefs[i]
		}
	}
	if def == nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "不支持的导出项"})
		return
	}
	if !def.RoomScoped {
		rooms = nil
	}
	headers, rows := s.buildExportRows(cid, key, rooms, allow)
	risk := "low"
	if key == "teams" || key == "audit" {
		risk = "medium"
	}
	s.auditFromReq(r, cid, "导出"+def.Title, "export", key, strings.Join(rooms, ","), risk)
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", attachName(fmt.Sprintf("%s_%s_%s.csv", cname, def.Title, stamp)))
		_, _ = w.Write(csvBytes(headers, rows))
		return
	}
	xlsx, err := export.BuildXLSX(def.Title, headers, rows)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", attachName(fmt.Sprintf("%s_%s_%s.xlsx", cname, def.Title, stamp)))
	_, _ = w.Write(xlsx)
}

// handleExportSummary GET /export-summary —— 各导出项的行数，供页面显示。
func (s *Server) handleExportSummary(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	count := func(sql string) int {
		var n int
		_ = s.Store.DB.QueryRow(sql, cid).Scan(&n)
		return n
	}
	out := map[string]int{
		"teams":    count(`SELECT COUNT(*) FROM teams WHERE contest_id=? AND COALESCE(registration_status,'approved')='approved'`),
		"seats":    count(`SELECT COUNT(*) FROM seat_assignments WHERE contest_id=?`),
		"checkin":  count(`SELECT COUNT(*) FROM teams WHERE contest_id=? AND checked_in_at IS NOT NULL AND checked_in_at != ''`),
		"balloons": count(`SELECT COUNT(*) FROM balloon_tasks WHERE contest_id=?`),
		"prints":   count(`SELECT COUNT(*) FROM print_jobs WHERE contest_id=?`),
		"alerts":   count(`SELECT COUNT(*) FROM proctor_alerts WHERE contest_id=?`),
		"tickets":  count(`SELECT COUNT(*) FROM floor_tickets WHERE contest_id=?`),
		"awards":   count(`SELECT COUNT(*) FROM awards WHERE contest_id=?`),
		"audit":    count(`SELECT COUNT(*) FROM audit_logs WHERE contest_id=?`),
		"events":   count(`SELECT COUNT(*) FROM clics_events WHERE contest_id=?`),
	}
	respondJSON(w, http.StatusOK, out)
}
