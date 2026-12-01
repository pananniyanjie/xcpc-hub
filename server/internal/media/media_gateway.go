package media

import (
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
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

func normalizeHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if h, _, err := net.SplitHostPort(raw); err == nil {
		return strings.ToLower(h)
	}
	return strings.ToLower(strings.Trim(raw, "[]"))
}

func validateEdgeHLSURL(rawURL, registeredIP string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return errors.New("invalid edge HLS URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("edge HLS scheme must be http or https")
	}
	targetHost := strings.ToLower(u.Hostname())
	allowedHost := normalizeHost(registeredIP)
	if targetHost == "" || allowedHost == "" || targetHost != allowedHost {
		return errors.New("edge HLS host does not match registered device IP")
	}
	return nil
}

// handleTeamDesktopHLSProxy bridges edge exam-client HLS segments (/stream/:cid/teams/:tid/desktop/live.m3u8) for Web Proctor, CoachView, and ICPC Live v3.
func (g *Gateway) handleTeamDesktopHLSProxy(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")
	rest := r.PathValue("rest")

	user, role := g.CDS.ResolveCaller(r)
	if !cds.IsPrivilegedRole(role) && role != "coach" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	// Bind coach viewing strictly to their own organization's teams
	if role == "coach" {
		var coachOrg, teamOrg string
		_ = g.Store.DB.QueryRow(`SELECT COALESCE(org_id,'') FROM portal_users WHERE username = ?`, user).Scan(&coachOrg)
		_ = g.Store.DB.QueryRow(`SELECT COALESCE(org_id,'') FROM teams WHERE contest_id = ? AND id = ?`, cid, tid).Scan(&teamOrg)
		if coachOrg == "" || teamOrg == "" || coachOrg != teamOrg {
			http.Error(w, "coach forbidden from viewing other organization desktop stream", http.StatusForbidden)
			return
		}
	}

	if strings.Contains(rest, "..") || strings.Contains(rest, "\\") {
		http.Error(w, "invalid stream segment path", http.StatusBadRequest)
		return
	}

	var baseHLS, registeredIP string
	err := g.Store.DB.QueryRow(`
		SELECT COALESCE(d.hls_stream_url, ''), COALESCE(d.ip_addr, '')
		FROM seat_assignments sa
		JOIN devices d ON d.seat_id = sa.seat_id
		WHERE sa.contest_id = ? AND sa.team_id = ?
		LIMIT 1
	`, cid, tid).Scan(&baseHLS, &registeredIP)
	if err != nil || baseHLS == "" {
		http.Error(w, "edge HLS stream not active for team", http.StatusNotFound)
		return
	}

	// Replace trailing playlist filename with requested segment/playlist
	slashIdx := strings.LastIndex(baseHLS, "/")
	targetURL := baseHLS
	if slashIdx > 7 {
		targetURL = baseHLS[:slashIdx+1] + rest
	}

	if err := validateEdgeHLSURL(targetURL, registeredIP); err != nil {
		http.Error(w, "edge HLS origin rejected: "+err.Error(), http.StatusForbidden)
		return
	}

	// Pin redirect hops strictly to the same registered edge device IP (prevents redirect SSRF)
	pinnedClient := &http.Client{
		Timeout: g.Client.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return validateEdgeHLSURL(req.URL.String(), registeredIP)
		},
	}

	resp, err := pinnedClient.Get(targetURL)
	if err != nil {
		http.Error(w, "edge HLS unreachable: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Access-Control-Allow-Origin", "*")
	if strings.HasSuffix(rest, ".m3u8") {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	} else if strings.HasSuffix(rest, ".ts") {
		w.Header().Set("Content-Type", "video/mp2t")
	} else if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
