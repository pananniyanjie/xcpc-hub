package api

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
	"xcpc-hub/server/internal/storage"

	"github.com/jung-kurt/gofpdf"
	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/pdfutil"
)

var orderedStagePipeline = []string{
	"PRE_LOCKED",
	"ARRIVAL_CHECKIN",
	"IDENTITY_VERIFY",
	"NOTICE_READING",
	"COUNTDOWN_LOCKED",
	"RUNNING",
	"FROZEN",
	"ENDED_LOCKED",
	"THAWED",
}

func nextStageInOrder(cur string) (string, bool) {
	for i, st := range orderedStagePipeline {
		if st == cur && i+1 < len(orderedStagePipeline) {
			return orderedStagePipeline[i+1], true
		}
	}
	return "", false
}

// handleContestOverview returns unified match-day metrics, actionable todo items, room health, and recent judgements (S2-02, 05 §1.1).
func (s *Server) handleContestOverview(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	subj := s.resolveRequestSubject(r)
	if subj == nil {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录"})
		return
	}

	var name, stage, controlMode, startTime, participationMode string
	var durSec, frzSec int
	if err := s.Store.DB.QueryRow(`
		SELECT name, exam_stage, COALESCE(control_mode,'AUTO'), start_time, duration_sec, freeze_duration_sec, COALESCE(participation_mode,'team')
		FROM contests WHERE id = ?
	`, cid).Scan(&name, &stage, &controlMode, &startTime, &durSec, &frzSec, &participationMode); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}

	var totalTeams, checkedInTeams, pendingApprove int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(participation_way,'offline') = 'offline'`, cid).Scan(&totalTeams)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(participation_way,'offline') = 'offline' AND checkin_stage IN ('COUNTDOWN_LOCKED','RUNNING')`, cid).Scan(&checkedInTeams)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(registration_status,'approved') = 'pending'`, cid).Scan(&pendingApprove)

	var totalSub, totalAC, recent10MinSub int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM submissions WHERE contest_id = ?`, cid).Scan(&totalSub)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM judgements WHERE contest_id = ? AND judgement_type_id = 'AC'`, cid).Scan(&totalAC)
	tenMinAgo := s.NTP.Now().Add(-10 * time.Minute).Format(time.RFC3339)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM submissions WHERE contest_id = ? AND submit_time >= ?`, cid, tenMinAgo).Scan(&recent10MinSub)

	var pendingBalloons int
	var oldestBalloonCreated string
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(MIN(created_at),'') FROM balloon_tasks WHERE contest_id = ? AND status != 'DELIVERED'`, cid).Scan(&pendingBalloons, &oldestBalloonCreated)
	longestBalloonWaitSec := 0
	if oldestBalloonCreated != "" {
		if t0, err := time.Parse(time.RFC3339, oldestBalloonCreated); err == nil {
			longestBalloonWaitSec = int(s.NTP.Now().Sub(t0).Seconds())
			if longestBalloonWaitSec < 0 {
				longestBalloonWaitSec = 0
			}
		}
	}

	var totalDevices, onlineDevices, onlinePrinters, totalPrinters int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE contest_id = ? AND client_type = 'exam'`, cid).Scan(&totalDevices)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE contest_id = ? AND client_type = 'exam' AND status = 'online'`, cid).Scan(&onlineDevices)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type IN ('balloon_printer','code_printer')`).Scan(&totalPrinters)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type IN ('balloon_printer','code_printer') AND status = 'online'`).Scan(&onlinePrinters)

	// Actionable todo items (05 §1.1: high-risk alerts, unassigned tickets, offline > 1m devices, paper-out/paused printers, storage/tools)
	var todos []map[string]interface{}
	alRows, _ := s.Store.DB.Query(`
		SELECT a.id, a.severity, a.seat_code, COALESCE(t.name,''), a.title, a.room_id, a.created_at, a.team_id
		FROM proctor_alerts a
		LEFT JOIN teams t ON t.contest_id = a.contest_id AND t.id = a.team_id
		WHERE a.contest_id = ? AND a.status = 'OPEN'
		ORDER BY CASE WHEN a.severity='CRITICAL' THEN 0 WHEN a.severity='HIGH' THEN 1 ELSE 2 END, a.created_at DESC
		LIMIT 10
	`, cid)
	if alRows != nil {
		for alRows.Next() {
			var aid, sev, scode, tname, title, rid, cat, teamID string
			if alRows.Scan(&aid, &sev, &scode, &tname, &title, &rid, &cat, &teamID) == nil {
				if !subj.AllowsRoom(rid) {
					continue
				}
				tone := "warn"
				label := "可疑"
				if sev == "CRITICAL" || sev == "HIGH" {
					tone = "danger"
					label = "高危"
				}
				todos = append(todos, map[string]interface{}{
					"id":           aid,
					"kind":         "alert",
					"tone":         tone,
					"badge":        label,
					"seat_code":    scode,
					"team_name":    tname,
					"team_id":      teamID,
					"room_id":      rid,
					"severity":     sev,
					"title":        title,
					"created_at":   cat,
					"action_label": "研判",
					"action_route": "/console/alerts?id=" + aid,
				})
			}
		}
		alRows.Close()
	}

	tkRows, _ := s.Store.DB.Query(`
		SELECT tk.id, tk.seat_code, COALESCE(t.name,''), tk.category, tk.message, tk.room_id, tk.created_at
		FROM floor_tickets tk
		LEFT JOIN teams t ON t.contest_id = tk.contest_id AND t.id = tk.team_id
		WHERE tk.contest_id = ? AND tk.status = 'OPEN'
		ORDER BY tk.created_at ASC LIMIT 8
	`, cid)
	if tkRows != nil {
		for tkRows.Next() {
			var tid, scode, tname, cat, msg, rid, created string
			if tkRows.Scan(&tid, &scode, &tname, &cat, &msg, &rid, &created) == nil {
				if !subj.AllowsRoom(rid) {
					continue
				}
				todos = append(todos, map[string]interface{}{
					"id":           tid,
					"kind":         "ticket",
					"tone":         "warn",
					"badge":        "工单",
					"seat_code":    scode,
					"team_name":    tname,
					"title":        msg,
					"room_id":      rid,
					"category":     cat,
					"created_at":   created,
					"action_label": "接单",
					"action_route": "/console/tickets?id=" + tid,
				})
			}
		}
		tkRows.Close()
	}

	// Overdue balloons (> timeout_min, default 10 minutes: F-BL-03; same rule as the balloons board)
	balloonTimeout := s.balloonTimeoutMin(cid)
	tenMinBalloon := s.NTP.Now().Add(-time.Duration(balloonTimeout) * time.Minute).Format(time.RFC3339)
	var overdueBalloonCnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM balloon_tasks WHERE contest_id = ? AND status != 'DELIVERED' AND created_at <= ?`, cid, tenMinBalloon).Scan(&overdueBalloonCnt)
	if overdueBalloonCnt > 0 {
		todos = append(todos, map[string]interface{}{
			"id":           "overdue_balloons",
			"kind":         "balloon",
			"tone":         "danger",
			"badge":        "气球超时",
			"title":        fmt.Sprintf("%d 个气球等待超过 %d 分钟", overdueBalloonCnt, balloonTimeout),
			"created_at":   oldestBalloonCreated,
			"action_label": "处理",
			"action_route": "/console/balloons?filter=overdue",
		})
	}

	// Exam machines offline for more than 1 minute (05 §1.1)
	oneMinAgo := s.NTP.Now().Add(-1 * time.Minute).Format(time.RFC3339)
	offRows, _ := s.Store.DB.Query(`
		SELECT d.client_id, d.room_id, COALESCE(st.seat_code, d.seat_id, ''), d.last_seen_at
		FROM devices d LEFT JOIN seats st ON st.id = d.seat_id
		WHERE d.client_type = 'exam' AND (d.contest_id = ? OR d.contest_id = '')
		  AND (d.status != 'online' OR d.last_seen_at < ?)
		ORDER BY d.last_seen_at ASC LIMIT 50
	`, cid, oneMinAgo)
	var offlineSeats []string
	oldestOffline := ""
	if offRows != nil {
		for offRows.Next() {
			var did, rid, scode, seen string
			if offRows.Scan(&did, &rid, &scode, &seen) == nil && subj.AllowsRoom(rid) {
				label := scode
				if label == "" {
					label = did
				}
				if seen != "" {
					if t0, err := time.Parse(time.RFC3339, seen); err == nil {
						label += "（离线 " + humanDurationCN(s.NTP.Now().Sub(t0)) + "）"
					}
				}
				offlineSeats = append(offlineSeats, label)
				if oldestOffline == "" {
					oldestOffline = seen
				}
			}
		}
		offRows.Close()
	}
	if len(offlineSeats) > 0 {
		shown := offlineSeats
		if len(shown) > 3 {
			shown = shown[:3]
		}
		title := fmt.Sprintf("%d 台考试机离线", len(offlineSeats))
		todos = append(todos, map[string]interface{}{
			"id":           "offline_devices",
			"kind":         "device",
			"tone":         "idle",
			"badge":        "离线",
			"title":        title,
			"detail":       strings.Join(shown, "、"),
			"created_at":   oldestOffline,
			"action_label": "查看设备",
			"action_route": "/console/devices?status=offline",
		})
	}

	// Teams not yet checked in (offline participation), with their seat codes
	var absentSeats []string
	abRows, _ := s.Store.DB.Query(`
		SELECT COALESCE(st.seat_code, ''), t.name
		FROM teams t
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id
		LEFT JOIN seats st ON st.id = sa.seat_id
		WHERE t.contest_id = ? AND COALESCE(t.participation_way,'offline') = 'offline'
		  AND COALESCE(t.checkin_stage,'') NOT IN ('COUNTDOWN_LOCKED','RUNNING')
		ORDER BY st.seat_code LIMIT 6
	`, cid)
	if abRows != nil {
		for abRows.Next() {
			var scode, tname string
			if abRows.Scan(&scode, &tname) == nil {
				if scode != "" {
					absentSeats = append(absentSeats, scode)
				} else {
					absentSeats = append(absentSeats, tname)
				}
			}
		}
		abRows.Close()
	}

	// Pending counts for sidebar badges (server truth, not client-side unread state)
	var openAlertCnt, openTicketCnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM proctor_alerts WHERE contest_id = ? AND status = 'OPEN'`, cid).Scan(&openAlertCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM floor_tickets WHERE contest_id = ? AND status = 'OPEN'`, cid).Scan(&openTicketCnt)

	// Upstream judge sync status
	var upstreamType string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(upstream_type,'manual') FROM contests WHERE id = ?`, cid).Scan(&upstreamType)
	var pendingJudge int
	_ = s.Store.DB.QueryRow(`
		SELECT COUNT(*) FROM submissions s
		LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		WHERE s.contest_id = ? AND (j.submission_id IS NULL OR COALESCE(j.judgement_type_id,'') = '')
	`, cid).Scan(&pendingJudge)
	upstream := map[string]interface{}{
		"type":          upstreamType,
		"running":       false,
		"pending_judge": pendingJudge,
	}
	if s.Adapter != nil {
		for _, st := range s.Adapter.AllStatuses() {
			if st.ContestID != cid {
				continue
			}
			upstream["running"] = st.Running
			upstream["events_synced"] = st.EventsSynced
			upstream["last_error"] = st.LastError
			if !st.LastSyncAt.IsZero() {
				upstream["last_sync_at"] = st.LastSyncAt.Format(time.RFC3339)
				upstream["lag_sec"] = float64(time.Since(st.LastSyncAt).Milliseconds()/100) / 10
			}
		}
	}

	// Room summary cards
	// 先读完机房列表再逐个统计：遍历结果集时再查库会占用两个连接，并发多时连接池会互相等待而卡死。
	type roomRow struct {
		id, name string
		paused   int
	}
	var roomList []roomRow
	if rmRows, err := s.Store.DB.Query(`SELECT id, name, print_paused FROM rooms ORDER BY id ASC`); err == nil {
		for rmRows.Next() {
			var rr roomRow
			if rmRows.Scan(&rr.id, &rr.name, &rr.paused) == nil {
				roomList = append(roomList, rr)
			}
		}
		rmRows.Close()
	}
	var rooms []map[string]interface{}
	{
		for _, rr := range roomList {
			rid, rname, ppaused := rr.id, rr.name, rr.paused
			{
				if !subj.AllowsRoom(rid) {
					continue
				}
				var seatCnt, onlineCnt, critCnt, warnCnt, tkCnt int
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seats WHERE room_id = ? AND status = 'normal'`, rid).Scan(&seatCnt)
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE room_id = ? AND client_type = 'exam' AND status = 'online'`, rid).Scan(&onlineCnt)
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM proctor_alerts WHERE contest_id = ? AND room_id = ? AND status = 'OPEN' AND severity IN ('CRITICAL','HIGH')`, cid, rid).Scan(&critCnt)
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM proctor_alerts WHERE contest_id = ? AND room_id = ? AND status IN ('OPEN','ACKNOWLEDGED') AND severity NOT IN ('CRITICAL','HIGH')`, cid, rid).Scan(&warnCnt)
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM floor_tickets WHERE contest_id = ? AND room_id = ? AND status != 'RESOLVED'`, cid, rid).Scan(&tkCnt)
				seatStates := s.roomSeatStates(cid, rid)
				rooms = append(rooms, map[string]interface{}{
					"seats":        seatStates,
					"room_id":      rid,
					"room_name":    rname,
					"seat_count":   seatCnt,
					"online_count": onlineCnt,
					"danger_count": critCnt,
					"warn_count":   warnCnt,
					"ticket_count": tkCnt,
					"print_paused": ppaused == 1,
				})
				if ppaused == 1 {
					todos = append(todos, map[string]interface{}{
						"id":           "printer_" + rid,
						"kind":         "printer",
						"tone":         "warn",
						"badge":        "打印",
						"title":        rname + " 打印站已暂停出票",
						"action_label": "处理",
						"action_route": "/console/balloons",
					})
				}
			}
		}
	}

	// Recent 20 judgements
	jRows, _ := s.Store.DB.Query(`
		SELECT s.id, s.submit_time, COALESCE(st.seat_code,''), COALESCE(t.name, s.team_id),
		       COALESCE(p.label, s.problem_id), COALESCE(p.rgb, '#3370FF'), COALESCE(j.judgement_type_id, 'PENDING'),
		       COALESCE(bt.is_first_blood, 0)
		FROM (SELECT * FROM submissions WHERE contest_id = ? ORDER BY submit_time DESC LIMIT 20) s
		LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		LEFT JOIN teams t ON t.contest_id = s.contest_id AND t.id = s.team_id
		LEFT JOIN problems p ON p.contest_id = s.contest_id AND p.id = s.problem_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = s.contest_id AND sa.team_id = s.team_id
		LEFT JOIN seats st ON st.id = sa.seat_id
		LEFT JOIN balloon_tasks bt ON bt.contest_id = s.contest_id AND bt.submission_id = s.id
		ORDER BY s.submit_time DESC
	`, cid)
	var recentJudgements []map[string]interface{}
	if jRows != nil {
		for jRows.Next() {
			var sid, stime, scode, tname, plabel, prgb, jtype string
			var fb int
			if jRows.Scan(&sid, &stime, &scode, &tname, &plabel, &prgb, &jtype, &fb) == nil {
				recentJudgements = append(recentJudgements, map[string]interface{}{
					"submission_id":  sid,
					"submit_time":    stime,
					"seat_code":      scode,
					"team_name":      tname,
					"problem_label":  plabel,
					"problem_rgb":    prgb,
					"judgement_type": jtype,
					"is_first_blood": fb == 1,
				})
			}
		}
		jRows.Close()
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id":          cid,
		"contest_name":        name,
		"exam_stage":          stage,
		"control_mode":        NormalizeControlMode(controlMode),
		"participation_mode":  participationMode,
		"start_time":          startTime,
		"duration_sec":        durSec,
		"freeze_duration_sec": frzSec,
		"metrics": map[string]interface{}{
			"checked_in":               checkedInTeams,
			"total_teams":              totalTeams,
			"pending_approve":          pendingApprove,
			"total_submissions":        totalSub,
			"total_ac":                 totalAC,
			"recent_10m_submissions":   recent10MinSub,
			"pending_balloons":         pendingBalloons,
			"longest_balloon_wait_sec": longestBalloonWaitSec,
			"online_devices":           onlineDevices,
			"total_devices":            totalDevices,
			"offline_devices":          maxInt(0, totalDevices-onlineDevices),
			"overdue_balloons":         overdueBalloonCnt,
			"open_alerts":              openAlertCnt,
			"open_tickets":             openTicketCnt,
		},
		"absent_seats":      absentSeats,
		"upstream":          upstream,
		"checkin_at":        s.stageEnteredAt(cid, "ARRIVAL_CHECKIN"),
		"todos":             todos,
		"rooms":             rooms,
		"recent_judgements": recentJudgements,
		"system": map[string]interface{}{
			"ntp_status":      s.NTP.Status(),
			"db_healthy":      s.Store.HealthStatus().Healthy,
			"online_printers": onlinePrinters,
			"total_printers":  totalPrinters,
			"pres_clients":    len(s.PresHub.ListClients()),
		},
	})
}

