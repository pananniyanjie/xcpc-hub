package media

import (
	"fmt"
	"hash/fnv"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/storage"
)

type Gateway struct {
	Store     *storage.Store
	CDS       *cds.Engine
	AssetsDir string
	Client    *http.Client
	// LiveBuffer 由 API 层注入：从服务器推流缓冲返回画面（S-01：服务器不再从考试机拉流）。
	LiveBuffer func(w http.ResponseWriter, r *http.Request, cid, teamID, rest, viewer string) bool
}

func NewGateway(store *storage.Store, cdsEng *cds.Engine, dataDir string) (*Gateway, error) {
	assetsDir := filepath.Join(dataDir, "assets")
	if err := os.MkdirAll(assetsDir, 0755); err != nil {
		return nil, err
	}
	return &Gateway{
		Store:     store,
		CDS:       cdsEng,
		AssetsDir: assetsDir,
		Client:    &http.Client{Timeout: 8 * time.Second},
	}, nil
}

func (g *Gateway) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/media/badge/{cid}/{orgFile}", g.handleOrgBadgeSVG)
	mux.HandleFunc("GET /stream/{cid}/teams/{tid}/desktop/{rest...}", g.handleTeamDesktopHLSProxy)
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir(g.AssetsDir))))
}

// handleOrgBadgeSVG generates a crisp SVG badge automatically when an organization/department has no uploaded PNG logo.
func (g *Gateway) handleOrgBadgeSVG(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	orgID := strings.TrimSuffix(r.PathValue("orgFile"), ".svg")
	var name string
	_ = g.Store.DB.QueryRow(`SELECT name FROM organizations WHERE contest_id = ? AND id = ?`, cid, orgID).Scan(&name)
	if name == "" {
		name = orgID
	}
	runes := []rune(name)
	monogram := string(runes)
	if len(runes) > 2 {
		monogram = string(runes[:2])
	}
	palette := []string{"#1D4ED8", "#047857", "#B91C1C", "#6D28D9", "#C2410C", "#0F766E"}
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	bg := palette[int(h.Sum32())%len(palette)]

	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="128" height="128" viewBox="0 0 128 128">
  <rect width="128" height="128" rx="24" fill="%s"/>
  <circle cx="64" cy="64" r="52" fill="none" stroke="#FFFFFF" stroke-opacity="0.28" stroke-width="3"/>
  <text x="64" y="74" font-family="Microsoft YaHei, sans-serif" font-size="36" font-weight="bold" fill="#FFFFFF" text-anchor="middle">%s</text>
</svg>`, bg, html.EscapeString(monogram))

	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(svg))
}

// handleTeamDesktopHLSProxy 为监考、档案和 ICPC Live 提供 /stream/:cid/teams/:tid/desktop/live.m3u8。
// 画面来自考试机出站推送到服务器的分片，服务器不再连接考试机（S-01）。
func (g *Gateway) handleTeamDesktopHLSProxy(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")
	rest := r.PathValue("rest")

	user, role := g.CDS.ResolveCaller(r)
	if user == "anonymous" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if subject := g.Store.ResolveSubject(user, cid); subject != nil {
		var room, org string
		err := g.Store.DB.QueryRow(`SELECT COALESCE(st.room_id,''), COALESCE(t.org_id,'') FROM teams t
            LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
            LEFT JOIN seats st ON st.id=sa.seat_id WHERE t.contest_id=? AND t.id=?`, cid, tid).Scan(&room, &org)
		if err != nil || !(subject.AllowsTarget("proctor.live", cid, room, org, tid) || subject.AllowsTarget("dossier.video", cid, room, org, tid)) {
			http.Error(w, "没有查看机位实时画面的权限", http.StatusForbidden)
			return
		}
	} else if role != "presAdmin" && role != "analyst" {
		w.WriteHeader(http.StatusForbidden)
		return
	}

	if strings.Contains(rest, "..") || strings.Contains(rest, "\\") {
		http.Error(w, "invalid stream segment path", http.StatusBadRequest)
		return
	}

	if g.LiveBuffer != nil && g.LiveBuffer(w, r, cid, tid, rest, user) {
		return
	}
	http.Error(w, "实时画面尚未就绪，请稍后重试", http.StatusNotFound)
}
