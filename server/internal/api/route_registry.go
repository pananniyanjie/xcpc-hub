package api

import (
	"net/http"
	"sort"
	"strings"
	"sync"

	"xcpc-hub/server/internal/storage"
)

// routeInfo describes one registered business route. The table is the single source of
// truth for the OpenAPI document (/api/openapi.json) and for the permission matrix tests.
type routeInfo struct {
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	Permissions []string `json:"permissions"` // empty = no login required
}

type routeRegistry struct {
	mu      sync.Mutex
	pending []string
	routes  []routeInfo
}

// notePendingPermissions is called by requireAnyPermission while routes are being registered.
// Go evaluates the handler argument before calling HandleFunc, so the next recorded route
// picks these permissions up.
func (s *Server) notePendingPermissions(perms []string) {
	s.routes.mu.Lock()
	s.routes.pending = append([]string(nil), perms...)
	s.routes.mu.Unlock()
}

// recordingMux registers handlers on the real mux and records them in the route table.
type recordingMux struct {
	mux *http.ServeMux
	reg *routeRegistry
}

func (m recordingMux) HandleFunc(pattern string, handler http.HandlerFunc) {
	method, path, _ := strings.Cut(pattern, " ")
	m.reg.mu.Lock()
	m.reg.routes = append(m.reg.routes, routeInfo{Method: method, Path: path, Permissions: m.reg.pending})
	m.reg.pending = nil
	m.reg.mu.Unlock()
	m.mux.HandleFunc(pattern, handler)
}

// RouteTable returns a copy of all registered business routes sorted by path and method.
func (s *Server) RouteTable() []routeInfo {
	s.routes.mu.Lock()
	out := append([]routeInfo(nil), s.routes.routes...)
	s.routes.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path == out[j].Path {
			return out[i].Method < out[j].Method
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// clicsPaths lists the standard CLICS 2023-06 read endpoints served by the CDS package.
var clicsPaths = []string{
	"/api", "/api/contests", "/api/contests/{cid}", "/api/contests/{cid}/state",
	"/api/contests/{cid}/teams", "/api/contests/{cid}/problems", "/api/contests/{cid}/organizations",
	"/api/contests/{cid}/groups", "/api/contests/{cid}/submissions", "/api/contests/{cid}/judgements",
	"/api/contests/{cid}/clarifications", "/api/contests/{cid}/awards", "/api/contests/{cid}/scoreboard",
	"/api/contests/{cid}/event-feed",
}

func permissionNames() map[string]string {
	names := map[string]string{}
	for _, p := range storage.AllPermissionDefinitions {
		names[p.Code] = p.Name
	}
	return names
}

func routeTag(path string) string {
	p := strings.TrimPrefix(path, "/api/v1/")
	p = strings.TrimPrefix(p, "contests/{cid}/")
	if i := strings.IndexByte(p, '/'); i >= 0 {
		p = p[:i]
	}
	if p == "" || strings.HasPrefix(p, "{") {
		return "contests"
	}
	return p
}

// buildOpenAPISpec generates the OpenAPI 3.1 document from the live route table.
func (s *Server) buildOpenAPISpec() map[string]interface{} {
	names := permissionNames()
	paths := map[string]map[string]interface{}{}
	for _, p := range clicsPaths {
		paths[p] = map[string]interface{}{"get": map[string]interface{}{
			"tags":      []string{"CLICS"},
			"summary":   "CLICS 2023-06 标准只读接口",
			"responses": map[string]interface{}{"200": map[string]string{"description": "OK"}},
		}}
	}
	for _, rt := range s.RouteTable() {
		op := map[string]interface{}{
			"tags":      []string{routeTag(rt.Path)},
			"responses": map[string]interface{}{"200": map[string]string{"description": "OK"}},
		}
		if len(rt.Permissions) == 0 {
			op["summary"] = "无需登录"
		} else {
			labels := make([]string, 0, len(rt.Permissions))
			for _, c := range rt.Permissions {
				if n := names[c]; n != "" {
					labels = append(labels, n+"（"+c+"）")
				} else {
					labels = append(labels, c)
				}
			}
			op["summary"] = "需要权限：" + strings.Join(labels, " 或 ")
			op["x-permissions"] = rt.Permissions
			op["security"] = []map[string][]string{{"BearerToken": {}}, {"BasicAuth": {}}}
			resp := op["responses"].(map[string]interface{})
			resp["401"] = map[string]string{"description": "未登录"}
			resp["403"] = map[string]string{"description": "无权限或超出机房 / 院校范围"}
		}
		if paths[rt.Path] == nil {
			paths[rt.Path] = map[string]interface{}{}
		}
		paths[rt.Path][strings.ToLower(rt.Method)] = op
	}
	return map[string]interface{}{
		"openapi": "3.1.0",
		"info": map[string]interface{}{
			"title":       "XCPC Hub API",
			"version":     "2.1.0",
			"description": "由服务端路由表自动生成。每个接口所需的权限码见 summary 与 x-permissions；权限定义见 GET /api/v1/permissions。",
		},
		"components": map[string]interface{}{
			"securitySchemes": map[string]interface{}{
				"BearerToken": map[string]string{"type": "http", "scheme": "bearer"},
				"BasicAuth":   map[string]string{"type": "http", "scheme": "basic"},
			},
		},
		"paths": paths,
	}
}