// handleContestReadiness evaluates the 11 pre-contest checklist items automatically (S4-08, 05 §1.2, F-SC-05).
func (s *Server) handleContestReadiness(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	items, hasBlocker := s.computeReadinessItems(cid)
	doneCnt := 0
	for _, it := range items {
		if it["status"] == "done" {
			doneCnt++
		}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id":  cid,
		"done_count":  doneCnt,
		"total_count": len(items),
		"has_blocker": hasBlocker,
		"items":       items,
	})
}

func (s *Server) computeReadinessItems(cid string) ([]map[string]interface{}, bool) {
	var cname, stime, utype string
	var durSec int
	_ = s.Store.DB.QueryRow(`SELECT name, start_time, duration_sec, upstream_type FROM contests WHERE id = ?`, cid).Scan(&cname, &stime, &durSec, &utype)

	var teamCnt, pendingCnt, offlineTeamCnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ?`, cid).Scan(&teamCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(registration_status,'approved') = 'pending'`, cid).Scan(&pendingCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(participation_way,'offline') = 'offline'`, cid).Scan(&offlineTeamCnt)

	var roomCnt, normalSeatCnt, spareSeatCnt, assignedCnt, boundDevCnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM rooms`).Scan(&roomCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seats WHERE status = 'normal'`).Scan(&normalSeatCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seats WHERE status = 'spare'`).Scan(&spareSeatCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seat_assignments WHERE contest_id = ?`, cid).Scan(&assignedCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type = 'exam' AND seat_id != ''`).Scan(&boundDevCnt)

	var matCnt, ruleCnt, printerOnline, printerTotal, pairedScreenCnt, subCnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM materials_status WHERE contest_id = ?`, cid).Scan(&matCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM policy_profiles WHERE contest_id = ?`, cid).Scan(&ruleCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type IN ('balloon_printer','code_printer') AND status = 'online'`).Scan(&printerOnline)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type IN ('balloon_printer','code_printer')`).Scan(&printerTotal)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM paired_screens WHERE contest_id = ? AND paired_at != ''`, cid).Scan(&pairedScreenCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM clics_events WHERE contest_id = ?`, cid).Scan(&subCnt)

	items := []map[string]interface{}{}
	hasBlocker := false
	// 负责角色（原型「负责人」列；角色名称见 02-用户角色与权限模型）
	owners := map[string]string{
		"contest_info": "赛事主管", "teams": "赛务专员", "rooms": "技术支持", "seating": "赛务专员",
		"materials": "赛务专员", "device_reg": "技术支持", "policy": "技术支持", "printers": "技术支持",
		"screens": "播控导演", "upstream": "赛事主管", "rehearsal": "赛事主管",
		"video": "技术支持", "command_channel": "技术支持",
	}
	add := func(key, title, st, summary, actionLabel, route string) {
		if st == "fail" {
			hasBlocker = true
		}
		items = append(items, map[string]interface{}{
			"key": key, "title": title, "status": st, "summary": summary,
			"action_label": actionLabel, "action_route": route, "owner": owners[key],
		})
	}

	// 1. Contest basic info
	if cname != "" && stime != "" && durSec > 0 {
		add("contest_info", "赛事信息", "done", fmt.Sprintf("已填写，开赛 %s", stime), "查看设置", "/console/contest")
	} else {
		add("contest_info", "赛事信息", "fail", "尚未配置开赛时间与比赛时长", "去设置", "/console/contest")
	}
	// 2. Teams import & approval
	if teamCnt == 0 {
		add("teams", "队伍导入", "fail", "还没有导入参赛数据", "导入队伍", "/console/teams")
	} else if pendingCnt > 0 {
		add("teams", "队伍导入", "warn", fmt.Sprintf("共 %d 支，其中 %d 支待审核", teamCnt, pendingCnt), "去审核", "/console/teams?status=pending")
	} else {
		add("teams", "队伍导入", "done", fmt.Sprintf("共 %d 支参赛队伍，已全部就绪", teamCnt), "查看", "/console/teams")
	}
	// 3. Rooms & seats
	if roomCnt == 0 || normalSeatCnt < offlineTeamCnt {
		add("rooms", "机房平面图", "fail", fmt.Sprintf("%d 个机房，%d 个可用机位（需 %d 个）", roomCnt, normalSeatCnt, offlineTeamCnt), "编辑机房", "/console/rooms")
	} else {
		add("rooms", "机房平面图", "done", fmt.Sprintf("%d 个机房，%d 个比赛机位 + %d 个备用机", roomCnt, normalSeatCnt, spareSeatCnt), "查看", "/console/rooms")
	}
	// 4. Seating
	if offlineTeamCnt > 0 && assignedCnt == 0 {
		add("seating", "排座", "fail", fmt.Sprintf("0 / %d 已排座", offlineTeamCnt), "去排座", "/console/seating")
	} else if assignedCnt < offlineTeamCnt {
		add("seating", "排座", "warn", fmt.Sprintf("已排 %d / %d", assignedCnt, offlineTeamCnt), "去排座", "/console/seating")
	} else {
		add("seating", "排座", "done", fmt.Sprintf("已完成全部 %d 个机位排座", assignedCnt), "查看", "/console/seating")
	}
	// 5. Materials
	if matCnt >= 2 {
		add("materials", "物料打印", "done", "桌签、密码条已生成打印", "查看", "/console/materials")
	} else {
		add("materials", "物料打印", "warn", "建议提前打印桌签与密码条", "去打印", "/console/materials")
	}
	// 6. Exam machine seat registration
	if offlineTeamCnt > 0 && boundDevCnt < offlineTeamCnt {
		st := "warn"
		if boundDevCnt == 0 {
			st = "fail"
		}
		add("device_reg", "考试机登记", st, fmt.Sprintf("%d / %d 台已登记绑定", boundDevCnt, offlineTeamCnt), "开启登记模式", "/console/schedule")
	} else {
		add("device_reg", "考试机登记", "done", fmt.Sprintf("%d 台考试机已绑定机位", boundDevCnt), "查看设备", "/console/devices")
	}
	// 7. Network policy
	if ruleCnt > 0 {
		add("policy", "网络策略", "done", "已配置考试端网络白名单策略", "查看策略", "/console/policy")
	} else {
		add("policy", "网络策略", "warn", "使用默认内网白名单，建议核对比赛网址", "配置策略", "/console/policy")
	}
	// 8. Printers
	if printerTotal > 0 && printerOnline == printerTotal {
		add("printers", "打印站", "done", fmt.Sprintf("%d / %d 在线", printerOnline, printerTotal), "查看", "/console/balloons")
	} else {
		add("printers", "打印站", "warn", fmt.Sprintf("%d / %d 在线", printerOnline, printerTotal), "查看", "/console/balloons")
	}
	// 9. Paired screens
	if pairedScreenCnt > 0 {
		add("screens", "大屏配对", "done", fmt.Sprintf("%d 块大屏已配对", pairedScreenCnt), "播控台", "/console/ceremony")
	} else {
		add("screens", "大屏配对", "warn", "尚未配对现场大屏", "去配对", "/console/ceremony")
	}
	// 10. Upstream OJ
	add("upstream", "评测系统对接", "done", fmt.Sprintf("数据源：%s", strings.ToUpper(utype)), "查看对接", "/console/upstream")
	// 11. Rehearsal
	if subCnt > 0 {
		add("rehearsal", "全流程演练", "done", fmt.Sprintf("已有 %d 条事件流数据验证", subCnt), "演练回放", "/console/upstream")
	} else {
		add("rehearsal", "全流程演练", "todo", "尚未进行事件回放演练", "开始演练", "/console/upstream")
	}
	// 12. 考试机录屏（心跳上报的录屏健康度）
	vst, vsum := s.readinessVideoItem(cid)
	add("video", "考试机录屏", vst, vsum, "查看设备", "/console/devices")
	// 13. 指令通道（一次“刷新配置”的回执）
	cst, csum := s.readinessCommandItem(cid)
	add("command_channel", "指令通道", cst, csum, "开始检测", "")
	items[len(items)-1]["action_api"] = "/readiness/command-check"

	return items, hasBlocker
}

