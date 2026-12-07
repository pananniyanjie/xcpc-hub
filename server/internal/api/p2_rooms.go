package api

import (
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"xcpc-hub/server/internal/control"
)

// 原型 console-rooms.html：机房列表显示机位数、在线数、本赛事排座情况。

// roomCounts 返回机房的机位统计；cid 非空时额外返回本赛事已排座数量。
func (s *Server) roomCounts(rid, cid string) map[string]int {
	out := map[string]int{}
	var total, spare, disabled, broken, online int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN status='spare' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='disabled' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='broken' THEN 1 ELSE 0 END),0)
		FROM seats WHERE room_id = ?`, rid).Scan(&total, &spare, &disabled, &broken)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(DISTINCT d.seat_id) FROM devices d JOIN seats st ON st.id = d.seat_id WHERE st.room_id = ? AND d.status = 'online'`, rid).Scan(&online)
	out["seat_count"], out["spare_count"], out["disabled_count"], out["broken_count"], out["online_count"] = total, spare, disabled, broken, online
	if cid != "" {
		var assigned int
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND st.room_id = ?`, cid, rid).Scan(&assigned)
		out["assigned_count"] = assigned
	}
	return out
}

// handleDeleteRoom DELETE /api/v1/rooms/{rid} —— 删除机房：同时解除机房内的排座与设备绑定，再删除机位。
func (s *Server) handleDeleteRoom(w http.ResponseWriter, r *http.Request) {
	rid := r.PathValue("rid")
	if !s.authorizeRoomVector(w, r, "room.edit", rid) {
		return
	}
	var name string
	if s.Store.DB.QueryRow(`SELECT name FROM rooms WHERE id = ?`, rid).Scan(&name) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "机房不存在"})
		return
	}
	tx, err := s.Store.DB.Begin()
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "删除失败"})
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM seat_assignments WHERE seat_id IN (SELECT id FROM seats WHERE room_id = ?)`, rid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "解除排座失败"})
		return
	}
	unseated, _ := res.RowsAffected()
	res, err = tx.Exec(`UPDATE devices SET room_id = '', seat_id = '' WHERE room_id = ? OR seat_id IN (SELECT id FROM seats WHERE room_id = ?)`, rid, rid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "解除设备绑定失败"})
		return
	}
	unbound, _ := res.RowsAffected()
	if _, err := tx.Exec(`DELETE FROM seats WHERE room_id = ?`, rid); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "删除机位失败"})
		return
	}
	if _, err := tx.Exec(`DELETE FROM rooms WHERE id = ?`, rid); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "删除机房失败"})
		return
	}
	if err := tx.Commit(); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "删除失败"})
		return
	}
	s.auditFromReq(r, r.URL.Query().Get("contest_id"), "删除机房", "room", rid,
		fmt.Sprintf("%s（解除排座 %d 个、设备绑定 %d 台）", name, unseated, unbound), "high")
	respondJSON(w, http.StatusOK, map[string]any{"deleted": true, "unseated": unseated, "unbound_devices": unbound})
}

// handleUploadRoomImage POST /api/v1/rooms/{rid}/images (multipart: file) —— 平面图图片元素（标识、指示牌、照片等）。
func (s *Server) handleUploadRoomImage(w http.ResponseWriter, r *http.Request) {
	rid := r.PathValue("rid")
	if !s.authorizeRoomVector(w, r, "room.edit", rid) {
		return
	}
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "图片过大或格式不正确（上限 10 MB）"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择图片"})
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "仅支持 PNG、JPG、WEBP 图片"})
		return
	}
	dir := filepath.Join(s.Cfg.DataDir, "assets", "rooms", safeSegment(rid))
	if err := os.MkdirAll(dir, 0755); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		return
	}
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	name := "img_" + hex.EncodeToString(buf) + ext
	out, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		return
	}
	_, err = io.Copy(out, file)
	out.Close()
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"url": "/assets/rooms/" + safeSegment(rid) + "/" + name})
}

