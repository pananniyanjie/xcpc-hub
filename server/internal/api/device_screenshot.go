package api

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// 设备截屏（B-01 “截取屏幕”指令）：考试机执行指令后把截图上传到服务器，指令回执里可以查看。

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// handleUploadScreenshot POST /api/v1/media/screenshot/{cid}/{clientId}?command_id=（设备凭据）
func (s *Server) handleUploadScreenshot(w http.ResponseWriter, r *http.Request) {
	cid := safeSegment(r.PathValue("cid"))
	clientID := safeSegment(r.PathValue("clientId"))
	cmdID := safeSegment(r.URL.Query().Get("command_id"))
	if cid == "" || clientID == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "参数无效"})
		return
	}
	if !s.deviceInContest(r, clientID, cid) {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "设备凭据无效"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 12<<20))
	if err != nil || !bytes.HasPrefix(body, pngMagic) {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "只接受 PNG 截图"})
		return
	}
	name := time.Now().Format("20060102-150405") + ".png"
	if cmdID != "" {
		name = cmdID + ".png"
	}
	dir := filepath.Join(s.Cfg.DataDir, "screenshots", cid, clientID)
	_ = os.MkdirAll(dir, 0755)
	if err := os.WriteFile(filepath.Join(dir, name), body, 0644); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if cmdID != "" {
		_, _ = s.Store.DB.Exec(`UPDATE command_receipts SET attachment = ? WHERE command_id = ? AND client_id = ?`, filepath.ToSlash(filepath.Join(cid, clientID, name)), cmdID, clientID)
	}
	respondJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleGetCommandScreenshot GET /api/v1/devices/commands/{id}/screenshots/{clientId}
func (s *Server) handleGetCommandScreenshot(w http.ResponseWriter, r *http.Request) {
	var rel, room string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(attachment,''), room_id FROM command_receipts WHERE command_id = ? AND client_id = ?`, r.PathValue("id"), r.PathValue("clientId")).Scan(&rel, &room); err != nil || rel == "" {
		http.NotFound(w, r)
		return
	}
	if subj := s.resolveRequestSubject(r); subj != nil && room != "" && !subj.AllowsRoom(room) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的访问权限"})
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, filepath.Join(s.Cfg.DataDir, "screenshots", filepath.FromSlash(rel)))
}