// handleAdvanceNextStage enforces sequential stage progression (S2-03, F-SC-01, F-SC-02, F-SC-05).
func (s *Server) handleAdvanceNextStage(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TargetStage string `json:"target_stage"`
		Force       bool   `json:"force"`
		Reason      string `json:"reason"`
		RoomID      string `json:"room_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	var curStage, cmode string
	if err := s.Store.DB.QueryRow(`SELECT exam_stage, COALESCE(control_mode,'AUTO') FROM contests WHERE id = ?`, cid).Scan(&curStage, &cmode); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	if NormalizeControlMode(cmode) == ControlModeAuto && !req.Force {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "当前按时间表自动推进，如需手动推进请先切换为“手动推进”方式"})
		return
	}

	expectedNext, hasNext := nextStageInOrder(curStage)
	target := strings.TrimSpace(req.TargetStage)
	if target == "" {
		if !hasNext {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "当前已是最后阶段"})
			return
		}
		target = expectedNext
	} else if target != expectedNext {
		if !req.Force || strings.TrimSpace(req.Reason) == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "不允许跨阶段跳转；例外操作需勾选强制执行并填写理由"})
			return
		}
	}

	// Block entering ARRIVAL_CHECKIN if readiness checklist has blockers (F-SC-05)
	if curStage == "PRE_LOCKED" && target == "ARRIVAL_CHECKIN" && !req.Force {
		_, hasBlocker := s.computeReadinessItems(cid)
		if hasBlocker {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "赛前就绪清单存在阻塞项，请先处理完成后再开始检录"})
			return
		}
	}

	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage = ? WHERE id = ?`, target, cid)
	if target == "RUNNING" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET started_at = COALESCE(started_at, ?) WHERE id = ?`, nowISO, cid)
		// 只把已签到（倒计时锁定）的队伍推进到 RUNNING，缺席队伍保持原状，签到卡片才能如实显示缺席。
		_, _ = s.Store.DB.Exec(`UPDATE teams SET checkin_stage = 'RUNNING' WHERE contest_id = ? AND checkin_stage = 'COUNTDOWN_LOCKED'`, cid)
	} else if target == "FROZEN" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET frozen_at = ? WHERE id = ?`, nowISO, cid)
	} else if target == "ENDED_LOCKED" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET ended_at = ? WHERE id = ?`, nowISO, cid)
	} else if target == "THAWED" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET thawed_at = ? WHERE id = ?`, nowISO, cid)
		s.CDS.ThawFrozenJudgements(cid)
	}

	actor := s.actorName(r)
	_, delivered := s.broadcastExamStage(cid, req.RoomID, target, actor)
	s.recordScheduleLog(cid, req.RoomID, actor, curStage, target, fmt.Sprintf("%s → %s", curStage, target), req.Reason, fmt.Sprintf("送达 %d 台", delivered))
	s.auditFromReq(r, cid, "推进赛程阶段", "contest", cid, fmt.Sprintf("%s -> %s (%s)", curStage, target, req.Reason), "medium")

	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: cid,
		Topic:     "stage",
		Payload:   map[string]interface{}{"from": curStage, "stage": target, "delivered": delivered},
	})
	respondJSON(w, http.StatusOK, map[string]interface{}{"exam_stage": target, "delivered": delivered})
}

func (s *Server) handlePauseOrResumeContest(pause bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cid := r.PathValue("cid")
		var req struct {
			RoomID  string `json:"room_id"`
			Reason  string `json:"reason"`
			Message string `json:"message"` // 锁屏提示（选手可见）
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		var curStage string
		if err := s.Store.DB.QueryRow(`SELECT exam_stage FROM contests WHERE id = ?`, cid).Scan(&curStage); err != nil {
			respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
			return
		}
		if pause && strings.TrimSpace(req.Reason) == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写暂停原因"})
			return
		}
		roomName := req.RoomID
		if req.RoomID != "" {
			_ = s.Store.DB.QueryRow(`SELECT COALESCE(NULLIF(name,''), id) FROM rooms WHERE id = ?`, req.RoomID).Scan(&roomName)
		}
		actor := s.actorName(r)
		targetStage := "PAUSED_LOCKED"
		actionName := "全场暂停"
		extra := ""
		switch {
		case pause && req.RoomID == "":
			if curStage == "PAUSED_LOCKED" {
				respondJSON(w, http.StatusConflict, map[string]string{"error": "比赛已处于暂停状态"})
				return
			}
			_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage = ? WHERE id = ?`, targetStage, cid)
		case pause:
			actionName = roomName + " 暂停"
		case req.RoomID == "":
			if curStage != "PAUSED_LOCKED" {
				respondJSON(w, http.StatusConflict, map[string]string{"error": "比赛未处于暂停状态"})
				return
			}
			// 恢复到暂停前的阶段，并按暂停时长顺延结束时间（暂停期间计时冻结）
			var fromStage, pausedAt string
			_ = s.Store.DB.QueryRow(`SELECT from_stage, created_at FROM schedule_logs WHERE contest_id = ? AND room_id = '' AND to_stage = 'PAUSED_LOCKED'
				ORDER BY created_at DESC LIMIT 1`, cid).Scan(&fromStage, &pausedAt)
			targetStage = fromStage
			if targetStage == "" || targetStage == "PAUSED_LOCKED" {
				targetStage = "RUNNING"
			}
			actionName = "恢复比赛"
			if pt, err := time.Parse(time.RFC3339, pausedAt); err == nil && (targetStage == "RUNNING" || targetStage == "FROZEN") {
				if sec := int(s.NTP.Now().Sub(pt).Seconds()); sec > 0 {
					_, _ = s.Store.DB.Exec(`UPDATE contests SET duration_sec = duration_sec + ? WHERE id = ?`, sec, cid)
					extra = fmt.Sprintf("暂停 %s，结束时间顺延", humanDurationCN(time.Duration(sec)*time.Second))
				}
			}
			_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage = ? WHERE id = ?`, targetStage, cid)
		default:
			targetStage = curStage
			actionName = roomName + " 恢复"
			// 机房暂停期间该机房计时冻结：把暂停时长补到该机房的结束时间上
			var pausedAt string
			_ = s.Store.DB.QueryRow(`SELECT created_at FROM schedule_logs WHERE contest_id = ? AND room_id = ? AND to_stage = 'PAUSED_LOCKED'
				ORDER BY created_at DESC LIMIT 1`, cid, req.RoomID).Scan(&pausedAt)
			if pt, err := time.Parse(time.RFC3339, pausedAt); err == nil && (curStage == "RUNNING" || curStage == "FROZEN") {
				if sec := int(s.NTP.Now().Sub(pt).Seconds()); sec > 0 {
					s.addRoomPausedSeconds(cid, req.RoomID, sec)
					extra = fmt.Sprintf("暂停 %s，该机房结束时间顺延", humanDurationCN(time.Duration(sec)*time.Second))
				}
			}
		}
		_, delivered := s.broadcastExamStageMsg(cid, req.RoomID, targetStage, actor, strings.TrimSpace(req.Message))
		reason := req.Reason
		if extra != "" {
			reason = strings.TrimSpace(strings.Trim(reason+" · "+extra, " ·"))
		}
		s.recordScheduleLog(cid, req.RoomID, actor, curStage, map[bool]string{true: "PAUSED_LOCKED", false: targetStage}[pause], actionName, reason, fmt.Sprintf("送达 %d 台", delivered))
		s.auditFromReq(r, cid, actionName, "contest", cid, req.Reason, "high")
		s.Bus.PublishSystem(bus.SystemEvent{
			ContestID: cid,
			Topic:     "stage",
			Payload:   map[string]interface{}{"stage": targetStage, "room_id": req.RoomID, "delivered": delivered},
		})
		respondJSON(w, http.StatusOK, map[string]interface{}{"exam_stage": targetStage, "delivered": delivered})
	}
}

func (s *Server) handleExtendContest(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Minutes int    `json:"minutes"`
		RoomID  string `json:"room_id"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Minutes == 0 || strings.TrimSpace(req.Reason) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择延长时长并填写原因"})
		return
	}
	subj := s.resolveRequestSubject(r)
	actor := "赛事主管"
	if subj != nil {
		actor = subj.DisplayName
	}

	if req.RoomID == "" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET duration_sec = duration_sec + ? WHERE id = ?`, req.Minutes*60, cid)
	} else {
		var extRaw string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_extensions,'{}') FROM contests WHERE id = ?`, cid).Scan(&extRaw)
		extMap := map[string]map[string]interface{}{}
		_ = json.Unmarshal([]byte(extRaw), &extMap)
		prevMin := 0
		if cur, ok := extMap[req.RoomID]; ok {
			if m, ok2 := cur["extra_minutes"].(float64); ok2 {
				prevMin = int(m)
			}
		}
		extMap[req.RoomID] = map[string]interface{}{
			"extra_minutes": prevMin + req.Minutes,
			"reason":        req.Reason,
			"updated_at":    s.NTP.Now().Format(time.RFC3339),
		}
		extBytes, _ := json.Marshal(extMap)
		_, _ = s.Store.DB.Exec(`UPDATE contests SET room_extensions = ? WHERE id = ?`, string(extBytes), cid)
	}

	scope := control.Scope{Type: "CONTEST", Target: cid}
	desc := fmt.Sprintf("全场延长 %d 分钟", req.Minutes)
	if req.RoomID != "" {
		scope = control.Scope{Type: "ROOM", Target: req.RoomID}
		roomName := req.RoomID
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(NULLIF(name,''), id) FROM rooms WHERE id = ?`, req.RoomID).Scan(&roomName)
		desc = fmt.Sprintf("%s 延长 %d 分钟", roomName, req.Minutes)
	}
	_, delivered := s.CtrlHub.DispatchCommand(cid, scope, "EXTEND_TIME", map[string]interface{}{
		"minutes": req.Minutes,
		"room_id": req.RoomID,
		"reason":  req.Reason,
	}, actor)
	s.recordScheduleLog(cid, req.RoomID, actor, "", "", desc, req.Reason, fmt.Sprintf("送达 %d 台", delivered))
	s.auditFromReq(r, cid, "延长比赛时间", "contest", cid, fmt.Sprintf("%s · 原因：%s", desc, req.Reason), "high")
	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: cid,
		Topic:     "stage",
		Payload:   map[string]interface{}{"event": "extend", "minutes": req.Minutes, "room_id": req.RoomID},
	})
	respondJSON(w, http.StatusOK, map[string]interface{}{"extended_minutes": req.Minutes, "room_id": req.RoomID, "delivered": delivered})
}

