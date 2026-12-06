package api

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// 原型 console-teams.html：上传 Excel/CSV → 自动识别表头 → 预检并就地修正 → 导入；或从其他赛事复制队伍。

// resolveOrgID 按名称或别名匹配本赛事已有学校，找不到则新建（与导入使用同一 ID 规则，避免同名学校重复）。
func (s *Server) resolveOrgID(cid, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	var id string
	if s.Store.DB.QueryRow(`SELECT id FROM organizations WHERE contest_id = ? AND (name = ? OR formal_name = ?) LIMIT 1`, cid, name, name).Scan(&id) == nil {
		return id
	}
	if rows, err := s.Store.DB.Query(`SELECT id, COALESCE(aliases,'[]') FROM organizations WHERE contest_id = ?`, cid); err == nil {
		defer rows.Close()
		for rows.Next() {
			var oid, al string
			if rows.Scan(&oid, &al) == nil {
				for _, a := range parseJSONStringSlice(al) {
					if strings.EqualFold(strings.TrimSpace(a), name) {
						return oid
					}
				}
			}
		}
	}
	id = "org_" + shortHash(name)
	_, _ = s.Store.DB.Exec(`INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name) VALUES (?, ?, ?, ?, ?)`, id, cid, id, name, name)
	return id
}

// ---------- 文件解析 ----------

type importColumn struct {
	Header string `json:"header"`
	Field  string `json:"field"` // 识别出的字段（中文说明），空表示未识别
}

var memberColRe = regexp.MustCompile(`^(?:队员|成员|选手|member)\s*([1-6一二三四五六])\s*(姓名|名字|学号|性别|name|no|sno)?$`)

func cnDigit(s string) int {
	if i := strings.Index("一二三四五六", s); i >= 0 {
		return i/3 + 1 // 中文字符 UTF-8 3 字节
	}
	if len(s) == 1 && s[0] >= '1' && s[0] <= '6' {
		return int(s[0] - '0')
	}
	return 0
}

// classifyHeader 把表头映射到字段键：name / school / coach / dept / class / tags / girl / star / freshman / way / m{N}.name / m{N}.sno / m{N}.gender / sno / gender。
func classifyHeader(h string) (string, string) {
	k := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(h), " ", ""))
	switch k {
	case "队名", "队伍名称", "队伍名", "参赛队名", "teamname", "team", "名称":
		return "name", "队名"
	case "姓名", "选手姓名", "name":
		return "pname", "姓名"
	case "学校", "所属院校", "院校", "学校名称", "单位", "所属单位", "school", "organization":
		return "school", "学校"
	case "教练", "指导老师", "指导教师", "教练姓名", "coach":
		return "coach", "教练"
	case "院系", "学院", "department":
		return "dept", "院系"
	case "班级", "class":
		return "class", "班级"
	case "标签", "tags":
		return "tags", "标签"
	case "是否女队", "女队":
		return "girl", "标签 · 女队"
	case "是否打星", "打星":
		return "star", "标签 · 打星"
	case "是否新生", "新生", "新生队":
		return "freshman", "标签 · 新生"
	case "学号", "studentno":
		return "sno", "学号"
	case "性别", "gender":
		return "gender", "性别"
	case "参赛方式", "线上线下":
		return "way", "参赛方式"
	}
	if m := memberColRe.FindStringSubmatch(k); m != nil {
		n := cnDigit(m[1])
		switch m[2] {
		case "学号", "no", "sno":
			return fmt.Sprintf("m%d.sno", n), fmt.Sprintf("队员 %d 学号", n)
		case "性别":
			return fmt.Sprintf("m%d.gender", n), fmt.Sprintf("队员 %d 性别", n)
		default:
			return fmt.Sprintf("m%d.name", n), fmt.Sprintf("队员 %d", n)
		}
	}
	return "", ""
}

func truthy(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "是" || v == "y" || v == "yes" || v == "1" || v == "true" || v == "√" || v == "女"
}

func readImportFile(name string, data []byte) ([][]string, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".xlsx", ".xlsm":
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("无法读取 Excel 文件")
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("Excel 文件没有工作表")
		}
		return f.GetRows(sheets[0])
	case ".csv", ".txt":
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		if !utf8.Valid(data) {
			return nil, fmt.Errorf("CSV 请另存为 UTF-8 编码后再上传")
		}
		cr := csv.NewReader(bytes.NewReader(data))
		cr.FieldsPerRecord = -1
		cr.LazyQuotes = true
		if strings.Count(string(data[:min(len(data), 2000)]), "\t") > strings.Count(string(data[:min(len(data), 2000)]), ",") {
			cr.Comma = '\t'
		}
		return cr.ReadAll()
	}
	return nil, fmt.Errorf("仅支持 .xlsx 或 .csv 文件")
}