// handleSetRoomEnabled PUT /api/v1/rooms/{rid}/enabled —— 启用/停用机房（停用后不参与排座、登记、寻座与大屏展示）。
func (s *Server) handleSetRoomEnabled(w http.ResponseWriter, r *http.Request) {
	rid := r.PathValue("rid")
	if !s.authorizeRoomVector(w, r, "room.edit", rid) {
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	var name string
	if s.Store.DB.QueryRow(`SELECT name FROM rooms WHERE id = ?`, rid).Scan(&name) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "机房不存在"})
		return
	}
	en := 0
	if req.Enabled {
		en = 1
	}
	if _, err := s.Store.DB.Exec(`UPDATE rooms SET enabled = ? WHERE id = ?`, en, rid); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新机房状态失败"})
		return
	}
	verb := "停用机房"
	if req.Enabled {
		verb = "启用机房"
	}
	s.auditFromReq(r, r.URL.Query().Get("contest_id"), verb, "room", rid, name, "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": rid, "enabled": req.Enabled})
}

type seatBindingRow struct {
	RoomID   string `json:"room_id"`
	RoomName string `json:"room_name"`
	SeatID   string `json:"seat_id"`
	SeatCode string `json:"seat_code"`
	Status   string `json:"status"`
	BoundIP  string `json:"bound_ip"`
	BoundMAC string `json:"bound_mac"`
	DeviceID string `json:"device_id"`
}

// handleExportRoomBindings GET /api/v1/rooms/{rid}/bindings?format=csv|json&contest_id=
func (s *Server) handleExportRoomBindings(w http.ResponseWriter, r *http.Request) {
	rid := r.PathValue("rid")
	if rid != "all" && !s.authorizeRoomVector(w, r, "room.view", rid) {
		return
	}
	q := `
		SELECT st.room_id, rm.name, st.id, st.seat_code, st.status, COALESCE(st.bound_ip,''), COALESCE(st.bound_mac,''),
		       COALESCE((SELECT d.client_id FROM devices d WHERE d.seat_id = st.id AND d.client_type = 'exam' ORDER BY d.last_seen_at DESC LIMIT 1), '')
		FROM seats st
		JOIN rooms rm ON rm.id = st.room_id
		WHERE (? = 'all' OR st.room_id = ?)
		ORDER BY st.room_id, st.row_idx, st.col_idx, st.seat_code
	`
	rows, err := s.Store.DB.Query(q, rid, rid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取绑定关系失败"})
		return
	}
	defer rows.Close()
	list := []seatBindingRow{}
	for rows.Next() {
		var row seatBindingRow
		if rows.Scan(&row.RoomID, &row.RoomName, &row.SeatID, &row.SeatCode, &row.Status, &row.BoundIP, &row.BoundMAC, &row.DeviceID) == nil {
			list = append(list, row)
		}
	}
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"seat-ip-bindings-%s.csv\"", safeSegment(rid)))
		_, _ = w.Write([]byte("\xEF\xBB\xBF"))
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"room_id", "room_name", "seat_code", "bound_ip", "bound_mac", "device_id", "status"})
		for _, it := range list {
			_ = cw.Write([]string{it.RoomID, it.RoomName, it.SeatCode, it.BoundIP, it.BoundMAC, it.DeviceID, it.Status})
		}
		cw.Flush()
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"room_id": rid, "items": list})
}