func (s *Server) handleListScheduleLogs(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, _ := s.Store.DB.Query(`
		SELECT id, room_id, actor, from_stage, to_stage, action_desc, reason, delivered_summary, created_at
		FROM schedule_logs WHERE contest_id = ? ORDER BY created_at DESC LIMIT 100
	`, cid)
	var out []map[string]interface{}
	if rows != nil {
		for rows.Next() {
			var id, rid, actor, fs, ts, desc, reason, deliv, cat string
			if rows.Scan(&id, &rid, &actor, &fs, &ts, &desc, &reason, &deliv, &cat) == nil {
				out = append(out, map[string]interface{}{
					"id": id, "room_id": rid, "actor": actor, "from_stage": fs, "to_stage": ts,
					"action_desc": desc, "reason": reason, "delivered_summary": deliv, "created_at": cat,
				})
			}
		}
		rows.Close()
	}
	var extRaw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_extensions,'{}') FROM contests WHERE id = ?`, cid).Scan(&extRaw)
	var roomExts map[string]interface{}
	_ = json.Unmarshal([]byte(extRaw), &roomExts)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"logs":            out,
		"room_extensions": roomExts,
	})
}

// stageEnteredAt returns when the contest (whole venue) first entered the given stage, or "" if never.
func (s *Server) stageEnteredAt(cid, stage string) string {
	var at string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(MIN(created_at),'') FROM schedule_logs WHERE contest_id = ? AND to_stage = ? AND room_id = ''`, cid, stage).Scan(&at)
	return at
}

// humanDurationCN formats a duration for UI copy: "52 秒" / "3 分钟" / "1 小时 5 分钟".
func humanDurationCN(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Seconds())
	switch {
	case sec < 60:
		return fmt.Sprintf("%d 秒", sec)
	case sec < 3600:
		return fmt.Sprintf("%d 分钟", sec/60)
	default:
		h, m := sec/3600, (sec%3600)/60
		if m == 0 {
			return fmt.Sprintf("%d 小时", h)
		}
		return fmt.Sprintf("%d 小时 %d 分钟", h, m)
	}
}

func (s *Server) recordScheduleLog(cid, roomID, actor, fromS, toS, desc, reason, delivered string) {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	id := "slog_" + hex.EncodeToString(b)
	_, _ = s.Store.DB.Exec(`
		INSERT INTO schedule_logs (id, contest_id, room_id, actor, from_stage, to_stage, action_desc, reason, delivered_summary, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, cid, roomID, actor, fromS, toS, desc, reason, delivered, s.NTP.Now().Format(time.RFC3339))
}

// handleRoomSeatStates computes the strict 5-state seat wall model (S2-05, 04 §3.2, 06 §2.2, F-PR-01~04).
// Priority: danger (open critical/high alert) > offline (>15s) > warn (open ticket or open/ack medium/low alert) > normal > empty/spare.
func (s *Server) handleRoomSeatStates(w http.ResponseWriter, r *http.Request) {
	s.writeSeatStates(w, r, r.PathValue("rid"))
}

// handleScopedSeatStates GET /contests/{cid}/seat-states —— 监考中心用：返回当前账号负责的全部机房的机位
// （按机房的路由会被中间件按 rid 校验，rid=all 对限定机房的账号不可用）。
func (s *Server) handleScopedSeatStates(w http.ResponseWriter, r *http.Request) {
	s.writeSeatStates(w, r, "all")
}

func (s *Server) writeSeatStates(w http.ResponseWriter, r *http.Request, rid string) {
	cid := r.PathValue("cid")

	// Preload scoreboard solved counts
	sb, _ := s.CDS.ComputeScoreboard(cid, true)
	solvedMap := map[string]int{}
	if rows, ok := sb["rows"].([]cds.ScoreboardRow); ok {
		for _, row := range rows {
			if v, ok2 := row.Score["num_solved"].(int); ok2 {
				solvedMap[row.TeamID] = v
			} else if vf, ok3 := row.Score["num_solved"].(float64); ok3 {
				solvedMap[row.TeamID] = int(vf)
			}
		}
	}

	seats, counts, err := s.computeSeatWall(cid, rid, solvedMap)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// 只返回当前账号负责的机房（rid=all 时也按负责范围过滤），计数随之重算
	if subj := s.resolveRequestSubject(r); subj != nil {
		kept := make([]map[string]interface{}, 0, len(seats))
		counts = map[string]int{"normal": 0, "warn": 0, "danger": 0, "offline": 0, "empty": 0, "spare": 0}
		for _, st := range seats {
			if room, _ := st["room_id"].(string); !subj.AllowsRoom(room) {
				continue
			}
			kept = append(kept, st)
			if ws, _ := st["wall_state"].(string); ws != "" {
				counts[ws]++
			}
		}
		seats = kept
	}
	if seats == nil {
		seats = []map[string]interface{}{}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id": cid,
		"room_id":    rid,
		"counts":     counts,
		"seats":      seats,
	})
}

// roomSeatStates returns the compact per-seat wall state list used by the overview room cards.
// It shares computeSeatWall with the seat wall so both views always agree.
func (s *Server) roomSeatStates(cid, rid string) []map[string]interface{} {
	seats, _, err := s.computeSeatWall(cid, rid, nil)
	if err != nil {
		return []map[string]interface{}{}
	}
	out := make([]map[string]interface{}, 0, len(seats))
	for _, st := range seats {
		out = append(out, map[string]interface{}{"seat_code": st["seat_code"], "state": st["wall_state"]})
	}
	return out
}

// computeSeatWall computes the 5-state seat model for a room ("all" for every room).
// solvedMap may be nil when solved counts are not needed.
func (s *Server) computeSeatWall(cid, rid string, solvedMap map[string]int) ([]map[string]interface{}, map[string]int, error) {

	// Preload alerts per seat/team
	type alertInfo struct {
		critOpen int
		warnOpen int
		recent   []string
	}
	alMap := map[string]*alertInfo{}
	alRows, _ := s.Store.DB.Query(`
		SELECT seat_code, team_id, severity, status, title FROM proctor_alerts
		WHERE contest_id = ? AND (room_id = ? OR ? = 'all') AND status IN ('OPEN','ACKNOWLEDGED')
		ORDER BY created_at DESC
	`, cid, rid, rid)
	if alRows != nil {
		for alRows.Next() {
			var sc, tid, sev, st, title string
			if alRows.Scan(&sc, &tid, &sev, &st, &title) == nil {
				key := sc
				if key == "" {
					key = "team:" + tid
				}
				inf := alMap[key]
				if inf == nil {
					inf = &alertInfo{}
					alMap[key] = inf
				}
				if st == "OPEN" && (sev == "CRITICAL" || sev == "HIGH") {
					inf.critOpen++
				} else {
					inf.warnOpen++
				}
				if len(inf.recent) < 3 {
					inf.recent = append(inf.recent, title)
				}
			}
		}
		alRows.Close()
	}

	// Preload open/claimed tickets per seat/team
	tkCount := map[string]int{}
	tkRows, _ := s.Store.DB.Query(`
		SELECT seat_code, team_id FROM floor_tickets
		WHERE contest_id = ? AND (room_id = ? OR ? = 'all') AND status != 'RESOLVED'
	`, cid, rid, rid)
	if tkRows != nil {
		for tkRows.Next() {
			var sc, tid string
			if tkRows.Scan(&sc, &tid) == nil {
				if sc != "" {
					tkCount[sc]++
				}
				if tid != "" {
					tkCount["team:"+tid]++
				}
			}
		}
		tkRows.Close()
	}

	q := `
		SELECT st.id, st.room_id, st.seat_code, st.row_idx, st.col_idx, st.pos_x, st.pos_y, st.status,
		       COALESCE(sa.team_id,''), COALESCE(t.name,''), COALESCE(o.name, t.department_name, ''), COALESCE(t.checkin_stage,''),
		       COALESCE(d.client_id,''), COALESCE(d.status,''), COALESCE(d.last_seen_at,''), COALESCE(d.ip_addr,'')
		FROM seats st
		LEFT JOIN seat_assignments sa ON sa.contest_id = ? AND sa.seat_id = st.id
		LEFT JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN devices d ON d.seat_id = st.id
		WHERE (? = 'all' OR st.room_id = ?)
		ORDER BY st.room_id ASC, st.row_idx ASC, st.col_idx ASC, st.seat_code ASC
	`
	rows, err := s.Store.DB.Query(q, cid, rid, rid)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	// Snapshot of live control connections, taken once instead of per seat
	liveClients := map[string]bool{}
	for _, live := range s.CtrlHub.OnlineSnapshot() {
		liveClients[live.ClientID] = true
	}

	now := s.NTP.Now()
	counts := map[string]int{"normal": 0, "warn": 0, "danger": 0, "offline": 0, "empty": 0, "spare": 0}
	var seats []map[string]interface{}

	for rows.Next() {
		var sid, sroom, scode, sstatus, tid, tname, oname, cstage, clid, dstatus, lastSeen, ipAddr string
		var rIdx, cIdx int
		var px, py float64
		if rows.Scan(&sid, &sroom, &scode, &rIdx, &cIdx, &px, &py, &sstatus, &tid, &tname, &oname, &cstage, &clid, &dstatus, &lastSeen, &ipAddr) != nil {
			continue
		}

		state := "empty"
		badges := []string{}
		var recentEvents []string
		online := false

		if sstatus == "spare" && tid == "" {
			// 换机后备用座位上已有队伍，按正常机位计算状态
			state = "spare"
		} else if sstatus == "broken" || sstatus == "disabled" || tid == "" {
			state = "empty"
		} else {
			isOnline := dstatus == "online"
			if isOnline && lastSeen != "" {
				if ls, err := time.Parse(time.RFC3339, lastSeen); err == nil && now.Sub(ls) > 15*time.Second {
					// Keep online if currently connected in CtrlHub memory
					isOnline = liveClients[clid]
				}
			}
			online = isOnline
			ai := alMap[scode]
			if ai == nil {
				ai = alMap["team:"+tid]
			}
			tks := tkCount[scode] + tkCount["team:"+tid]
			if ai != nil {
				recentEvents = ai.recent
				if ai.critOpen > 0 {
					badges = append(badges, "危")
				}
				if ai.warnOpen > 0 {
					badges = append(badges, "疑")
				}
			}
			if tks > 0 {
				badges = append(badges, "工")
			}
			if len(badges) > 2 {
				badges = badges[:2]
			}

			if ai != nil && ai.critOpen > 0 {
				state = "danger"
			} else if !isOnline {
				state = "offline"
			} else if (ai != nil && ai.warnOpen > 0) || tks > 0 {
				state = "warn"
			} else {
				state = "normal"
			}
		}
		counts[state]++
		solved := 0
		if solvedMap != nil {
			solved = solvedMap[tid]
		}
		seats = append(seats, map[string]interface{}{
			"seat_id":       sid,
			"room_id":       sroom,
			"seat_code":     scode,
			"row_idx":       rIdx,
			"col_idx":       cIdx,
			"pos_x":         px,
			"pos_y":         py,
			"seat_status":   sstatus,
			"wall_state":    state,
			"badges":        badges,
			"team_id":       tid,
			"team_name":     tname,
			"org_name":      oname,
			"checkin_stage": cstage,
			"solved":        solved,
			"client_id":     clid,
			"ip_addr":       ipAddr,
			"online":        online,
			"last_seen_at":  lastSeen,
			"recent_events": recentEvents,
		})
	}
	return seats, counts, nil
}

// alertInScope 校验告警所在机房是否在当前账号的机房范围内（初判/终判/撤销共用）。
func (s *Server) alertInScope(w http.ResponseWriter, r *http.Request, cid, aid string) bool {
	var roomID string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(room_id,'') FROM proctor_alerts WHERE id = ? AND contest_id = ?`, aid, cid).Scan(&roomID); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "告警不存在"})
		return false
	}
	if subj := s.resolveRequestSubject(r); subj != nil && roomID != "" && !subj.AllowsRoom(roomID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的操作权限"})
		return false
	}
	return true
}

