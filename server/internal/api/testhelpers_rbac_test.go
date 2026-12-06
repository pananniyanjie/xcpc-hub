package api

import (
	"encoding/json"
	"testing"
	"time"

	"xcpc-hub/server/internal/storage"
)

// seedStaffAccount creates a console account bound to one builtin role, the way the
// accounts API does. Permissions come only from user_role_bindings.
func seedStaffAccount(t *testing.T, st *storage.Store, uid, username, apiToken, roleID, contestID string, rooms []string) {
	t.Helper()
	now := time.Now().Format(time.RFC3339)
	roomsJSON, _ := json.Marshal(rooms)
	if rooms == nil {
		roomsJSON = []byte("[]")
	}
	if _, err := st.DB.Exec(`INSERT INTO portal_users (id, username, password_hash, role, room_scopes, api_token, display_name, created_at)
		VALUES (?, ?, 'h', 'public', ?, ?, ?, ?)`, uid, username, string(roomsJSON), apiToken, username, now); err != nil {
		t.Fatalf("seed portal user %s: %v", username, err)
	}
	if _, err := st.DB.Exec(`INSERT INTO user_role_bindings (id, user_id, role_id, contest_id, room_ids, org_ids, team_ids, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, '[]', '[]', 'test', ?)`, "b_"+uid, uid, roleID, contestID, string(roomsJSON), now); err != nil {
		t.Fatalf("seed role binding %s: %v", username, err)
	}
}
