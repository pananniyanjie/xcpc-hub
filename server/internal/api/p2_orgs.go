package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// 原型 console-orgs.html：学校信息、校徽、榜单显示名称与大屏语言。

func parseOrgDisplay(localeRaw string) map[string]string {
	out := map[string]string{"board_name": "display", "screen_lang": "zh"}
	var doc struct {
		OrgDisplay map[string]string `json:"org_display"`
	}
	if json.Unmarshal([]byte(localeRaw), &doc) == nil {
		for k, v := range doc.OrgDisplay {
			if v != "" {
				out[k] = v
			}
		}
	}
	return out
}

var dataURLExt = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/svg+xml": ".svg"}

// saveDataURLAsset 把 data:image/...;base64 保存为 DataDir/assets/contest/<cid>/ 下的文件，返回可访问的 URL。
func (s *Server) saveDataURLAsset(cid, prefix, dataURL string) (string, error) {
	if !strings.HasPrefix(dataURL, "data:") {
		return dataURL, nil // 已是 URL
	}
	comma := strings.Index(dataURL, ",")
	if comma < 0 || !strings.Contains(dataURL[:comma], ";base64") {
		return "", fmt.Errorf("图片格式不正确")
	}
	mime := strings.TrimSuffix(strings.TrimPrefix(dataURL[:comma], "data:"), ";base64")
	ext, ok := dataURLExt[mime]
	if !ok {
		return "", fmt.Errorf("仅支持 PNG、JPG、WEBP、SVG")
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[comma+1:])
	if err != nil || len(raw) > 5<<20 {
		return "", fmt.Errorf("图片无效或超过 5 MB")
	}
	dir := filepath.Join(s.Cfg.DataDir, "assets", "contest", safeSegment(cid))
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	name := fmt.Sprintf("%s_%s%s", prefix, hex.EncodeToString(b), ext)
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0644); err != nil {
		return "", err
	}
	return fmt.Sprintf("/assets/contest/%s/%s", safeSegment(cid), name), nil
}

// handleDeleteOrg DELETE /api/v1/contests/{cid}/orgs/{oid} —— 仅允许删除没有队伍的学校。
func (s *Server) handleDeleteOrg(w http.ResponseWriter, r *http.Request) {
	cid, oid := r.PathValue("cid"), r.PathValue("oid")
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND org_id = ?`, cid, oid).Scan(&n)
	if n > 0 {
		respondJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("该学校还有 %d 支队伍，请先移走队伍或使用“合并”", n)})
		return
	}
	var name string
	_ = s.Store.DB.QueryRow(`SELECT name FROM organizations WHERE contest_id = ? AND id = ?`, cid, oid).Scan(&name)
	_, _ = s.Store.DB.Exec(`DELETE FROM organizations WHERE contest_id = ? AND id = ?`, cid, oid)
	s.auditFromReq(r, cid, "删除学校", "org", oid, name, "low")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