// handleAlertTriage handles first-line proctor triage: watch (ACKNOWLEDGED) or dismiss (DISMISSED) (S2-08, 06 §3.1, F-PR-15).
func (s *Server) handleAlertTriage(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	aid := r.PathValue("id")
	var req struct {
		Action       string `json:"action"` // watch | dismiss | reopen
		IgnoreReason string `json:"ignore_reason"`
		Note         string `json:"note"`
		MuteSimilar  bool   `json:"mute_similar"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if !s.alertInScope(w, r, cid, aid) {
		return
	}
	var nextStatus, actionCN string
	switch req.Action {
	case "watch", "ACKNOWLEDGED":
		nextStatus = "ACKNOWLEDGED"
		actionCN = "初判持续关注"
	case "dismiss", "DISMISSED":
		if strings.TrimSpace(req.IgnoreReason) == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择忽略原因"})
			return
		}
		nextStatus = "DISMISSED"
		actionCN = "初判忽略误报"
	case "reopen":
		nextStatus = "ACKNOWLEDGED"
		actionCN = "重新打开告警"
	default:
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "未知初判动作"})
		return
	}

	subj := s.resolveRequestSubject(r)
	actor := "监考员"
	if subj != nil {
		actor = subj.DisplayName
	}
	muteInt := 0
	if req.MuteSimilar {
		muteInt = 1
	}
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, err := s.Store.DB.Exec(`
		UPDATE proctor_alerts
		SET status = ?, handled_by = ?, triage_note = ?, ignore_reason = ?, mute_similar = ?, updated_at = ?
		WHERE id = ? AND contest_id = ?
	`, nextStatus, actor, req.Note, req.IgnoreReason, muteInt, nowISO, aid, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新告警状态失败"})
		return
	}
	s.settleRecordingAfterTriage(cid, aid)
	s.auditFromReq(r, cid, actionCN, "alert", aid, req.IgnoreReason+" "+req.Note, "low")
	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: cid,
		Topic:     "alerts",
		Payload:   map[string]interface{}{"id": aid, "status": nextStatus, "handled_by": actor},
	})
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": aid, "status": nextStatus})
}

// handleAlertVerdict handles final referee verdict: CONFIRMED_CHEAT with penalty action & mandatory reason (S2-08, 06 §3.1, F-PR-16, F-DS-05).
func (s *Server) handleAlertVerdict(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	aid := r.PathValue("id")
	var req struct {
		Penalty string `json:"penalty"` // warning | no_award | disqualified
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Reason) == "" || req.Penalty == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "确认违规必须选择处理结果并填写裁定理由"})
		return
	}
	if !s.alertInScope(w, r, cid, aid) {
		return
	}
	var teamID string
	_ = s.Store.DB.QueryRow(`SELECT team_id FROM proctor_alerts WHERE id = ? AND contest_id = ?`, aid, cid).Scan(&teamID)

	subj := s.resolveRequestSubject(r)
	actor := "纪律裁判"
	if subj != nil {
		actor = subj.DisplayName
	}
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, err := s.Store.DB.Exec(`
		UPDATE proctor_alerts
		SET status = 'CONFIRMED_CHEAT', verdict_action = ?, verdict_reason = ?, verdict_by = ?, verdict_at = ?, handled_by = ?, updated_at = ?
		WHERE id = ? AND contest_id = ?
	`, req.Penalty, req.Reason, actor, nowISO, actor, nowISO, aid, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "写入终判记录失败"})
		return
	}
	s.settleRecordingAfterTriage(cid, aid)

	if teamID != "" {
		disq := 0
		// 只有“取消比赛资格”才置 disqualified（榜单清零、排名垫底）；
		// “取消评奖资格”仅记录 verdict_status=no_award，保留成绩与名次，由评奖模块排除。
		if req.Penalty == "disqualified" {
			disq = 1
		}
		_, _ = s.Store.DB.Exec(`
			UPDATE teams SET disqualified = ?, verdict_status = ?, verdict_reason = ?
			WHERE contest_id = ? AND id = ?
		`, disq, req.Penalty, req.Reason, cid, teamID)
		// Retain recordings permanently for confirmed violations (06 §5.3)
		_, _ = s.Store.DB.Exec(`UPDATE video_recordings SET keep_forever = 1 WHERE contest_id = ? AND team_id = ?`, cid, teamID)
	}

	s.auditFromReq(r, cid, "终判确认违规", "alert", aid, fmt.Sprintf("队伍: %s · 处分: %s · 理由: %s", teamID, req.Penalty, req.Reason), "high")
	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: cid,
		Topic:     "alerts",
		Payload:   map[string]interface{}{"id": aid, "status": "CONFIRMED_CHEAT", "penalty": req.Penalty, "team_id": teamID},
	})
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": aid, "status": "CONFIRMED_CHEAT", "penalty": req.Penalty})
}

func (s *Server) handleAlertRevokeVerdict(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	aid := r.PathValue("id")
	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Reason) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "撤销裁定必须填写理由"})
		return
	}
	if !s.alertInScope(w, r, cid, aid) {
		return
	}
	var teamID string
	_ = s.Store.DB.QueryRow(`SELECT team_id FROM proctor_alerts WHERE id = ? AND contest_id = ?`, aid, cid).Scan(&teamID)
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`UPDATE proctor_alerts SET status = 'ACKNOWLEDGED', verdict_action = 'revoked', verdict_reason = ?, updated_at = ? WHERE id = ? AND contest_id = ?`, req.Reason, nowISO, aid, cid)
	if teamID != "" {
		_, _ = s.Store.DB.Exec(`UPDATE teams SET disqualified = 0, verdict_status = 'normal', verdict_reason = '' WHERE contest_id = ? AND id = ?`, cid, teamID)
	}
	s.auditFromReq(r, cid, "撤销违规裁定", "alert", aid, req.Reason, "high")
	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: cid,
		Topic:     "alerts",
		Payload:   map[string]interface{}{"id": aid, "status": "ACKNOWLEDGED", "team_id": teamID},
	})
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": aid, "status": "ACKNOWLEDGED"})
}

// handleTeamDossier returns everything about a single team/contestant for the 7-tab Team Dossier page (S2-09, 06 §4, F-DS-01~06).
func (s *Server) handleTeamDossier(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")

	var name, icpcID, orgID, dept, cls, coach, cstage, checkedAt, ojUser, photoURL, avatarURL, pway, vstatus, vreason string
	var isStar, isGirl, isFreshman, disq int
	err := s.Store.DB.QueryRow(`
		SELECT name, COALESCE(icpc_id,''), org_id, department_name, class_name, coach_name, checkin_stage, COALESCE(checked_in_at,''),
		       oj_username, photo_url, avatar_url, COALESCE(participation_way,'offline'),
		       COALESCE(verdict_status,'normal'), COALESCE(verdict_reason,''),
		       is_star, is_girl_team, is_freshman, disqualified
		FROM teams WHERE contest_id = ? AND id = ?
	`, cid, tid).Scan(&name, &icpcID, &orgID, &dept, &cls, &coach, &cstage, &checkedAt, &ojUser, &photoURL, &avatarURL, &pway, &vstatus, &vreason, &isStar, &isGirl, &isFreshman, &disq)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该参赛档案"})
		return
	}

	var orgName string
	_ = s.Store.DB.QueryRow(`SELECT name FROM organizations WHERE contest_id = ? AND id = ?`, cid, orgID).Scan(&orgName)
	if orgName == "" {
		orgName = dept
	}

	var seatID, seatCode, roomID, roomName string
	var posX, posY float64
	_ = s.Store.DB.QueryRow(`
		SELECT st.id, st.seat_code, st.room_id, COALESCE(r.name,''), st.pos_x, st.pos_y
		FROM seat_assignments sa
		JOIN seats st ON st.id = sa.seat_id
		LEFT JOIN rooms r ON r.id = st.room_id
		WHERE sa.contest_id = ? AND sa.team_id = ?
	`, cid, tid).Scan(&seatID, &seatCode, &roomID, &roomName, &posX, &posY)

	subj := s.resolveRequestSubject(r)
	if subj != nil && roomID != "" && !subj.AllowsRoom(roomID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有查看该机房队伍档案的权限"})
		return
	}

	// Members
	mRows, _ := s.Store.DB.Query(`SELECT id, student_no, name, gender, role FROM persons WHERE contest_id = ? AND team_id = ?`, cid, tid)
	var members []map[string]string
	if mRows != nil {
		for mRows.Next() {
			var mid, sno, mname, gen, mrole string
			if mRows.Scan(&mid, &sno, &mname, &gen, &mrole) == nil {
				members = append(members, map[string]string{"id": mid, "student_no": sno, "name": mname, "gender": gen, "role": mrole})
			}
		}
		mRows.Close()
	}

	// Scoreboard rank & problem matrix
	sb, _ := s.CDS.ComputeScoreboard(cid, true)
	var rank, numSolved, totalTime, teamCount int
	var probResults interface{}
	if rows, ok := sb["rows"].([]cds.ScoreboardRow); ok {
		teamCount = len(rows)
		for _, row := range rows {
			if row.TeamID == tid {
				rank = row.Rank
				if v, ok2 := row.Score["num_solved"].(int); ok2 {
					numSolved = v
				} else if vf, ok3 := row.Score["num_solved"].(float64); ok3 {
					numSolved = int(vf)
				}
				if v, ok2 := row.Score["total_time"].(int); ok2 {
					totalTime = v
				} else if vf, ok3 := row.Score["total_time"].(float64); ok3 {
					totalTime = int(vf)
				}
				probResults = row.Problems
				break
			}
		}
	}

	// Submissions list
	subRows, _ := s.Store.DB.Query(`
		SELECT s.id, s.problem_id, COALESCE(p.label, s.problem_id), s.language_id, s.submit_time, s.contest_time,
		       COALESCE(j.judgement_type_id,'PENDING'), s.client_ip
		FROM submissions s
		LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		LEFT JOIN problems p ON p.contest_id = s.contest_id AND p.id = s.problem_id
		WHERE s.contest_id = ? AND s.team_id = ?
		ORDER BY s.submit_time DESC
	`, cid, tid)
	var subs []map[string]interface{}
	if subRows != nil {
		for subRows.Next() {
			var sid, pid, plab, lang, stime, ctime, jtype, cip string
			if subRows.Scan(&sid, &pid, &plab, &lang, &stime, &ctime, &jtype, &cip) == nil {
				subs = append(subs, map[string]interface{}{
					"id": sid, "problem_id": pid, "problem_label": plab, "language": lang,
					"submit_time": stime, "contest_time": ctime, "result": jtype, "client_ip": cip,
				})
			}
		}
		subRows.Close()
	}

	// 题目定义（答题矩阵需要全部题目与气球颜色，含未提交的题）
	problems := []map[string]interface{}{}
	if pRows, err := s.Store.DB.Query(`SELECT id, label, name, rgb, color_name FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, cid); err == nil {
		for pRows.Next() {
			var pid, plab, pname, rgb, cname string
			if pRows.Scan(&pid, &plab, &pname, &rgb, &cname) == nil {
				problems = append(problems, map[string]interface{}{"id": pid, "label": plab, "name": pname, "rgb": rgb, "color_name": cname})
			}
		}
		pRows.Close()
	}

	// 裁判 / 监考标记
	notes := []map[string]interface{}{}
	if nRows, err := s.Store.DB.Query(`SELECT id, offset_sec, content, created_by, created_at FROM team_notes WHERE contest_id = ? AND team_id = ? ORDER BY created_at DESC`, cid, tid); err == nil {
		for nRows.Next() {
			var nid, content, by, at string
			var off int
			if nRows.Scan(&nid, &off, &content, &by, &at) == nil {
				notes = append(notes, map[string]interface{}{"id": nid, "offset_sec": off, "content": content, "created_by": by, "created_at": at})
			}
		}
		nRows.Close()
	}

	// Device & network info
	var deviceInfo map[string]interface{}
	commands := []map[string]interface{}{}
	if seatID != "" {
		var clid, dname, ip, fp, ver, status, teleRaw, lastSeen string
		if s.Store.DB.QueryRow(`
			SELECT client_id, name, ip_addr, machine_fp, version, status, COALESCE(telemetry_json,'{}'), last_seen_at
			FROM devices WHERE seat_id = ? LIMIT 1
		`, seatID).Scan(&clid, &dname, &ip, &fp, &ver, &status, &teleRaw, &lastSeen) == nil {
			var tele map[string]interface{}
			_ = json.Unmarshal([]byte(teleRaw), &tele)
			// 在线判定与机位墙一致：控制通道在线，或心跳在 15 秒内
			online := false
			for _, live := range s.CtrlHub.OnlineSnapshot() {
				if live.ClientID == clid {
					online = true
					break
				}
			}
			if !online && status == "online" {
				if ls, err := time.Parse(time.RFC3339, lastSeen); err == nil && s.NTP.Now().Sub(ls) <= 15*time.Second {
					online = true
				}
			}
			deviceInfo = map[string]interface{}{
				"online":       online,
				"client_id":    clid,
				"name":         dname,
				"ip_addr":      ip,
				"machine_fp":   fp,
				"version":      ver,
				"status":       status,
				"telemetry":    tele,
				"last_seen_at": lastSeen,
			}
			// 发往本机的指令（消息、锁屏等）及送达结果，用于“工单与沟通”
			if cRows, err := s.Store.DB.Query(`
				SELECT rc.id, rc.action, COALESCE(rc.payload_json,'{}'), rc.issued_by, cr.status, COALESCE(cr.message,''), rc.created_at
				FROM command_receipts cr JOIN remote_commands rc ON rc.id = cr.command_id
				WHERE cr.client_id = ? ORDER BY rc.created_at DESC LIMIT 40`, clid); err == nil {
				for cRows.Next() {
					var cmdID, act, payload, by, st, msg, at string
					if cRows.Scan(&cmdID, &act, &payload, &by, &st, &msg, &at) == nil {
						var p map[string]interface{}
						_ = json.Unmarshal([]byte(payload), &p)
						commands = append(commands, map[string]interface{}{
							"command_id": cmdID, "action": act, "params": p, "issued_by": by, "status": st, "message": msg, "created_at": at,
						})
					}
				}
				cRows.Close()
			}
		}
	}

	// Alerts
	alRows, _ := s.Store.DB.Query(`
		SELECT id, severity, alert_type, title, detail_json, screenshot_url, video_offset_sec, hit_count,
		       status, handled_by, COALESCE(triage_note,''), COALESCE(ignore_reason,''),
		       COALESCE(verdict_action,''), COALESCE(verdict_reason,''), created_at
		FROM proctor_alerts WHERE contest_id = ? AND (team_id = ? OR (seat_code != '' AND seat_code = ?))
		ORDER BY created_at DESC
	`, cid, tid, seatCode)
	var alerts []map[string]interface{}
	openHighCnt := 0
	if alRows != nil {
		for alRows.Next() {
			var aid, sev, atype, title, detRaw, shot, st, hby, tnote, ireason, vact, vreason, cat string
			var voff, hits int
			if alRows.Scan(&aid, &sev, &atype, &title, &detRaw, &shot, &voff, &hits, &st, &hby, &tnote, &ireason, &vact, &vreason, &cat) == nil {
				if st == "OPEN" && (sev == "CRITICAL" || sev == "HIGH") {
					openHighCnt++
				}
				var det map[string]interface{}
				_ = json.Unmarshal([]byte(detRaw), &det)
				alerts = append(alerts, map[string]interface{}{
					"id": aid, "severity": sev, "alert_type": atype, "title": title, "detail": det,
					"screenshot_url": shot, "video_offset_sec": voff, "hit_count": hits, "status": st,
					"handled_by": hby, "triage_note": tnote, "ignore_reason": ireason,
					"verdict_action": vact, "verdict_reason": vreason, "created_at": cat,
				})
			}
		}
		alRows.Close()
	}

	// Tickets
	tkRows, _ := s.Store.DB.Query(`
		SELECT id, category, message, status, assignee, COALESCE(accepted_at,''), COALESCE(resolved_at,''), COALESCE(resolution,''), created_at
		FROM floor_tickets WHERE contest_id = ? AND (team_id = ? OR (seat_code != '' AND seat_code = ?))
		ORDER BY created_at DESC
	`, cid, tid, seatCode)
	var tickets []map[string]interface{}
	if tkRows != nil {
		for tkRows.Next() {
			var tkid, cat, msg, st, asg, acc, resAt, resText, created string
			if tkRows.Scan(&tkid, &cat, &msg, &st, &asg, &acc, &resAt, &resText, &created) == nil {
				tickets = append(tickets, map[string]interface{}{
					"id": tkid, "category": cat, "message": msg, "status": st, "assignee": asg,
					"accepted_at": acc, "resolved_at": resAt, "resolution": resText, "created_at": created,
				})
			}
		}
		tkRows.Close()
	}

	// Audit / operation logs on this team
	opRows, _ := s.Store.DB.Query(`
		SELECT id, actor_name, actor_roles, action, detail, risk_level, created_at
		FROM audit_logs WHERE (contest_id = ? OR contest_id = '') AND (target_id = ? OR detail LIKE ?)
		ORDER BY created_at DESC LIMIT 60
	`, cid, tid, "%"+tid+"%")
	var ops []map[string]interface{}
	if opRows != nil {
		for opRows.Next() {
			var oid, aname, aroles, act, det, risk, cat string
			if opRows.Scan(&oid, &aname, &aroles, &act, &det, &risk, &cat) == nil {
				ops = append(ops, map[string]interface{}{
					"id": oid, "actor_name": aname, "actor_roles": aroles, "action": act,
					"detail": det, "risk_level": risk, "created_at": cat,
				})
			}
		}
		opRows.Close()
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"team": map[string]interface{}{
			"id":                tid,
			"name":              name,
			"icpc_id":           icpcID,
			"org_id":            orgID,
			"org_name":          orgName,
			"department_name":   dept,
			"class_name":        cls,
			"coach_name":        coach,
			"checkin_stage":     cstage,
			"checked_in_at":     checkedAt,
			"oj_username":       ojUser,
			"photo_url":         photoURL,
			"avatar_url":        avatarURL,
			"participation_way": pway,
			"is_star":           isStar == 1,
			"is_girl_team":      isGirl == 1,
			"is_freshman":       isFreshman == 1,
			"disqualified":      disq == 1,
			"verdict_status":    vstatus,
			"verdict_reason":    vreason,
			"open_high_alerts":  openHighCnt,
		},
		"seat": map[string]interface{}{
			"seat_id":   seatID,
			"seat_code": seatCode,
			"room_id":   roomID,
			"room_name": roomName,
			"pos_x":     posX,
			"pos_y":     posY,
		},
		"score": map[string]interface{}{
			"rank":       rank,
			"num_solved": numSolved,
			"total_time": totalTime,
			"problems":   probResults,
			"team_count": teamCount,
			"frozen":     s.CDS.IsContestFrozenForPublic(cid),
		},
		"problems":    problems,
		"members":     members,
		"submissions": subs,
		"device":      deviceInfo,
		"commands":    commands,
		"alerts":      alerts,
		"tickets":     tickets,
		"notes":       notes,
		"operations":  ops,
		"server_time": s.NTP.Now().Format(time.RFC3339),
	})
}