// handleImportRoomBindings POST /api/v1/rooms/{rid}/bindings?contest_id=
func (s *Server) handleImportRoomBindings(w http.ResponseWriter, r *http.Request) {
	rid := r.PathValue("rid")
	if rid != "all" && !s.authorizeRoomVector(w, r, "room.edit", rid) {
		return
	}
	cid := strings.TrimSpace(r.URL.Query().Get("contest_id"))
	var req struct {
		Items []struct {
			SeatCode string `json:"seat_code"`
			BoundIP  string `json:"bound_ip"`
			BoundMAC string `json:"bound_mac"`
			DeviceID string `json:"device_id"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "绑定数据格式不正确"})
		return
	}
	updated := 0
	skipped := 0
	notified := 0
	for _, it := range req.Items {
		code := strings.TrimSpace(it.SeatCode)
		ip := strings.TrimSpace(it.BoundIP)
		mac := strings.ToLower(strings.TrimSpace(it.BoundMAC))
		devID := strings.TrimSpace(it.DeviceID)
		if code == "" {
			skipped++
			continue
		}
		if ip != "" && net.ParseIP(ip) == nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("机位 %s 的 IP 地址 %s 格式无效", code, ip)})
			return
		}
		var seatID, seatRoomID string
		err := s.Store.DB.QueryRow(`SELECT id, room_id FROM seats WHERE seat_code = ? AND (? = 'all' OR room_id = ?)`, code, rid, rid).Scan(&seatID, &seatRoomID)
		if err != nil || seatID == "" {
			skipped++
			continue
		}
		_, _ = s.Store.DB.Exec(`UPDATE seats SET bound_ip = ?, bound_mac = CASE WHEN ? != '' THEN ? ELSE bound_mac END WHERE id = ?`, ip, mac, mac, seatID)
		// Match online/existing exam device by explicit device_id or IP
		if devID == "" && ip != "" {
			_ = s.Store.DB.QueryRow(`SELECT client_id FROM devices WHERE client_type = 'exam' AND ip_addr = ? ORDER BY last_seen_at DESC LIMIT 1`, ip).Scan(&devID)
		}
		if devID != "" {
			_, _ = s.Store.DB.Exec(`UPDATE devices SET seat_id = '' WHERE seat_id = ? AND client_id != ?`, seatID, devID)
			_, _ = s.Store.DB.Exec(`UPDATE devices SET seat_id = ?, room_id = ? WHERE client_id = ?`, seatID, seatRoomID, devID)
			if cid != "" {
				_, _ = s.Store.DB.Exec(`UPDATE seat_assignments SET device_id = ? WHERE contest_id = ? AND seat_id = ?`, devID, cid, seatID)
			}
			if s.CtrlHub != nil && cid != "" {
				_, n := s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: devID}, "RELOAD_BOOTSTRAP", map[string]string{"seat_id": seatID}, s.actorName(r))
				notified += n
			}
		}
		updated++
	}
	s.auditFromReq(r, cid, "导入机位IP绑定关系", "room", rid, fmt.Sprintf("更新 %d 个机位，跳过 %d 个", updated, skipped), "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{"updated": updated, "skipped": skipped, "notified_devices": notified})
}

// handleSyncSpareSeats POST /api/v1/contests/{cid}/seats/sync-spares —— 将排座页设置的每机房备用机数同步写回机房机位 status='spare'。
func (s *Server) handleSyncSpareSeats(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		RoomIDs      []string `json:"room_ids"`
		SparePerRoom int      `json:"spare_per_room"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.SparePerRoom < 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "备用机数量无效"})
		return
	}
	targetRooms := req.RoomIDs
	if len(targetRooms) == 0 {
		rows, err := s.Store.DB.Query(`SELECT id FROM rooms WHERE COALESCE(enabled, 1) = 1`)
		if err == nil {
			for rows.Next() {
				var rid string
				if rows.Scan(&rid) == nil {
					targetRooms = append(targetRooms, rid)
				}
			}
			rows.Close()
		}
	}
	changed := 0
	for _, rid := range targetRooms {
		type sItem struct {
			id       string
			status   string
			assigned bool
		}
		rows, err := s.Store.DB.Query(`
			SELECT st.id, st.status, EXISTS(SELECT 1 FROM seat_assignments sa WHERE sa.contest_id = ? AND sa.seat_id = st.id)
			FROM seats st
			WHERE st.room_id = ? AND st.status IN ('normal', 'spare')
			ORDER BY st.row_idx ASC, st.col_idx ASC, st.seat_code ASC
		`, cid, rid)
		if err != nil {
			continue
		}
		var list []sItem
		curSpare := 0
		for rows.Next() {
			var it sItem
			var asg int
			if rows.Scan(&it.id, &it.status, &asg) == nil {
				it.assigned = asg == 1
				if it.status == "spare" {
					curSpare++
				}
				list = append(list, it)
			}
		}
		rows.Close()

		if curSpare < req.SparePerRoom {
			need := req.SparePerRoom - curSpare
			for i := len(list) - 1; i >= 0 && need > 0; i-- {
				if list[i].status == "normal" && !list[i].assigned {
					_, _ = s.Store.DB.Exec(`UPDATE seats SET status = 'spare' WHERE id = ?`, list[i].id)
					need--
					changed++
				}
			}
		} else if curSpare > req.SparePerRoom {
			release := curSpare - req.SparePerRoom
			for i := 0; i < len(list) && release > 0; i++ {
				if list[i].status == "spare" {
					_, _ = s.Store.DB.Exec(`UPDATE seats SET status = 'normal' WHERE id = ?`, list[i].id)
					release--
					changed++
				}
			}
		}
	}
	s.auditFromReq(r, cid, "同步备用机设置", "seat", cid, fmt.Sprintf("每机房保留 %d 台备用机（变更 %d 台）", req.SparePerRoom, changed), "low")
	respondJSON(w, http.StatusOK, map[string]interface{}{"spare_per_room": req.SparePerRoom, "changed": changed})
}