// handleTeamsImportParse POST /api/v1/contests/{cid}/teams/import/parse (multipart: file) —— 解析文件并自动识别表头。
func (s *Server) handleTeamsImportParse(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "文件不能超过 10 MB"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择文件"})
		return
	}
	defer file.Close()
	data, _ := io.ReadAll(io.LimitReader(file, 10<<20))
	recs, err := readImportFile(header.Filename, data)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var pmode string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(participation_mode,'team') FROM contests WHERE id = ?`, cid).Scan(&pmode)

	// 跳过开头空行
	for len(recs) > 0 && strings.TrimSpace(strings.Join(recs[0], "")) == "" {
		recs = recs[1:]
	}
	if len(recs) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "文件中没有数据"})
		return
	}
	cols := []importColumn{}
	keys := []string{}
	recognized := 0
	for _, h := range recs[0] {
		k, label := classifyHeader(h)
		keys = append(keys, k)
		cols = append(cols, importColumn{Header: strings.TrimSpace(h), Field: label})
		if k != "" {
			recognized++
		}
	}
	start := 1
	if recognized == 0 {
		// 无表头：按模板列顺序
		start = 0
		if pmode == "individual" {
			keys = []string{"pname", "sno", "gender", "school", "class", "coach"}
		} else {
			keys = []string{"name", "school", "coach", "m1.name", "m2.name", "m3.name", "m4.name"}
		}
		cols = nil
	}
	rows := []ImportTeamRow{}
	for i := start; i < len(recs); i++ {
		rec := recs[i]
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		row := ImportTeamRow{RowNo: i + 1, Way: "offline"}
		mem := map[int][3]string{}
		var pname, psno, pgender string
		for c, v := range rec {
			if c >= len(keys) {
				break
			}
			v = strings.TrimSpace(v)
			switch k := keys[c]; {
			case k == "name":
				row.Name = v
			case k == "pname":
				pname = v
			case k == "sno":
				psno = v
			case k == "gender":
				pgender = v
			case k == "school":
				row.School = v
			case k == "coach":
				row.Coach = v
			case k == "dept":
				row.Department = v
			case k == "class":
				row.ClassName = v
			case k == "girl":
				row.IsGirl = row.IsGirl || truthy(v)
			case k == "star":
				row.IsStar = row.IsStar || truthy(v)
			case k == "freshman":
				row.IsFreshman = row.IsFreshman || truthy(v)
			case k == "way":
				if strings.Contains(v, "线上") || strings.EqualFold(v, "online") {
					row.Way = "online"
				}
			case k == "tags":
				row.IsGirl = row.IsGirl || strings.Contains(v, "女")
				row.IsStar = row.IsStar || strings.Contains(v, "打星")
				row.IsFreshman = row.IsFreshman || strings.Contains(v, "新生")
			case strings.HasPrefix(k, "m"):
				var n int
				var part string
				fmt.Sscanf(k, "m%d.%s", &n, &part)
				e := mem[n]
				switch part {
				case "name":
					e[0] = v
				case "sno":
					e[1] = v
				case "gender":
					e[2] = v
				}
				mem[n] = e
			}
		}
		if pname != "" {
			if row.Name == "" {
				row.Name = pname
			}
			mem[1] = [3]string{pname, psno, pgender}
			if pgender == "女" {
				row.IsGirl = true
			}
		}
		for n := 1; n <= 6; n++ {
			e, ok := mem[n]
			if !ok || e[0] == "" {
				continue
			}
			v := e[0]
			if e[1] != "" || e[2] != "" {
				v += ":" + e[1]
			}
			if e[2] != "" {
				v += ":" + e[2]
			}
			row.Members = append(row.Members, v)
		}
		rows = append(rows, row)
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"file_name":  header.Filename,
		"size":       len(data),
		"columns":    cols,
		"recognized": recognized,
		"rows":       rows,
	})
}

// handleTeamsImportTemplate GET /api/v1/contests/{cid}/teams/import/template —— 下载 CSV 导入模板（UTF-8 BOM，Excel 可直接打开）。
func (s *Server) handleTeamsImportTemplate(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var pmode string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(participation_mode,'team') FROM contests WHERE id = ?`, cid).Scan(&pmode)
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	cw := csv.NewWriter(&buf)
	if pmode == "individual" {
		_ = cw.Write([]string{"姓名", "学号", "性别", "学校", "班级", "教练", "标签"})
		_ = cw.Write([]string{"张三", "202401001", "男", "示例大学", "计科 2401", "李老师", "新生"})
	} else {
		_ = cw.Write([]string{"队名", "学校", "教练", "队员1姓名", "队员1学号", "队员2姓名", "队员2学号", "队员3姓名", "队员3学号", "标签"})
		_ = cw.Write([]string{"示例队", "示例大学", "李老师", "张三", "202401001", "李四", "202401002", "王五", "202401003", "女队"})
	}
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="team-import-template.csv"`)
	_, _ = w.Write(buf.Bytes())
}

// importExtraErrors 预检补充：学号重复（文件内 / 与已有选手）、团队赛缺少学校。
func (s *Server) importExtraErrors(cid, pmode string, rows []ImportTeamRow) map[int][]string {
	out := map[int][]string{}
	existing := map[string]string{} // 学号 -> 队名
	if q, err := s.Store.DB.Query(`SELECT p.student_no, COALESCE(t.name,'') FROM persons p LEFT JOIN teams t ON t.contest_id = p.contest_id AND t.id = p.team_id WHERE p.contest_id = ? AND p.student_no != '' AND p.role = 'contestant'`, cid); err == nil {
		for q.Next() {
			var sno, tn string
			if q.Scan(&sno, &tn) == nil {
				existing[sno] = tn
			}
		}
		q.Close()
	}
	type first struct {
		row  int
		name string
	}
	seen := map[string]first{}
	for i, row := range rows {
		rn := row.RowNo
		if rn == 0 {
			rn = i + 1
		}
		if pmode != "individual" && strings.TrimSpace(row.School) == "" {
			out[i] = append(out[i], "缺少学校")
		}
		for _, m := range row.Members {
			parts := strings.Split(m, ":")
			if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
				continue
			}
			sno := strings.TrimSpace(parts[1])
			if f, ok := seen[sno]; ok {
				out[i] = append(out[i], fmt.Sprintf("学号“%s”与第 %d 行重复（%s）", sno, f.row, f.name))
				continue
			}
			if tn, ok := existing[sno]; ok && tn != row.Name {
				out[i] = append(out[i], fmt.Sprintf("学号“%s”已在队伍“%s”中", sno, tn))
			}
			seen[sno] = first{rn, parts[0]}
		}
	}
	return out
}

// ---------- 从其他赛事复制队伍 ----------

// handleCopyTeamsFrom POST /api/v1/contests/{cid}/teams/copy-from {from_contest_id, include_seats} —— 复制学校、队伍、队员、组别（可选排座）。
func (s *Server) handleCopyTeamsFrom(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		From         string `json:"from_contest_id"`
		IncludeSeats bool   `json:"include_seats"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.From == "" || req.From == cid {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择要复制的赛事"})
		return
	}
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ?`, req.From).Scan(&n)
	if n == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "该赛事没有队伍"})
		return
	}
	var before int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ?`, cid).Scan(&before)
	db := s.Store.DB
	_, _ = db.Exec(`INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name, short_name, category, country, subdivision, logo_url, aliases)
		SELECT id, ?, icpc_id, name, formal_name, short_name, category, country, subdivision, logo_url, COALESCE(aliases,'[]') FROM organizations WHERE contest_id = ?`, cid, req.From)
	_, _ = db.Exec(`INSERT OR IGNORE INTO teams (id, contest_id, icpc_id, org_id, name, display_name, department_name, class_name, coach_name, group_ids,
			is_star, is_girl_team, is_freshman, hidden, oj_username, oj_password, team_portal_pass, avatar_url, photo_url, registration_status, coach_user_id, participation_way)
		SELECT id, ?, icpc_id, org_id, name, display_name, department_name, class_name, coach_name, group_ids,
			is_star, is_girl_team, is_freshman, hidden, oj_username, oj_password, team_portal_pass, avatar_url, photo_url, COALESCE(registration_status,'approved'), COALESCE(coach_user_id,''), COALESCE(participation_way,'offline')
		FROM teams WHERE contest_id = ?`, cid, req.From)
	_, _ = db.Exec(`INSERT OR IGNORE INTO persons (id, contest_id, team_id, student_no, name, gender, role, phone, tshirt_size)
		SELECT id, ?, team_id, student_no, name, gender, role, phone, tshirt_size FROM persons WHERE contest_id = ?`, cid, req.From)
	_, _ = db.Exec(`INSERT OR IGNORE INTO team_groups (contest_id, team_id, group_id) SELECT ?, team_id, group_id FROM team_groups WHERE contest_id = ?`, cid, req.From)
	seats := 0
	if req.IncludeSeats {
		res, _ := db.Exec(`INSERT OR IGNORE INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at)
			SELECT ?, seat_id, team_id, '', ? FROM seat_assignments WHERE contest_id = ?`, cid, time.Now().Format(time.RFC3339), req.From)
		if res != nil {
			if a, err := res.RowsAffected(); err == nil {
				seats = int(a)
			}
		}
	}
	var after int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ?`, cid).Scan(&after)
	copied := after - before
	s.auditFromReq(r, cid, "复制队伍", "team", cid, fmt.Sprintf("从 %s 复制 %d 支队伍、%d 个座位", req.From, copied, seats), "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{"copied": copied, "skipped": n - copied, "seats": seats})
}

// ---------- 删除队伍 ----------

var teamDeleteBlockedStages = map[string]bool{"COUNTDOWN_LOCKED": true, "RUNNING": true, "FROZEN": true, "PAUSED_LOCKED": true}

// handleDeleteTeam DELETE /api/v1/contests/{cid}/teams/{tid} —— 删除队伍及其队员、组别与座位；比赛进行中不允许。
func (s *Server) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	cid, tid := r.PathValue("cid"), r.PathValue("tid")
	var stage, name string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(exam_stage,'') FROM contests WHERE id = ?`, cid).Scan(&stage)
	if teamDeleteBlockedStages[stage] {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "比赛进行中不能删除队伍，如需取消资格请在队伍档案中处理"})
		return
	}
	if s.Store.DB.QueryRow(`SELECT name FROM teams WHERE contest_id = ? AND id = ?`, cid, tid).Scan(&name) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "队伍不存在"})
		return
	}
	for _, q := range []string{
		`DELETE FROM persons WHERE contest_id = ? AND team_id = ?`,
		`DELETE FROM team_groups WHERE contest_id = ? AND team_id = ?`,
		`DELETE FROM seat_assignments WHERE contest_id = ? AND team_id = ?`,
		`DELETE FROM teams WHERE contest_id = ? AND id = ?`,
	} {
		_, _ = s.Store.DB.Exec(q, cid, tid)
	}
	s.auditFromReq(r, cid, "删除队伍", "team", tid, name, "medium")
	respondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// handleBatchTeamAction POST /api/v1/contests/{cid}/teams/batch-action {action: delete|unseat, team_ids}