// handleTeamTimeline aggregates check-in, submissions, alerts, tickets, notes, and staff operations onto a unified timeline (S2-09, 06 §4.3).
func (s *Server) handleTeamTimeline(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")
	typeFilter := strings.TrimSpace(r.URL.Query().Get("type"))

	var startRaw, seatCode, seatRoom, checkedAt string
	_ = s.Store.DB.QueryRow(`SELECT start_time FROM contests WHERE id = ?`, cid).Scan(&startRaw)
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(checked_in_at,'') FROM teams WHERE contest_id = ? AND id = ?`, cid, tid).Scan(&checkedAt)
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(st.seat_code,''), COALESCE(st.room_id,'') FROM seat_assignments sa
		JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND sa.team_id = ?
	`, cid, tid).Scan(&seatCode, &seatRoom)
	if subj := s.resolveRequestSubject(r); subj != nil && seatRoom != "" && !subj.AllowsRoom(seatRoom) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有查看该机房队伍档案的权限"})
		return
	}

	startTime, hasStart := ParseContestTime(startRaw)
	calcOffset := func(iso string) int {
		if !hasStart || iso == "" {
			return 0
		}
		if t, err := time.Parse(time.RFC3339, iso); err == nil {
			return int(t.Sub(startTime).Seconds())
		}
		return 0
	}

	var events []map[string]interface{}
	addEv := func(kind, id, ts, tone, title, subtitle string, extra map[string]interface{}) {
		if typeFilter != "" && typeFilter != "all" && typeFilter != kind {
			return
		}
		item := map[string]interface{}{
			"id":         id,
			"kind":       kind,
			"time":       ts,
			"offset_sec": calcOffset(ts),
			"tone":       tone,
			"title":      title,
			"subtitle":   subtitle,
		}
		for k, v := range extra {
			item[k] = v
		}
		events = append(events, item)
	}

	if checkedAt != "" {
		addEv("checkin", "chk_"+tid, checkedAt, "info", "身份核验通过", "完成考前检录", nil)
	}

	// Submissions
	subRows, _ := s.Store.DB.Query(`
		SELECT s.id, s.submit_time, COALESCE(p.label, s.problem_id), s.language_id, COALESCE(j.judgement_type_id,'PENDING')
		FROM submissions s
		LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		LEFT JOIN problems p ON p.contest_id = s.contest_id AND p.id = s.problem_id
		WHERE s.contest_id = ? AND s.team_id = ?
	`, cid, tid)
	if subRows != nil {
		for subRows.Next() {
			var sid, stime, plab, lang, jtype string
			if subRows.Scan(&sid, &stime, &plab, &lang, &jtype) == nil {
				tone := "idle"
				resCN := "答案错误"
				if jtype == "AC" {
					tone = "ok"
					resCN = "通过"
				} else if jtype == "PENDING" || jtype == "" {
					tone = "info"
					resCN = "评测中"
				}
				addEv("submission", sid, stime, tone, fmt.Sprintf("提交 %s %s", plab, resCN), "语言: "+lang, map[string]interface{}{
					"problem_label": plab, "result": jtype,
				})
			}
		}
		subRows.Close()
	}

	// Alerts
	alRows, _ := s.Store.DB.Query(`
		SELECT id, severity, title, detail_json, screenshot_url, status, hit_count, created_at
		FROM proctor_alerts WHERE contest_id = ? AND (team_id = ? OR (seat_code != '' AND seat_code = ?))
	`, cid, tid, seatCode)
	if alRows != nil {
		for alRows.Next() {
			var aid, sev, title, det, shot, st, cat string
			var hits int
			if alRows.Scan(&aid, &sev, &title, &det, &shot, &st, &hits, &cat) == nil {
				tone := "warn"
				if sev == "CRITICAL" || sev == "HIGH" {
					tone = "danger"
				}
				addEv("alert", aid, cat, tone, title, fmt.Sprintf("命中 %d 次", hits), map[string]interface{}{
					"severity": sev, "status": st, "screenshot_url": shot, "detail_json": json.RawMessage(det),
				})
			}
		}
		alRows.Close()
	}

	// Tickets
	tkRows, _ := s.Store.DB.Query(`
		SELECT id, category, message, status, created_at FROM floor_tickets
		WHERE contest_id = ? AND (team_id = ? OR (seat_code != '' AND seat_code = ?))
	`, cid, tid, seatCode)
	if tkRows != nil {
		for tkRows.Next() {
			var tkid, cat, msg, st, created string
			if tkRows.Scan(&tkid, &cat, &msg, &st, &created) == nil {
				addEv("ticket", tkid, created, "warn", "求助工单 · "+msg, st, map[string]interface{}{"category": cat, "status": st})
			}
		}
		tkRows.Close()
	}

	// Referee timeline notes
	ntRows, _ := s.Store.DB.Query(`SELECT id, offset_sec, content, created_by, created_at FROM team_notes WHERE contest_id = ? AND team_id = ?`, cid, tid)
	if ntRows != nil {
		for ntRows.Next() {
			var nid, content, cby, cat string
			var off int
			if ntRows.Scan(&nid, &off, &content, &cby, &cat) == nil {
				addEv("note", nid, cat, "info", "裁判标记 · "+content, "记录人: "+cby, map[string]interface{}{"manual_offset_sec": off})
			}
		}
		ntRows.Close()
	}

	// Operations (audit logs)
	opRows, _ := s.Store.DB.Query(`
		SELECT id, actor_name, action, detail, created_at FROM audit_logs
		WHERE (contest_id = ? OR contest_id = '') AND target_id = ?
	`, cid, tid)
	if opRows != nil {
		for opRows.Next() {
			var oid, actor, act, det, cat string
			if opRows.Scan(&oid, &actor, &act, &det, &cat) == nil {
				addEv("operation", oid, cat, "info", act, actor+" · "+det, nil)
			}
		}
		opRows.Close()
	}

	sort.Slice(events, func(i, j int) bool {
		return fmt.Sprint(events[i]["time"]) > fmt.Sprint(events[j]["time"])
	})

	// Also attach recording windows for NVR timeline bar
	expKeep, expNormal := s.recordingExpiry(cid, true), s.recordingExpiry(cid, false) // 打开结果集前算好，避免同时占用两个连接
	recRows, _ := s.Store.DB.Query(`
		SELECT id, backfill_from, start_time, end_time, status, COALESCE(keep_forever,0) FROM video_recordings
		WHERE contest_id = ? AND team_id = ? ORDER BY backfill_from ASC
	`, cid, tid)
	var recWindows []map[string]interface{}
	if recRows != nil {
		for recRows.Next() {
			var rid, bf, st, et, status string
			var keep int
			if recRows.Scan(&rid, &bf, &st, &et, &status, &keep) == nil {
				from := bf
				if from == "" {
					from = st
				}
				recWindows = append(recWindows, map[string]interface{}{
					"id":              rid,
					"from_time":       from,
					"to_time":         et,
					"from_offset_sec": calcOffset(from),
					"to_offset_sec":   calcOffset(et),
					"status":          status,
					"keep_forever":    keep == 1,
					"expires_at":      map[bool]string{true: expKeep, false: expNormal}[keep == 1],
				})
			}
		}
		recRows.Close()
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id":        cid,
		"team_id":           tid,
		"events":            events,
		"recording_windows": recWindows,
	})
}

