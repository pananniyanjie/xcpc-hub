package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

// handleGetContest returns one contest with the same fields as GET /api/v1/contests.
func (s *Server) handleGetContest(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	list, err := s.listContests(cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取赛事失败"})
		return
	}
	if len(list) == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	respondJSON(w, http.StatusOK, list[0])
}

// handleListContestTeams returns the staff view of all teams (or individual contestants) in a contest:
// organisation, members, seat, registration status, group codes and verdict state.
func (s *Server) handleListContestTeams(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := s.Store.DB.Query(`
		SELECT t.id, t.name, COALESCE(t.display_name,''), COALESCE(t.org_id,''),
		       COALESCE(o.name, ''), COALESCE(t.department_name,''), COALESCE(t.class_name,''),
		       COALESCE(t.coach_name,''), COALESCE(t.coach_user_id,''),
		       COALESCE(t.is_star,0), COALESCE(t.is_girl_team,0), COALESCE(t.is_freshman,0),
		       COALESCE(t.disqualified,0), COALESCE(t.checkin_stage,'PRE_LOCKED'),
		       COALESCE(t.registration_status,'approved'), COALESCE(t.participation_way,'offline'),
		       COALESCE(t.verdict_status,'normal'),
		       COALESCE(sa.seat_id,''), COALESCE(st.seat_code,''), COALESCE(st.room_id,'')
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id
		LEFT JOIN seats st ON st.id = sa.seat_id
		WHERE t.contest_id = ?
		ORDER BY t.id
	`, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取队伍失败"})
		return
	}
	type teamRow = map[string]interface{}
	out := []teamRow{}
	index := map[string]teamRow{}
	for rows.Next() {
		var id, name, disp, orgID, orgName, dept, class, coach, coachUID, checkin, regStatus, way, verdict, seatID, seatCode, roomID string
		var star, girl, fresh, disq int
		if err := rows.Scan(&id, &name, &disp, &orgID, &orgName, &dept, &class, &coach, &coachUID,
			&star, &girl, &fresh, &disq, &checkin, &regStatus, &way, &verdict, &seatID, &seatCode, &roomID); err != nil {
			continue
		}
		row := teamRow{
			"id": id, "name": name, "display_name": disp,
			"org_id": orgID, "organization_name": orgName,
			"department_name": dept, "class_name": class,
			"coach_name": coach, "coach_user_id": coachUID,
			"is_star": star == 1, "is_girl_team": girl == 1, "is_freshman": fresh == 1,
			"disqualified": disq == 1, "checkin_stage": checkin,
			"registration_status": regStatus, "participation_way": way, "verdict_status": verdict,
			"seat_id": seatID, "seat_code": seatCode, "room_id": roomID,
			"members": []string{}, "member_nos": []string{}, "group_codes": []string{},
		}
		out = append(out, row)
		index[id] = row
	}
	rows.Close()

	if pRows, err := s.Store.DB.Query(`SELECT team_id, name, COALESCE(student_no,'') FROM persons WHERE contest_id = ? AND role = 'contestant' ORDER BY id`, cid); err == nil {
		for pRows.Next() {
			var tid, pname, sno string
			if pRows.Scan(&tid, &pname, &sno) == nil {
				if row := index[tid]; row != nil {
					row["members"] = append(row["members"].([]string), pname)
					row["member_nos"] = append(row["member_nos"].([]string), sno)
				}
			}
		}
		pRows.Close()
	}
	if gRows, err := s.Store.DB.Query(`SELECT team_id, group_id FROM team_groups WHERE contest_id = ?`, cid); err == nil {
		for gRows.Next() {
			var tid, gid string
			if gRows.Scan(&tid, &gid) == nil {
				if row := index[tid]; row != nil {
					row["group_codes"] = append(row["group_codes"].([]string), gid)
				}
			}
		}
		gRows.Close()
	}

	subj := s.resolveRequestSubject(r)
	if subj != nil && (len(subj.OrgScopes) > 0 || len(subj.RoomScopes) > 0) {
		filtered := []teamRow{}
		for _, row := range out {
			if !subj.AllowsOrg(row["org_id"].(string)) || !subj.AllowsRoom(row["room_id"].(string)) {
				continue
			}
			filtered = append(filtered, row)
		}
		out = filtered
	}
	respondJSON(w, http.StatusOK, out)
}

// handleSaveSingleTeam adds or updates one team using the same validation and side effects
// as batch import (accounts, organisation, CLICS events).
func (s *Server) handleSaveSingleTeam(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	var team map[string]interface{}
	if err := json.Unmarshal(raw, &team); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	wrapped, _ := json.Marshal(map[string]interface{}{"teams": []interface{}{team}})
	r.Body = io.NopCloser(bytes.NewReader(wrapped))
	r.ContentLength = int64(len(wrapped))
	s.handleBatchRegisterTeams(w, r)
}
