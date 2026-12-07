package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"xcpc-hub/server/internal/export"
)

// handleRenderXLSX POST /api/v1/export/xlsx {filename, sheet, headers, rows}
// 列表页（参赛名单、机位、设备、工单、告警、气球、打印、学校、账号、操作日志等）把当前筛选 / 勾选后的表格交给服务器生成 Excel。
// 数据来自页面已有权限读取的列表，这里只做格式转换；仍要求登录工作人员，并写一条导出记录。
func (s *Server) handleRenderXLSX(w http.ResponseWriter, r *http.Request) {
	subj := s.resolveRequestSubject(r)
	if subj == nil {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
		return
	}
	var req struct {
		Filename  string     `json:"filename"`
		Sheet     string     `json:"sheet"`
		Headers   []string   `json:"headers"`
		Rows      [][]string `json:"rows"`
		ContestID string     `json:"contest_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&req); err != nil || len(req.Headers) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "导出内容无效"})
		return
	}
	if len(req.Rows) > 100000 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "单次最多导出 10 万行"})
		return
	}
	sheet := strings.TrimSpace(req.Sheet)
	// Excel 工作表名不能含 []:*?/\ 且不超过 31 个字符
	sheet = strings.Map(func(c rune) rune {
		if strings.ContainsRune(`[]:*?/\`, c) {
			return -1
		}
		return c
	}, sheet)
	if r := []rune(sheet); len(r) > 31 {
		sheet = string(r[:31])
	}
	data, err := export.BuildXLSX(sheet, req.Headers, req.Rows)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "生成 Excel 失败"})
		return
	}
	name := strings.TrimSpace(req.Filename)
	if name == "" {
		name = "导出"
	}
	name = strings.NewReplacer("/", "-", "\\", "-", "\"", "").Replace(name)
	if !strings.HasSuffix(strings.ToLower(name), ".xlsx") {
		name += ".xlsx"
	}
	s.auditFromReq(r, req.ContestID, "导出列表", "export", sheet, fmt.Sprintf("%s · %d 行", name, len(req.Rows)), "low")
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", attachName(name))
	_, _ = w.Write(data)
}