func (s *Server) handleAddTeamNote(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")
	var req struct {
		OffsetSec int    `json:"offset_sec"`
		Content   string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写标记备注内容"})
		return
	}
	subj := s.resolveRequestSubject(r)
	actor := "纪律裁判"
	if subj != nil {
		actor = subj.DisplayName
	}
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	nid := "note_" + hex.EncodeToString(b)
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`
		INSERT INTO team_notes (id, contest_id, team_id, offset_sec, content, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, nid, cid, tid, req.OffsetSec, req.Content, actor, nowISO)
	s.auditFromReq(r, cid, "添加档案标记", "team", tid, req.Content, "low")
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": nid, "created_at": nowISO})
}

// handleExportTeamDossierPDF exports a structured PDF report of a team's dossier, timeline, and verdict records (F-DS-07).
func (s *Server) handleExportTeamDossierPDF(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")
	var cname, tname, coach, vstatus, vreason string
	_ = s.Store.DB.QueryRow(`SELECT name FROM contests WHERE id = ?`, cid).Scan(&cname)
	if err := s.Store.DB.QueryRow(`SELECT name, coach_name, COALESCE(verdict_status,'normal'), COALESCE(verdict_reason,'') FROM teams WHERE contest_id = ? AND id = ?`, cid, tid).Scan(&tname, &coach, &vstatus, &vreason); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未找到参赛队伍"})
		return
	}

	pdf := gofpdf.New("P", "mm", "A4", "")
	fontName, _ := pdfutil.BindCJKFont(pdf)
	pdf.AddPage()
	pdf.SetFont(fontName, "", 16)
	pdf.CellFormat(190, 10, cname+" · 参赛行为与研判档案", "", 1, "L", false, 0, "")
	pdf.SetFont(fontName, "", 11)
	pdf.SetTextColor(71, 84, 103)
	pdf.CellFormat(190, 7, fmt.Sprintf("编号: %s    名称: %s    指导教练: %s", tid, tname, coach), "", 1, "L", false, 0, "")
	pdf.CellFormat(190, 7, fmt.Sprintf("资格状态: %s %s    导出时间: %s", vstatus, vreason, s.NTP.Now().Format("2006-01-02 15:04:05")), "", 1, "L", false, 0, "")
	pdf.Ln(4)

	pdf.SetTextColor(16, 24, 40)
	pdf.SetFont(fontName, "", 13)
	pdf.CellFormat(190, 8, "一、告警与裁定记录", "B", 1, "L", false, 0, "")
	pdf.SetFont(fontName, "", 10)
	alRows, _ := s.Store.DB.Query(`SELECT created_at, severity, title, status, COALESCE(verdict_action,''), COALESCE(verdict_reason,'') FROM proctor_alerts WHERE contest_id = ? AND team_id = ? ORDER BY created_at ASC`, cid, tid)
	alCount := 0
	if alRows != nil {
		for alRows.Next() {
			var cat, sev, title, st, vact, vrsn string
			if alRows.Scan(&cat, &sev, &title, &st, &vact, &vrsn) == nil {
				alCount++
				pdf.MultiCell(190, 6, fmt.Sprintf("[%s] (%s) %s — 状态: %s %s %s", cat, sev, title, st, vact, vrsn), "", "L", false)
			}
		}
		alRows.Close()
	}
	if alCount == 0 {
		pdf.CellFormat(190, 7, "本场无异常告警记录。", "", 1, "L", false, 0, "")
	}

	pdf.Ln(4)
	pdf.SetFont(fontName, "", 13)
	pdf.CellFormat(190, 8, "二、提交记录", "B", 1, "L", false, 0, "")
	pdf.SetFont(fontName, "", 10)
	sRows, _ := s.Store.DB.Query(`
		SELECT s.submit_time, s.problem_id, s.language_id, COALESCE(j.judgement_type_id,'PENDING')
		FROM submissions s LEFT JOIN judgements j ON j.contest_id=s.contest_id AND j.submission_id=s.id
		WHERE s.contest_id=? AND s.team_id=? ORDER BY s.submit_time ASC LIMIT 80
	`, cid, tid)
	if sRows != nil {
		for sRows.Next() {
			var stime, pid, lang, res string
			if sRows.Scan(&stime, &pid, &lang, &res) == nil {
				pdf.CellFormat(190, 6, fmt.Sprintf("%s    题目 %s    %s    %s", stime, pid, lang, res), "", 1, "L", false, 0, "")
			}
		}
		sRows.Close()
	}

	var buf bytes.Buffer
	_ = pdf.Output(&buf)
	s.auditFromReq(r, cid, "导出队伍档案 PDF", "team", tid, tname, "low")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="dossier-%s.pdf"`, tid))
	_, _ = w.Write(buf.Bytes())
}

var highDangerActions = map[string]bool{
	"REBOOT_OS":       true,
	"SHUTDOWN_OS":     true,
	"UNBIND_AND_LOCK": true,
	"REBOOT":          true,
	"SHUTDOWN":        true,
}

var deviceCommandPermissions = []string{"device.command.basic", "device.command.danger", "screen.control"}

func authorizeDeviceCommand(subj *storage.ResolvedSubject, contest, action string, target control.CommandTarget, org, team string) bool {
	if target.ContestID != "" && target.ContestID != contest {
		return false
	}
	allows := func(perm string) bool { return subj.AllowsTarget(perm, target.ContestID, target.RoomID, org, team) }
	switch action {
	case "SET_SCENE":
		return (target.ClientType == "screen" || target.ClientType == "command") && (allows("screen.control") || allows("device.command.basic"))
	case "SEND_MESSAGE", "SCREENSHOT", "LOCK_SCREEN", "UNLOCK_SCREEN", "TEMP_ALLOW_DOMAIN", "REFRESH_CONFIG", "RESTART_CLIENT", "FORCE_UPDATE":
		return allows("device.command.basic")
	default:
		return highDangerActions[action] && allows("device.command.danger")
	}
}

func (s *Server) commandTargets(w http.ResponseWriter, r *http.Request, subj *storage.ResolvedSubject, contest, action string, ids []string) ([]control.CommandTarget, bool) {
	seen := make(map[string]bool)
	var targets []control.CommandTarget
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		t := control.CommandTarget{ClientID: id}
		var org, team string
		err := s.Store.DB.QueryRowContext(r.Context(), `SELECT d.client_type,d.room_id,d.seat_id,d.contest_id,
            COALESCE(st.seat_code,''),COALESCE(t.org_id,''),COALESCE(t.id,'')
            FROM devices d LEFT JOIN seats st ON st.id=d.seat_id
            LEFT JOIN seat_assignments sa ON sa.seat_id=d.seat_id AND sa.contest_id=d.contest_id
            LEFT JOIN teams t ON t.id=sa.team_id AND t.contest_id=sa.contest_id
            WHERE d.client_id=?`, id).Scan(&t.ClientType, &t.RoomID, &t.SeatID, &t.ContestID, &t.SeatCode, &org, &team)
		if err != nil && err != sql.ErrNoRows {
			respondJSON(w, 500, map[string]string{"error": "读取目标设备失败"})
			return nil, false
		}
		if err == sql.ErrNoRows || !authorizeDeviceCommand(subj, contest, action, t, org, team) {
			respondJSON(w, 403, map[string]string{"error": "目标设备不存在或没有对该设备执行此指令的权限"})
			return nil, false
		}
		targets = append(targets, t)
	}
	return targets, true
}

func commandClientIDs(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// handleBatchDeviceCommands implements the visualized 3-step command dispatch & receipt tracking (S2-10, 05 §8, F-DV-02~08).
func (s *Server) handleBatchDeviceCommands(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContestID    string                 `json:"contest_id"`
		DeviceIDs    []string               `json:"device_ids"`
		RoomID       string                 `json:"room_id"`
		Action       string                 `json:"action"`
		Params       map[string]interface{} `json:"params"`
		QueueOffline bool                   `json:"queue_offline"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Action == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择要下发的指令"})
		return
	}

	ids := req.DeviceIDs
	if len(ids) == 0 && req.RoomID != "" {
		rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT client_id FROM devices WHERE room_id=? AND (contest_id=? OR contest_id='')`, req.RoomID, req.ContestID)
		if err == nil {
			ids, err = commandClientIDs(rows)
		}
		if err != nil {
			respondJSON(w, 500, map[string]string{"error": "读取机房设备失败"})
			return
		}
	}
	if len(ids) == 0 {
		respondJSON(w, 400, map[string]string{"error": "请先选择目标设备"})
		return
	}
	subj := s.resolveRequestSubject(r)
	if subj == nil {
		respondJSON(w, 401, map[string]string{"error": "请重新登录"})
		return
	}
	targets, ok := s.commandTargets(w, r, subj, req.ContestID, req.Action, ids)
	if !ok {
		return
	}
	cmdID, sent, queued, err := s.CtrlHub.DispatchBatchCommand(req.ContestID, targets, req.Action, req.Params, req.QueueOffline, subj.DisplayName)
	if err != nil {
		respondJSON(w, 500, map[string]string{"error": "保存指令失败"})
		return
	}
	if req.Action == "UNBIND_AND_LOCK" {
		// 解绑以服务器为准：清除设备的机位绑定（考试端随后清本地并锁定）。不清除时考试端重启或刷新后绑定会恢复
		for _, t := range targets {
			if t.ClientType == "exam" || t.ClientType == "" {
				_, _ = s.Store.DB.Exec(`UPDATE devices SET seat_id = '' WHERE client_id = ?`, t.ClientID)
			}
		}
	}
	isDanger := highDangerActions[req.Action]
	risk := "low"
	if isDanger {
		risk = "high"
	} else if len(targets) >= 5 || req.Action == "LOCK_SCREEN" {
		risk = "medium"
	}
	s.auditFromReq(r, req.ContestID, "下发设备指令: "+req.Action, "device_command", cmdID, fmt.Sprintf("共 %d 台（立即送达 %d，离线待发 %d）", len(targets), sent, queued), risk)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"command_id":   cmdID,
		"total":        len(targets),
		"online_sent":  sent,
		"queued_count": queued,
	})
}

