package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
)

const maintenancePinSalt = "xcpc-maint-pin-v1:"

// HashMaintenancePin computes the salted SHA-256 digest used across Launcher, Exam Client, Printer Client, and Screens
// for offline/local verification without exposing plaintext to unauthenticated callers.
func HashMaintenancePin(pin string) string {
	sum := sha256.Sum256([]byte(maintenancePinSalt + strings.TrimSpace(pin)))
	return hex.EncodeToString(sum[:])
}

// getGlobalMaintenancePin returns the unified global maintenance password.
// Priority:
// 1. Global `system_kv` ('maintenance_pin') explicitly configured in Console
// 2. Specific contest's `client_admin_pin` if set to a custom value (backward-compatible with existing DB/tests)
// 3. Any non-default contest `client_admin_pin` or `XCPC_SUPER_PASS` env var, falling back to "888888".
func (s *Server) getGlobalMaintenancePin(cid string) (string, string) {
	var val, updatedAt string
	if err := s.Store.DB.QueryRow(`SELECT v, COALESCE(updated_at,'') FROM system_kv WHERE k = 'maintenance_pin'`).Scan(&val, &updatedAt); err == nil && strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val), updatedAt
	}
	if strings.TrimSpace(cid) != "" {
		var cPin string
		if err := s.Store.DB.QueryRow(`SELECT COALESCE(client_admin_pin, '') FROM contests WHERE id = ?`, strings.TrimSpace(cid)).Scan(&cPin); err == nil && strings.TrimSpace(cPin) != "" {
			return strings.TrimSpace(cPin), ""
		}
	}
	var customPin string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(client_admin_pin, '') FROM contests WHERE client_admin_pin != '' AND client_admin_pin != '888888' ORDER BY created_at DESC LIMIT 1`).Scan(&customPin); err == nil && strings.TrimSpace(customPin) != "" {
		return strings.TrimSpace(customPin), ""
	}
	if envPass := strings.TrimSpace(os.Getenv("XCPC_SUPER_PASS")); envPass != "" {
		return envPass, ""
	}
	return "888888", ""
}

// setGlobalMaintenancePin persists the unified maintenance password globally, syncs `contests.client_admin_pin`,
// and pushes `UPDATE_MAINTENANCE_PIN` immediately to all connected clients and screens.
func (s *Server) setGlobalMaintenancePin(pin string, actor string) (string, int, error) {
	clean := strings.TrimSpace(pin)
	if len(clean) < 4 || len(clean) > 64 {
		return "", 0, fmt.Errorf("维护密码长度需在 4 到 64 位之间")
	}
	now := s.NTP.Now().Format(time.RFC3339)
	if _, err := s.Store.DB.Exec(`DELETE FROM system_kv WHERE k = 'maintenance_pin'`); err != nil {
		return "", 0, err
	}
	if _, err := s.Store.DB.Exec(`INSERT INTO system_kv (k, v, updated_at) VALUES ('maintenance_pin', ?, ?)`, clean, now); err != nil {
		return "", 0, err
	}
	_, _ = s.Store.DB.Exec(`UPDATE contests SET client_admin_pin = ?`, clean)

	pinHash := HashMaintenancePin(clean)
	delivered := s.CtrlHub.BroadcastAllClients("UPDATE_MAINTENANCE_PIN", map[string]interface{}{
		"client_admin_pin": clean,
		"pin_sha256":       pinHash,
		"updated_at":       now,
		"updated_by":       actor,
	})
	s.Bus.PublishSystem(bus.SystemEvent{
		Topic: "system",
		Payload: map[string]interface{}{
			"event":      "maintenance_pin_updated",
			"pin_sha256": pinHash,
			"updated_at": now,
		},
	})
	return now, delivered, nil
}

// verifyMaintenancePinInput checks a candidate password against the global maintenance password
// (and optional contest fallback / XCPC_SUPER_PASS emergency override) in constant time.
func (s *Server) verifyMaintenancePinInput(candidate, cid string) (bool, string) {
	cand := strings.TrimSpace(candidate)
	if cand == "" {
		return false, ""
	}
	pin, _ := s.getGlobalMaintenancePin(cid)
	if pin != "" && subtle.ConstantTimeCompare([]byte(cand), []byte(pin)) == 1 {
		return true, HashMaintenancePin(pin)
	}
	if s.Proctor != nil && s.Proctor.VerifySuperPassword(cand) {
		return true, HashMaintenancePin(cand)
	}
	return false, ""
}

// handleGetGlobalMaintenancePin GET /api/v1/system/maintenance-pin
func (s *Server) handleGetGlobalMaintenancePin(w http.ResponseWriter, r *http.Request) {
	pin, updatedAt := s.getGlobalMaintenancePin(r.URL.Query().Get("contest_id"))
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"maintenance_pin": pin,
		"pin_sha256":      HashMaintenancePin(pin),
		"updated_at":      updatedAt,
	})
}

// handleSetGlobalMaintenancePin PUT /api/v1/system/maintenance-pin
func (s *Server) handleSetGlobalMaintenancePin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MaintenancePin string `json:"maintenance_pin"`
		Pin            string `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	val := strings.TrimSpace(req.MaintenancePin)
	if val == "" {
		val = strings.TrimSpace(req.Pin)
	}
	actor := s.actorName(r)
	updatedAt, delivered, err := s.setGlobalMaintenancePin(val, actor)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.auditFromReq(r, "", "修改全局维护密码", "system", "maintenance_pin", fmt.Sprintf("已实时同步至 %d 台在线终端", delivered), "high")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"ok":                true,
		"maintenance_pin":   val,
		"pin_sha256":        HashMaintenancePin(val),
		"updated_at":        updatedAt,
		"delivered_devices": delivered,
	})
}

// handleGetMaintenancePinMeta GET /api/v1/proctor/maintenance-pin-meta
// Returns ONLY the salted SHA-256 digest so Launcher and Screens can sync offline verifiers safely.
func (s *Server) handleGetMaintenancePinMeta(w http.ResponseWriter, r *http.Request) {
	pin, updatedAt := s.getGlobalMaintenancePin(r.URL.Query().Get("contest_id"))
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"pin_sha256": HashMaintenancePin(pin),
		"updated_at": updatedAt,
	})
}
