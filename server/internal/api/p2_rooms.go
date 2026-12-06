package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