// 列表页批量操作：批量删除（比赛进行中不可用）、批量解除排座。
func (s *Server) handleBatchTeamAction(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Action  string   `json:"action"`
		TeamIDs []string `json:"team_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.TeamIDs) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择要操作的记录"})
		return
	}
	if len(req.TeamIDs) > 5000 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "单次最多 5000 条"})
		return
	}
	var queries []string
	risk := "medium"
	switch req.Action {
	case "delete":
		var stage string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(exam_stage,'') FROM contests WHERE id = ?`, cid).Scan(&stage)
		if teamDeleteBlockedStages[stage] {
			respondJSON(w, http.StatusConflict, map[string]string{"error": "比赛进行中不能删除，如需取消资格请在档案中处理"})
			return
		}
		queries = []string{
			`DELETE FROM persons WHERE contest_id = ? AND team_id = ?`,
			`DELETE FROM team_groups WHERE contest_id = ? AND team_id = ?`,
			`DELETE FROM seat_assignments WHERE contest_id = ? AND team_id = ?`,
			`DELETE FROM teams WHERE contest_id = ? AND id = ?`,
		}
		risk = "high"
	case "unseat":
		queries = []string{`DELETE FROM seat_assignments WHERE contest_id = ? AND team_id = ?`}
	default:
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "未知操作"})
		return
	}
	subj := s.resolveRequestSubject(r)
	if subj == nil || (!subj.HasPerm("team.edit") && !(req.Action == "unseat" && subj.HasPerm("seat.assign"))) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "没有权限"})
		return
	}
	tx, err := s.Store.DB.Begin()
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "操作失败"})
		return
	}
	defer tx.Rollback()
	n := 0
	for _, tid := range req.TeamIDs {
		var res sql.Result
		for _, q := range queries {
			if res, err = tx.Exec(q, cid, tid); err != nil {
				respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "操作失败"})
				return
			}
		}
		if k, _ := res.RowsAffected(); k > 0 {
			n++
		}
	}
	if err := tx.Commit(); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "操作失败"})
		return
	}
	label := map[string]string{"delete": "批量删除", "unseat": "批量解除排座"}[req.Action]
	s.auditFromReq(r, cid, label, "team", cid, fmt.Sprintf("%d 条", n), risk)
	respondJSON(w, http.StatusOK, map[string]int{"affected": n})
}