func (s *Server) handleListDeviceCommands(w http.ResponseWriter, r *http.Request) {
	cid := strings.TrimSpace(r.URL.Query().Get("contest_id"))
	rows, _ := s.Store.DB.Query(`
		SELECT id, contest_id, scope_type, scope_target, action, payload_json, issued_by, ack_count, created_at
		FROM remote_commands WHERE (? = '' OR contest_id = ? OR contest_id = '')
		ORDER BY created_at DESC LIMIT 80
	`, cid, cid)
	var out []map[string]interface{}
	if rows != nil {
		for rows.Next() {
			var id, rcid, stype, starget, act, pay, iby, cat string
			var acks int
			if rows.Scan(&id, &rcid, &stype, &starget, &act, &pay, &iby, &acks, &cat) == nil {
				out = append(out, map[string]interface{}{
					"id": id, "contest_id": rcid, "scope_type": stype, "action": act,
					"payload": json.RawMessage(pay), "issued_by": iby, "ack_count": acks,
					"created_at": cat,
				})
			}
		}
		rows.Close()
	}
	// 结果集关闭后再统计回执，避免同时占用两个数据库连接
	for _, m := range out {
		var totalRc, okRc, failRc, waitRc int
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'EXECUTED' THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN status = 'FAILED' THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN status = 'WAITING_ONLINE' THEN 1 ELSE 0 END),0)
			FROM command_receipts WHERE command_id = ?`, m["id"]).Scan(&totalRc, &okRc, &failRc, &waitRc)
		m["total_count"], m["ok_count"], m["fail_count"], m["wait_count"] = totalRc, okRc, failRc, waitRc
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetCommandReceipts(w http.ResponseWriter, r *http.Request) {
	cmdID := r.PathValue("id")
	var act, iby, cat string
	if err := s.Store.DB.QueryRow(`SELECT action, issued_by, created_at FROM remote_commands WHERE id = ?`, cmdID).Scan(&act, &iby, &cat); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "指令记录不存在"})
		return
	}
	rows, _ := s.Store.DB.Query(`
		SELECT client_id, seat_code, room_id, status, message, updated_at, COALESCE(attachment,'')
		FROM command_receipts WHERE command_id = ? ORDER BY seat_code ASC, client_id ASC
	`, cmdID)
	var receipts []map[string]string
	if rows != nil {
		for rows.Next() {
			var clid, sc, rid, st, msg, uat, att string
			if rows.Scan(&clid, &sc, &rid, &st, &msg, &uat, &att) == nil {
				shot := ""
				if att != "" {
					shot = "/api/v1/devices/commands/" + cmdID + "/screenshots/" + clid
				}
				receipts = append(receipts, map[string]string{
					"client_id": clid, "seat_code": sc, "room_id": rid,
					"status": st, "message": msg, "updated_at": uat, "screenshot_url": shot,
				})
			}
		}
		rows.Close()
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"command_id": cmdID,
		"action":     act,
		"issued_by":  iby,
		"created_at": cat,
		"receipts":   receipts,
	})
}

func (s *Server) handleRetryCommandFailed(w http.ResponseWriter, r *http.Request) {
	cmdID := r.PathValue("id")
	var req struct {
		ClientID string `json:"client_id"` // empty = retry all FAILED
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		respondJSON(w, 400, map[string]string{"error": "重试参数无效"})
		return
	}

	var rcid, act, payRaw string
	if err := s.Store.DB.QueryRow(`SELECT contest_id, action, payload_json FROM remote_commands WHERE id = ? AND scope_type='BATCH'`, cmdID).Scan(&rcid, &act, &payRaw); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "指令不存在"})
		return
	}
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT client_id FROM command_receipts WHERE command_id=? AND status='FAILED' AND (?='' OR client_id=?)`, cmdID, req.ClientID, req.ClientID)
	var ids []string
	if err == nil {
		ids, err = commandClientIDs(rows)
	}
	if err != nil {
		respondJSON(w, 500, map[string]string{"error": "读取重试目标失败"})
		return
	}
	if len(ids) == 0 && req.ClientID != "" {
		respondJSON(w, 409, map[string]string{"error": "该设备没有可重试的失败回执"})
		return
	}
	targets, ok := s.commandTargets(w, r, s.resolveRequestSubject(r), rcid, act, ids)
	if !ok {
		return
	}
	retried, sent, err := s.CtrlHub.RetryBatchCommand(cmdID, act, json.RawMessage(payRaw), targets)
	if err != nil {
		respondJSON(w, 500, map[string]string{"error": "更新重试回执失败"})
		return
	}
	if retried > 0 {
		risk := "low"
		if highDangerActions[act] {
			risk = "high"
		}
		s.auditFromReq(r, rcid, "重试设备指令: "+act, "device_command", cmdID, fmt.Sprintf("共 %d 台", retried), risk)
	}
	respondJSON(w, 200, map[string]interface{}{"retried_targets": retried, "sent_online": sent})
}

// ticketInScope 校验工单属于该赛事，且（工作人员）在其机房范围内。
func (s *Server) ticketInScope(w http.ResponseWriter, r *http.Request, cid, tid string) bool {
	var roomID string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(room_id,'') FROM floor_tickets WHERE id = ? AND contest_id = ?`, tid, cid).Scan(&roomID); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "工单不存在"})
		return false
	}
	if subj := s.resolveRequestSubject(r); subj != nil && roomID != "" && !subj.AllowsRoom(roomID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的操作权限"})
		return false
	}
	return true
}

// Helpdesk enhancements: accept, transfer, cancel, messages (S2-12, 05 §4, F-TK-01, F-CL-04).
func (s *Server) handleAcceptTicket(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("id")
	subj := s.resolveRequestSubject(r)
	actor := "监考员"
	if subj != nil {
		actor = subj.DisplayName
	}
	if !s.ticketInScope(w, r, cid, tid) {
		return
	}
	nowISO := s.NTP.Now().Format(time.RFC3339)
	res, err := s.Store.DB.Exec(`UPDATE floor_tickets SET status = 'CLAIMED', assignee = ?, accepted_at = ? WHERE id = ? AND contest_id = ? AND status = 'OPEN'`, actor, nowISO, tid, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "接单失败"})
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var cur string
		_ = s.Store.DB.QueryRow(`SELECT assignee FROM floor_tickets WHERE id = ?`, tid).Scan(&cur)
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该工单已被 " + cur + " 接单或已处理"})
		return
	}
	var devID string
	_ = s.Store.DB.QueryRow(`SELECT device_id FROM floor_tickets WHERE id = ?`, tid).Scan(&devID)
	if devID != "" {
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: devID}, "TICKET_UPDATE", map[string]string{
			"ticket_id": tid, "status": "CLAIMED", "assignee": actor, "message": "监考老师正在赶来",
		}, actor)
	}
	s.auditFromReq(r, cid, "接单处理求助", "ticket", tid, actor, "low")
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "tickets", Payload: map[string]string{"id": tid, "status": "CLAIMED", "assignee": actor}})
	respondJSON(w, http.StatusOK, map[string]string{"id": tid, "status": "CLAIMED", "assignee": actor})
}

// handleReleaseTicket 撤销接单：仅当工单仍是「已接单」且接单人是本人时退回待处理（总览「接单」提示的撤销按钮）。
func (s *Server) handleReleaseTicket(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("id")
	subj := s.resolveRequestSubject(r)
	actor := "监考员"
	if subj != nil {
		actor = subj.DisplayName
	}
	res, err := s.Store.DB.Exec(`UPDATE floor_tickets SET status = 'OPEN', assignee = '', accepted_at = ''
		WHERE id = ? AND contest_id = ? AND status = 'CLAIMED' AND assignee = ?`, tid, cid, actor)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "撤销失败"})
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "工单状态已变化，无法撤销接单"})
		return
	}
	var devID string
	_ = s.Store.DB.QueryRow(`SELECT device_id FROM floor_tickets WHERE id = ?`, tid).Scan(&devID)
	if devID != "" {
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: devID}, "TICKET_UPDATE", map[string]string{
			"ticket_id": tid, "status": "OPEN", "assignee": "", "message": "正在为你重新安排监考老师",
		}, actor)
	}
	s.auditFromReq(r, cid, "撤销接单", "ticket", tid, actor, "low")
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "tickets", Payload: map[string]string{"id": tid, "status": "OPEN"}})
	respondJSON(w, http.StatusOK, map[string]string{"id": tid, "status": "OPEN"})
}

func (s *Server) handleTransferTicket(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("id")
	var req struct {
		Assignee string `json:"assignee"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Assignee) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择转派对象"})
		return
	}
	if !s.ticketInScope(w, r, cid, tid) {
		return
	}
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`UPDATE floor_tickets SET status = 'CLAIMED', assignee = ?, accepted_at = CASE WHEN COALESCE(accepted_at,'') = '' THEN ? ELSE accepted_at END WHERE id = ? AND contest_id = ?`, req.Assignee, nowISO, tid, cid)
	var devID string
	_ = s.Store.DB.QueryRow(`SELECT device_id FROM floor_tickets WHERE id = ?`, tid).Scan(&devID)
	if devID != "" {
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: devID}, "TICKET_UPDATE", map[string]string{
			"ticket_id": tid, "status": "CLAIMED", "assignee": req.Assignee, "message": "已转交 " + req.Assignee + " 处理",
		}, req.Assignee)
	}
	s.auditFromReq(r, cid, "转派求助工单", "ticket", tid, "转派给 "+req.Assignee, "low")
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "tickets", Payload: map[string]string{"id": tid, "status": "CLAIMED", "assignee": req.Assignee}})
	respondJSON(w, http.StatusOK, map[string]string{"id": tid, "assignee": req.Assignee})
}

// handleCancelTicketByStudent 选手在考试端取消自己的求助。
// 此前没有任何鉴权，任何人都能关闭任意工单；现在只允许：提交该工单的考试机（凭设备凭据），或有 ticket.handle 的工作人员。
func (s *Server) handleCancelTicketByStudent(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("id")
	var devID, status string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(device_id,''), status FROM floor_tickets WHERE id = ? AND contest_id = ?`, tid, cid).Scan(&devID, &status); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "求助不存在"})
		return
	}
	allowed := false
	if subj := s.resolveRequestSubject(r); subj != nil && subj.HasPerm("ticket.handle") {
		allowed = true
	} else if cl := strings.TrimSpace(r.URL.Query().Get("client_id")); cl != "" && cl == devID && s.deviceInContest(r, cl, cid) {
		allowed = true
	}
	if !allowed {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "只能取消本机提交的求助"})
		return
	}
	if status == "RESOLVED" {
		respondJSON(w, http.StatusOK, map[string]string{"id": tid, "status": "RESOLVED"})
		return
	}
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`UPDATE floor_tickets SET status = 'RESOLVED', resolution = '选手主动取消呼叫', resolved_at = ? WHERE id = ? AND contest_id = ?`, nowISO, tid, cid)
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "tickets", Payload: map[string]string{"id": tid, "status": "RESOLVED"}})
	respondJSON(w, http.StatusOK, map[string]string{"id": tid, "status": "RESOLVED"})
}

func (s *Server) handleTicketMessages(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("id")
	if !s.ticketInScope(w, r, cid, tid) {
		return
	}
	if r.Method == http.MethodGet {
		rows, _ := s.Store.DB.Query(`SELECT id, sender_role, sender_name, content, created_at FROM ticket_messages WHERE ticket_id = ? ORDER BY created_at ASC`, tid)
		var msgs []map[string]string
		if rows != nil {
			for rows.Next() {
				var mid, srole, sname, cont, cat string
				if rows.Scan(&mid, &srole, &sname, &cont, &cat) == nil {
					msgs = append(msgs, map[string]string{"id": mid, "sender_role": srole, "sender_name": sname, "content": cont, "created_at": cat})
				}
			}
			rows.Close()
		}
		respondJSON(w, http.StatusOK, msgs)
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "消息内容不能为空"})
		return
	}
	subj := s.resolveRequestSubject(r)
	srole := "contestant"
	sname := "选手"
	if subj != nil {
		srole = "staff"
		sname = subj.DisplayName
	}
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	mid := "tmsg_" + hex.EncodeToString(b)
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`INSERT INTO ticket_messages (id, ticket_id, contest_id, sender_role, sender_name, content, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		mid, tid, cid, srole, sname, req.Content, nowISO)

	if srole == "staff" {
		var devID string
		_ = s.Store.DB.QueryRow(`SELECT device_id FROM floor_tickets WHERE id = ?`, tid).Scan(&devID)
		if devID != "" {
			s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: devID}, "STAFF_MESSAGE", map[string]string{
				"ticket_id": tid, "title": "监考回复", "content": req.Content,
			}, sname)
		}
	}
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "tickets", Payload: map[string]string{"id": tid, "message_id": mid, "sender_role": srole}})
	respondJSON(w, http.StatusOK, map[string]string{"id": mid, "created_at": nowISO})
}

// Broadcast ack & receipt stats (S2-13, F-BC-01, F-CL-05).
