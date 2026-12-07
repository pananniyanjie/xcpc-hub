package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"xcpc-hub/server/internal/storage"
)

type roomVectorSeat struct {
	ID       string  `json:"id"`
	SeatCode string  `json:"seat_code"`
	Row      *int    `json:"row_idx"`
	Col      *int    `json:"col_idx"`
	PosX     float64 `json:"pos_x"`
	PosY     float64 `json:"pos_y"`
	Status   string  `json:"status"`
	BoundIP  *string `json:"bound_ip"`
}

type roomVector struct {
	WidthPx        int              `json:"width_px"`
	HeightPx       int              `json:"height_px"`
	RowsHint       int              `json:"rows_hint"`
	ColsHint       int              `json:"cols_hint"`
	VectorElements json.RawMessage  `json:"vector_elements"`
	Name           *string          `json:"name,omitempty"`
	FloorZ         *int             `json:"floor_z,omitempty"`
	Enabled        *bool            `json:"enabled,omitempty"`
	Seats          []roomVectorSeat `json:"seats"`
	DeleteSeatIDs  []string         `json:"delete_seat_ids,omitempty"`
}

func (s *Server) authorizeRoomVector(w http.ResponseWriter, r *http.Request, perm, rid string) bool {
	if s.resolveRequestSubject(r).AllowsTarget(perm, strings.TrimSpace(r.URL.Query().Get("contest_id")), rid, "", "") {
		return true
	}
	respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的操作权限，请联系赛事管理员"})
	return false
}

func (s *Server) handleGetRoomVector(w http.ResponseWriter, r *http.Request) {
	rid := r.PathValue("rid")
	if !s.authorizeRoomVector(w, r, "room.view", rid) {
		return
	}
	query := func(q string) string { return storage.TranslateQueryForDriver(s.Store.Driver, q) }
	layout := roomVector{Seats: []roomVectorSeat{}}
	var elements string
	var enabledInt int
	db := s.Store.DB
	err := db.QueryRowContext(r.Context(), query(`
		SELECT width_px,height_px,rows_hint,cols_hint,vector_elements,COALESCE(enabled,1) FROM rooms WHERE id=?
	`), rid).Scan(&layout.WidthPx, &layout.HeightPx, &layout.RowsHint, &layout.ColsHint, &elements, &enabledInt)
	enabledBool := enabledInt == 1
	layout.Enabled = &enabledBool
	if errors.Is(err, sql.ErrNoRows) {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "机房已不存在，请刷新页面"})
		return
	}
	if err != nil || !json.Valid([]byte(elements)) {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "平面图加载失败"})
		return
	}
	layout.VectorElements = json.RawMessage(elements)
	rows, err := db.QueryContext(r.Context(), query(`
		SELECT id,seat_code,row_idx,col_idx,pos_x,pos_y,status,bound_ip
		FROM seats WHERE room_id=? ORDER BY row_idx,col_idx,pos_y,pos_x,id
	`), rid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "机位加载失败"})
		return
	}
	defer rows.Close()
	for rows.Next() {
		var seat roomVectorSeat
		if err := rows.Scan(&seat.ID, &seat.SeatCode, &seat.Row, &seat.Col, &seat.PosX, &seat.PosY, &seat.Status, &seat.BoundIP); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "机位加载失败"})
			return
		}
		layout.Seats = append(layout.Seats, seat)
	}
	if rows.Err() != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "机位加载失败"})
		return
	}
	respondJSON(w, http.StatusOK, layout)
}

func (s *Server) handleSaveRoomVector(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeRoomVector(w, r, "room.edit", r.PathValue("rid")) {
		return
	}
	var layout roomVector
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&layout); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "平面图内容无效，请检查后重试"})
		return
	}
	seen := map[string]bool{}
	codes := map[string]bool{}
	for i := range layout.Seats {
		seat := &layout.Seats[i]
		seat.ID = strings.TrimSpace(seat.ID)
		seat.SeatCode = strings.TrimSpace(seat.SeatCode)
		if seat.Status == "" {
			seat.Status = "normal"
		}
		if seat.ID == "" || seen[seat.ID] || seat.SeatCode == "" || codes[seat.SeatCode] {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "机位编号不能为空或重复，请修改后重试"})
			return
		}
		switch seat.Status {
		case "normal", "spare", "broken", "disabled":
		default:
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "机位状态无效，请重新选择"})
			return
		}
		if (seat.Row != nil && *seat.Row < 0) || (seat.Col != nil && *seat.Col < 0) {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "机位位置无效，请重新选择"})
			return
		}
		if seat.BoundIP != nil {
			*seat.BoundIP = strings.TrimSpace(*seat.BoundIP)
			if *seat.BoundIP != "" && net.ParseIP(*seat.BoundIP) == nil {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "绑定 IP 无效，请检查地址"})
				return
			}
		}
		seen[seat.ID], codes[seat.SeatCode] = true, true
	}
	for i, id := range layout.DeleteSeatIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "机位列表已变化，请刷新后重试"})
			return
		}
		layout.DeleteSeatIDs[i] = id
		seen[id] = true
	}
	status, err := s.saveRoomVector(r, layout)
	if err != nil {
		respondJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"status": "saved", "saved_seats": len(layout.Seats), "deleted_seats": len(layout.DeleteSeatIDs),
	})
}

