package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
)

// 大屏凭据（18 L-03）：大屏首次注册时签发，只存哈希。轮询、重新注册与指挥大屏取数都要带 X-Screen-Token。
// 大屏不登录工作人员账号；指挥大屏配对到某个赛事后，凭此凭据读取该赛事的指挥大屏数据。

func hashScreenToken(tok string) string {
	sum := sha256.Sum256([]byte("xcpc-screen-v1:" + tok))
	return hex.EncodeToString(sum[:])
}

func newScreenToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// screenTokenValid 校验请求携带的大屏凭据是否属于该大屏。
func (s *Server) screenTokenValid(r *http.Request, screenID string) bool {
	tok := strings.TrimSpace(r.Header.Get("X-Screen-Token"))
	if tok == "" || screenID == "" {
		return false
	}
	var stored string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(token_hash,'') FROM paired_screens WHERE id = ?`, screenID).Scan(&stored); err != nil || stored == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(stored), []byte(hashScreenToken(tok))) == 1
}

// pairedCommandScreen 请求是否来自已配对到该赛事的指挥大屏。
func (s *Server) pairedCommandScreen(r *http.Request, cid string) bool {
	tok := strings.TrimSpace(r.Header.Get("X-Screen-Token"))
	if tok == "" {
		return false
	}
	var n int
	_ = s.Store.DB.QueryRow(`
		SELECT COUNT(*) FROM paired_screens
		WHERE token_hash = ? AND screen_type = 'command' AND contest_id = ? AND paired_at != ''
		  AND (COALESCE(group_id,'') = '' OR group_id IN (SELECT id FROM screen_groups WHERE contest_id = ? AND visibility != 'public'))
	`, hashScreenToken(tok), cid, cid).Scan(&n)
	return n > 0
}

// internalVenueViewer 请求是否可以读取内部大屏数据（不受封榜限制的实时排名）：
// 已配对到本赛事且所在屏组为内部屏组的大屏（凭 X-Screen-Token），或有大屏播控权限的工作人员（预览）。
func (s *Server) internalVenueViewer(r *http.Request, cid string) bool {
	if tok := strings.TrimSpace(r.Header.Get("X-Screen-Token")); tok != "" {
		var n int
		_ = s.Store.DB.QueryRow(`
			SELECT COUNT(*) FROM paired_screens
			WHERE token_hash = ? AND contest_id = ? AND paired_at != ''
			  AND group_id IN (SELECT id FROM screen_groups WHERE contest_id = ? AND visibility = 'internal')
		`, hashScreenToken(tok), cid, cid).Scan(&n)
		if n > 0 {
			return true
		}
	}
	if subj := s.resolveRequestSubject(r); subj != nil && subj.HasPerm("screen.control") {
		return true
	}
	return false
}

// screenOrPermission 已配对的指挥大屏凭此凭据访问；否则按工作人员权限判断。
func (s *Server) screenOrPermission(perms []string, next http.HandlerFunc) http.HandlerFunc {
	guarded := s.requireAnyPermission(perms, next)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Screen-Token") != "" && s.pairedCommandScreen(r, r.PathValue("cid")) {
			next(w, r)
			return
		}
		guarded(w, r)
	}
}

// ---------------- 可见级别与防误推（16 §5） ----------------

// screenGroupVisibility 大屏所在屏组的可见级别；未加入屏组的场馆大屏按“公开”处理，指挥大屏按“内部”处理。
func (s *Server) screenGroupVisibility(cid, screenID string) (vis, screenType string) {
	var gid string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(group_id,''), screen_type FROM paired_screens WHERE id = ?`, screenID).Scan(&gid, &screenType)
	if gid != "" {
		if g := s.loadScreenGroup(cid, gid); g != nil {
			return g.Visibility, screenType
		}
	}
	if screenType == "command" {
		return "internal", screenType
	}
	return "public", screenType
}

func (s *Server) awardsPublished(cid string) bool {
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM award_pools WHERE contest_id = ? AND status = 'published'`, cid).Scan(&n)
	return n > 0
}

// sceneBlocked 返回不允许推送的原因；空串表示允许。
func (s *Server) sceneBlocked(cid, scene, vis, screenType string) string {
	switch scene {
	case "command":
		if screenType != "command" {
			return "只有指挥大屏可以显示指挥场景"
		}
		if vis == "public" {
			return "该屏组为公开屏组，不能显示内部内容"
		}
	case "live_scoreboard":
		if vis == "public" {
			return "该屏组为公开屏组，不能显示内部内容（内部实时排名不受封榜限制）"
		}
	case "resolver", "ceremony":
		if vis == "public" && !s.awardsPublished(cid) {
			return "奖项发布前，公开屏组不能进入滚榜或颁奖场景"
		}
	}
	return ""
}