// handleListUnassignedTeams GET /api/v1/contests/{cid}/seats/unassigned
func (s *Server) handleListUnassignedTeams(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := s.Store.DB.Query(`
		SELECT t.id, t.name, COALESCE(o.name, t.department_name, ''), COALESCE(t.class_name, ''), COALESCE(t.is_star, 0)
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE t.contest_id = ?
		  AND COALESCE(t.participation_way, 'offline') = 'offline'
		  AND NOT EXISTS (SELECT 1 FROM seat_assignments sa WHERE sa.contest_id = ? AND sa.team_id = t.id)
		ORDER BY t.id ASC
	`, cid, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取未排座名单失败"})
		return
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, name, org, cls string
		var star int
		if rows.Scan(&id, &name, &org, &cls, &star) == nil {
			out = append(out, map[string]interface{}{
				"team_id":      id,
				"team_name":    name,
				"organization": org,
				"class_name":   cls,
				"is_star":      star == 1,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

// handleManualSeatAction POST /api/v1/contests/{cid}/seats/manual —— 管理后台手动给单个选手/队伍排座、换座、互换、移出机位或切换备用机。
func (s *Server) handleManualSeatAction(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Action string `json:"action"` // assign | swap | unassign | set_status
		TeamID string `json:"team_id"`
		SeatID string `json:"seat_id"`
		SeatA  string `json:"seat_a"`
		SeatB  string `json:"seat_b"`
		Status string `json:"status"` // normal | spare
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	actor := s.actorName(r)

	notifySeatDevice := func(seatID string) {
		if seatID == "" || s.CtrlHub == nil {
			return
		}
		var devID string
		_ = s.Store.DB.QueryRow(`SELECT client_id FROM devices WHERE seat_id = ? AND client_type = 'exam' ORDER BY last_seen_at DESC LIMIT 1`, seatID).Scan(&devID)
		if devID != "" {
			s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: devID}, "RELOAD_BOOTSTRAP", map[string]string{"seat_id": seatID}, actor)
		}
	}

	switch act {
	case "assign":
		tid := strings.TrimSpace(req.TeamID)
		sid := strings.TrimSpace(req.SeatID)
		if tid == "" || sid == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择参赛者和目标机位"})
			return
		}
		var stStatus string
		if s.Store.DB.QueryRow(`SELECT status FROM seats WHERE id = ?`, sid).Scan(&stStatus) != nil {
			respondJSON(w, http.StatusNotFound, map[string]string{"error": "机位不存在"})
			return
		}
		if stStatus == "broken" || stStatus == "disabled" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "故障或停用机位不可分配"})
			return
		}
		var devID string
		_ = s.Store.DB.QueryRow(`SELECT client_id FROM devices WHERE seat_id = ? AND client_type = 'exam' ORDER BY last_seen_at DESC LIMIT 1`, sid).Scan(&devID)
		if err := s.RoomSvc.HotSwapSeat(cid, tid, sid, devID); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		notifySeatDevice(sid)
		s.auditFromReq(r, cid, "手动分配机位", "seat", sid, fmt.Sprintf("队伍 %s -> %s", tid, sid), "medium")
		respondJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "action": "assign"})

	case "swap":
		sa := strings.TrimSpace(req.SeatA)
		sb := strings.TrimSpace(req.SeatB)
		if sa == "" || sb == "" || sa == sb {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择两个不同的机位"})
			return
		}
		var ta, da, tb, db string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(team_id,''), COALESCE(device_id,'') FROM seat_assignments WHERE contest_id = ? AND seat_id = ?`, cid, sa).Scan(&ta, &da)
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(team_id,''), COALESCE(device_id,'') FROM seat_assignments WHERE contest_id = ? AND seat_id = ?`, cid, sb).Scan(&tb, &db)
		if ta == "" && tb == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "两个机位均为空，无需互换"})
			return
		}
		now := time.Now().Format(time.RFC3339)
		tx, err := s.Store.DB.Begin()
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "互换失败"})
			return
		}
		defer tx.Rollback()
		_, _ = tx.Exec(`DELETE FROM seat_assignments WHERE contest_id = ? AND seat_id IN (?, ?)`, cid, sa, sb)
		if ta != "" {
			_, err = tx.Exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at) VALUES (?, ?, ?, ?, ?)`, cid, sb, ta, db, now)
			if err != nil {
				respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "互换失败"})
				return
			}
		}
		if tb != "" {
			_, err = tx.Exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at) VALUES (?, ?, ?, ?, ?)`, cid, sa, tb, da, now)
			if err != nil {
				respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "互换失败"})
				return
			}
		}
		if err := tx.Commit(); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "互换失败"})
			return
		}
		notifySeatDevice(sa)
		notifySeatDevice(sb)
		s.auditFromReq(r, cid, "手动互换机位", "seat", sa, fmt.Sprintf("%s <-> %s", sa, sb), "medium")
		respondJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "action": "swap"})

	case "unassign":
		sid := strings.TrimSpace(req.SeatID)
		tid := strings.TrimSpace(req.TeamID)
		if sid == "" && tid != "" {
			_ = s.Store.DB.QueryRow(`SELECT seat_id FROM seat_assignments WHERE contest_id = ? AND team_id = ?`, cid, tid).Scan(&sid)
		}
		if sid == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请指定要清空的机位"})
			return
		}
		_, _ = s.Store.DB.Exec(`DELETE FROM seat_assignments WHERE contest_id = ? AND seat_id = ?`, cid, sid)
		notifySeatDevice(sid)
		s.auditFromReq(r, cid, "手动移出机位", "seat", sid, "取消排座", "medium")
		respondJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "action": "unassign"})

	case "set_status":
		sid := strings.TrimSpace(req.SeatID)
		st := strings.ToLower(strings.TrimSpace(req.Status))
		if sid == "" || (st != "normal" && st != "spare") {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "状态参数无效"})
			return
		}
		var occupied int
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seat_assignments WHERE contest_id = ? AND seat_id = ?`, cid, sid).Scan(&occupied)
		if occupied > 0 && st == "spare" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "该机位已分配队伍，请先移出机位再设为备用机"})
			return
		}
		_, _ = s.Store.DB.Exec(`UPDATE seats SET status = ? WHERE id = ?`, st, sid)
		s.auditFromReq(r, cid, "切换备用机状态", "seat", sid, st, "low")
		respondJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "action": "set_status", "status": st})

	default:
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "不支持的手动排座操作"})
	}
}