func (s *Server) saveRoomVector(r *http.Request, layout roomVector) (int, error) {
	ctx, rid := r.Context(), r.PathValue("rid")
	failed := errors.New("平面图保存失败，请重试")
	query := func(q string) string { return storage.TranslateQueryForDriver(s.Store.Driver, q) }
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return http.StatusInternalServerError, failed
	}
	defer tx.Rollback()
	var exists string
	err = tx.QueryRowContext(ctx, query(`SELECT id FROM rooms WHERE id=?`), rid).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return http.StatusNotFound, errors.New("机房已不存在，请刷新页面")
	}
	if err != nil {
		return http.StatusInternalServerError, failed
	}
	_, err = tx.ExecContext(ctx, query(`
		UPDATE rooms SET width_px=COALESCE(?,width_px),height_px=COALESCE(?,height_px),
			rows_hint=COALESCE(?,rows_hint),cols_hint=COALESCE(?,cols_hint),
			vector_elements=COALESCE(?,vector_elements) WHERE id=?
	`), positiveValue(layout.WidthPx), positiveValue(layout.HeightPx),
		positiveValue(layout.RowsHint), positiveValue(layout.ColsHint), rawJSONValue(layout.VectorElements), rid)
	if err != nil {
		return http.StatusInternalServerError, failed
	}
	if layout.Name != nil && strings.TrimSpace(*layout.Name) != "" {
		if _, err := tx.ExecContext(ctx, query(`UPDATE rooms SET name=? WHERE id=?`), strings.TrimSpace(*layout.Name), rid); err != nil {
			return http.StatusInternalServerError, failed
		}
	}
	if layout.FloorZ != nil && *layout.FloorZ > 0 {
		if _, err := tx.ExecContext(ctx, query(`UPDATE rooms SET floor_z=? WHERE id=?`), *layout.FloorZ, rid); err != nil {
			return http.StatusInternalServerError, failed
		}
	}
	if layout.Enabled != nil {
		en := 0
		if *layout.Enabled {
			en = 1
		}
		if _, err := tx.ExecContext(ctx, query(`UPDATE rooms SET enabled=? WHERE id=?`), en, rid); err != nil {
			return http.StatusInternalServerError, failed
		}
	}
	for _, id := range layout.DeleteSeatIDs {
		res, err := tx.ExecContext(ctx, query(`DELETE FROM seats WHERE id=? AND room_id=?
			AND NOT EXISTS (SELECT 1 FROM seat_assignments WHERE seat_id=?)
			AND NOT EXISTS (SELECT 1 FROM devices WHERE seat_id=?)`), id, rid, id, id)
		if err != nil {
			return http.StatusInternalServerError, failed
		}
		n, err := res.RowsAffected()
		if err != nil || n != 1 {
			return http.StatusConflict, errors.New("部分机位已变更、分配或绑定设备，请刷新并调整后重试")
		}
	}
	// Temporarily clear changed numbers so a batch can swap two existing seat codes.
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return http.StatusInternalServerError, failed
	}
	existing := map[string]bool{}
	for i, seat := range layout.Seats {
		var roomID, code string
		err := tx.QueryRowContext(ctx, query(`SELECT room_id,seat_code FROM seats WHERE id=?`), seat.ID).Scan(&roomID, &code)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return http.StatusInternalServerError, failed
		}
		if roomID != rid {
			return http.StatusConflict, errors.New("机位已属于其他机房，请刷新后重试")
		}
		existing[seat.ID] = true
		if code != seat.SeatCode {
			tempCode := fmt.Sprintf("__layout_%s_%d", hex.EncodeToString(nonce[:]), i)
			if _, err := tx.ExecContext(ctx, query(`UPDATE seats SET seat_code=? WHERE id=? AND room_id=?`), tempCode, seat.ID, rid); err != nil {
				return http.StatusInternalServerError, failed
			}
		}
	}
	for _, seat := range layout.Seats {
		var conflict int
		err := tx.QueryRowContext(ctx, query(`SELECT COUNT(*) FROM seats WHERE seat_code=? AND id<>?`), seat.SeatCode, seat.ID).Scan(&conflict)
		if err != nil {
			return http.StatusInternalServerError, failed
		}
		if conflict > 0 {
			return http.StatusConflict, errors.New("机位编号已被使用，请修改后重试")
		}
		if existing[seat.ID] {
			_, err = tx.ExecContext(ctx, query(`UPDATE seats SET seat_code=?, row_idx=COALESCE(?,row_idx),
                col_idx=COALESCE(?,col_idx), pos_x=?, pos_y=?, bound_ip=COALESCE(?,bound_ip), status=?
                WHERE id=? AND room_id=?`), seat.SeatCode, seat.Row, seat.Col, seat.PosX, seat.PosY, seat.BoundIP, seat.Status, seat.ID, rid)
		} else {
			_, err = tx.ExecContext(ctx, query(`INSERT INTO seats (id,room_id,seat_code,row_idx,col_idx,pos_x,pos_y,bound_ip,status)
                VALUES (?,?,?,COALESCE(?,0),COALESCE(?,0),?,?,COALESCE(?,''),?)`),
				seat.ID, rid, seat.SeatCode, seat.Row, seat.Col, seat.PosX, seat.PosY, seat.BoundIP, seat.Status)
		}
		if err != nil {
			return http.StatusInternalServerError, failed
		}
	}
	if err := tx.Commit(); err != nil {
		return http.StatusInternalServerError, failed
	}
	return http.StatusOK, nil
}

func positiveValue(value int) any {
	if value > 0 {
		return value
	}
	return nil
}

func rawJSONValue(value json.RawMessage) any {
	if len(value) > 0 && string(value) != "null" {
		return string(value)
	}
	return nil
}
