package api

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"xcpc-hub/server/internal/storage"
)

type WorkerAppSpec struct {
	AppID                string   `json:"app_id"`
	RequiresWorkerAuth   bool     `json:"requires_worker_auth"`
	AllowedRoles         []string `json:"allowed_roles"`
	DefaultProvisionRole string   `json:"default_provision_role"`
	RoleFlag             string   `json:"role_flag"`
}

func GetWorkerAppSpec(appID string) (WorkerAppSpec, bool) {
	switch strings.TrimSpace(appID) {
	case "balloon-printer": // 公开下载页的旧名称，等同气球打印站
		return GetWorkerAppSpec("balloon-client")
	case "launcher":
		return WorkerAppSpec{AppID: "launcher", RequiresWorkerAuth: false, RoleFlag: "exam-client"}, true
	case "exam-client":
		return WorkerAppSpec{AppID: "exam-client", RequiresWorkerAuth: false, RoleFlag: "exam-client"}, true
	case "balloon-client":
		return WorkerAppSpec{
			AppID: "balloon-client", RequiresWorkerAuth: true,
			AllowedRoles: []string{"admin", "staff", "balloon"}, DefaultProvisionRole: "balloon", RoleFlag: "balloon-client",
		}, true
	case "print-client":
		return WorkerAppSpec{
			AppID: "print-client", RequiresWorkerAuth: true,
			AllowedRoles: []string{"admin", "staff", "balloon"}, DefaultProvisionRole: "balloon", RoleFlag: "print-client",
		}, true
	case "screen-client":
		return WorkerAppSpec{
			AppID: "screen-client", RequiresWorkerAuth: true,
			AllowedRoles: []string{"admin", "staff", "presAdmin", "presentation"}, DefaultProvisionRole: "presentation", RoleFlag: "screen-client",
		}, true
	case "live-client":
		return WorkerAppSpec{
			AppID: "live-client", RequiresWorkerAuth: true,
			AllowedRoles: []string{"admin", "staff", "presAdmin", "presentation"}, DefaultProvisionRole: "presentation", RoleFlag: "live-client",
		}, true
	case "command-client":
		return WorkerAppSpec{
			AppID: "command-client", RequiresWorkerAuth: true,
			AllowedRoles: []string{"admin", "staff", "presAdmin", "proctor"}, DefaultProvisionRole: "proctor", RoleFlag: "command-client",
		}, true
	default:
		return WorkerAppSpec{}, false
	}
}

func RoleAllowedForWorkerApp(role, appID string) bool {
	spec, ok := GetWorkerAppSpec(appID)
	if !ok {
		return false
	}
	if !spec.RequiresWorkerAuth {
		return true
	}
	r := strings.TrimSpace(role)
	for _, allowed := range spec.AllowedRoles {
		if strings.EqualFold(r, allowed) {
			return true
		}
	}
	return false
}

// releaseRoots 返回查找随包文件的基准目录：服务端程序所在目录优先（双击 exe 或从其他目录启动时工作目录不可靠），其次是当前工作目录。
func releaseRoots() []string {
	var roots []string
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		roots = append(roots, filepath.Dir(exe))
	}
	roots = append(roots, ".")
	return roots
}

// releasePaths 把相对路径展开到每个基准目录下。
func releasePaths(rel ...string) []string {
	var out []string
	for _, root := range releaseRoots() {
		for _, r := range rel {
			out = append(out, filepath.Join(root, r))
		}
	}
	return out
}

func locateLauncherBinary() (string, []byte) {
	candidates := []string{}
	if envBin := strings.TrimSpace(os.Getenv("XCPC_LAUNCHER_BIN")); envBin != "" {
		candidates = append(candidates, envBin)
	}
	candidates = append(candidates, releasePaths(
		filepath.Join("bin", "xcpc-launcher.exe"),
		"xcpc-launcher.exe",
		filepath.Join("..", "launcher", "xcpc-launcher.exe"),
		filepath.Join("..", "bin", "xcpc-launcher.exe"),
		filepath.Join("clients", "launcher", "target", "x86_64-pc-windows-gnu", "release", "xcpc-launcher.exe"),
		filepath.Join("..", "clients", "launcher", "target", "x86_64-pc-windows-gnu", "release", "xcpc-launcher.exe"),
		filepath.Join("clients", "launcher", "target", "release", "xcpc-launcher.exe"),
		filepath.Join("..", "clients", "launcher", "target", "release", "xcpc-launcher.exe"),
	)...)
	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			return filepath.Base(p), data
		}
	}
	return "", nil
}

func randomHexShort(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) provisionScopedWorkerAccount(appID, role, contestID, roomID string) (string, string, error) {
	shortApp := strings.TrimSuffix(appID, "-client")
	username := fmt.Sprintf("wk_%s_%s", shortApp, randomHexShort(3))
	password := "WK-" + strings.ToUpper(randomHexShort(6))
	tok := storage.GenerateSecureToken()
	uid := "usr_" + username
	scopes := []string{}
	if strings.TrimSpace(roomID) != "" {
		scopes = append(scopes, strings.TrimSpace(roomID))
	}
	scopesJSON, _ := json.Marshal(scopes)
	displayName := fmt.Sprintf("工作机自动凭证 (%s)", appID)
	_, err := s.Store.DB.Exec(`
		INSERT INTO portal_users (id, username, password_hash, role, contest_id, org_id, team_id, room_scopes, api_token, display_name, created_at)
		VALUES (?, ?, ?, ?, ?, '', '', ?, ?, ?, ?)
	`, uid, username, storage.HashPassword(password), role, contestID, string(scopesJSON), tok, displayName, time.Now().Format(time.RFC3339))
	if err != nil {
		return "", "", err
	}
	s.bindWorkerRole(uid, role, contestID, string(scopesJSON))
	return username, password, nil
}

// handleClientAdminPin GET /api/v1/contests/{cid}/client-admin-pin —— 打印站、气球端等工作机读取全局统一维护口令。
// 若赛事不存在返回 404；已配置全局统一维护口令时优先返回全局口令并附带 SHA-256 校验摘要。
func (s *Server) handleClientAdminPin(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var exists int
	if err := s.Store.DB.QueryRow(`SELECT COUNT(*) FROM contests WHERE id = ?`, cid).Scan(&exists); err != nil || exists == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	pin, updatedAt := s.getGlobalMaintenancePin(cid)
	respondJSON(w, http.StatusOK, map[string]string{
		"client_admin_pin": pin,
		"pin_sha256":       HashMaintenancePin(pin),
		"updated_at":       updatedAt,
	})
}

// workerRoleID 工作机自动凭证的旧角色 → 权限角色。
// 只写 portal_users.role 而没有 user_role_bindings 时，账号能登录但没有任何权限（所有接口 403）。
func workerRoleID(legacy string) string {
	switch legacy {
	case "balloon":
		return "role_balloon_coord" // 打印站需要拉取 / 标记已打印 / 暂停打印 / 代码打印
	case "presentation", "presAdmin":
		return "role_broadcast_dir"
	case "proctor":
		return "role_proctor"
	}
	return ""
}

func (s *Server) bindWorkerRole(uid, legacy, contestID, roomsJSON string) {
	rid := workerRoleID(legacy)
	if rid == "" {
		return
	}
	if roomsJSON == "" {
		roomsJSON = "[]"
	}
	_, _ = s.Store.DB.Exec(`INSERT INTO user_role_bindings (id, user_id, role_id, contest_id, room_ids, org_ids, team_ids, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, '[]', '[]', 'worker', ?)`, "urb_"+uid, uid, rid, contestID, roomsJSON, time.Now().Format(time.RFC3339))
}

// backfillWorkerBindings 修复旧版本签发的工作机凭证（wk_ 开头、没有任何角色绑定）。
func (s *Server) backfillWorkerBindings() {
	rows, err := s.Store.DB.Query(`SELECT id, role, COALESCE(contest_id,''), COALESCE(room_scopes,'[]') FROM portal_users
		WHERE SUBSTR(username,1,3) = 'wk_' AND NOT EXISTS (SELECT 1 FROM user_role_bindings b WHERE b.user_id = portal_users.id)`)
	if err != nil {
		return
	}
	var list [][4]string
	for rows.Next() {
		var v [4]string
		if rows.Scan(&v[0], &v[1], &v[2], &v[3]) == nil {
			list = append(list, v)
		}
	}
	rows.Close()
	for _, v := range list {
		s.bindWorkerRole(v[0], v[1], v[2], v[3])
	}
}

func sanitizeShellArg(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\"", "")
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "$", "")
	return strings.TrimSpace(s)
}

func (s *Server) handleDownloadBundleZip(w http.ResponseWriter, r *http.Request) {
	appID := strings.TrimSuffix(r.PathValue("appId"), ".zip")
	spec, ok := GetWorkerAppSpec(appID)
	if !ok {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未知的客户端类型：" + appID})
		return
	}
	appID = spec.AppID

	var req struct {
		ServerURL string `json:"server_url"`
		ContestID string `json:"contest_id"`
		RoomID    string `json:"room_id"`
		Username  string `json:"username"`
		Password  string `json:"password"`
	}
	if r.Method == http.MethodPost && r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	if req.ServerURL == "" {
		req.ServerURL = r.URL.Query().Get("server_url")
	}
	if req.ServerURL == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		req.ServerURL = fmt.Sprintf("%s://%s", scheme, r.Host)
	}
	if req.ContestID == "" {
		req.ContestID = r.URL.Query().Get("contest_id")
	}
	if req.RoomID == "" {
		req.RoomID = r.URL.Query().Get("room_id")
	}
	if req.Username == "" {
		req.Username = r.URL.Query().Get("username")
	}
	if req.Password == "" {
		req.Password = r.URL.Query().Get("password")
	}

	embeddedUser := ""
	embeddedPass := ""
	embeddedRole := ""

	if spec.RequiresWorkerAuth {
		if req.Username != "" && req.Password != "" {
			// Verify explicit worker username + password & role permission
			var dbRole string
			err := s.Store.DB.QueryRow(`
				SELECT role FROM portal_users WHERE username = ? AND password_hash = ?
			`, req.Username, storage.HashPassword(req.Password)).Scan(&dbRole)
			if err != nil {
				respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "工作机账号或密码错误，拒绝生成启动包"})
				return
			}
			if !RoleAllowedForWorkerApp(dbRole, appID) {
				respondJSON(w, http.StatusForbidden, map[string]string{
					"error": fmt.Sprintf("账号 [%s] 角色 (%s) 无权启动 %s，需要角色: %s", req.Username, dbRole, appID, strings.Join(spec.AllowedRoles, "/")),
				})
				return
			}
			embeddedUser = req.Username
			embeddedPass = req.Password
			embeddedRole = dbRole
		} else {
			// Check if caller is logged into the web portal with sufficient role permission
			_, callerRole := s.CDS.ResolveCaller(r)
			if callerRole == "" || callerRole == "public" {
				respondJSON(w, http.StatusUnauthorized, map[string]string{
					"error": "该工作机需要工作账号密码，请先在网页登录有权限的账号或填写工作账号密码后再下载启动包",
				})
				return
			}
			if !RoleAllowedForWorkerApp(callerRole, appID) {
				respondJSON(w, http.StatusForbidden, map[string]string{
					"error": fmt.Sprintf("当前登录角色 (%s) 无权下载 %s 启动包，需要角色: %s", callerRole, appID, strings.Join(spec.AllowedRoles, "/")),
				})
				return
			}
			// Auto-provision a minimal-privilege worker account scoped to this app so the script works out-of-the-box!
			u, p, err := s.provisionScopedWorkerAccount(appID, spec.DefaultProvisionRole, req.ContestID, req.RoomID)
			if err != nil {
				respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "签发工作机凭证失败: " + err.Error()})
				return
			}
			embeddedUser = u
			embeddedPass = p
			embeddedRole = spec.DefaultProvisionRole
		}
	}

	// 启动包的核心是启动器；找不到时直接报错，而不是下发一个无法运行的压缩包。
	// 放在身份校验之后，避免未授权请求探测服务端文件。
	launcherName, launcherBytes := locateLauncherBinary()
	if len(launcherBytes) == 0 {
		respondJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "服务端未找到启动器 xcpc-launcher.exe：请把它放到服务端程序同目录的 bin 文件夹（发布包已自带），或设置环境变量 XCPC_LAUNCHER_BIN",
		})
		return
	}

	serverURL := sanitizeShellArg(req.ServerURL)
	contestID := sanitizeShellArg(req.ContestID)
	roomID := sanitizeShellArg(req.RoomID)
	safeUser := sanitizeShellArg(embeddedUser)
	safePass := sanitizeShellArg(embeddedPass)

	// Build unified launch args
	var args []string
	args = append(args, fmt.Sprintf(`--server "%s"`, serverURL))
	args = append(args, fmt.Sprintf(`--role "%s"`, spec.RoleFlag))
	if contestID != "" {
		args = append(args, fmt.Sprintf(`--contest "%s"`, contestID))
	}
	if roomID != "" {
		args = append(args, fmt.Sprintf(`--room "%s"`, roomID))
	}
	if spec.RequiresWorkerAuth {
		args = append(args, fmt.Sprintf(`--username "%s"`, safeUser))
		args = append(args, fmt.Sprintf(`--password "%s"`, safePass))
	}
	argLine := strings.Join(args, " ")

	startBat := fmt.Sprintf("@echo off\r\nchcp 65001 >nul\r\ncd /d \"%%~dp0\"\r\nstart \"\" \"%%~dp0xcpc-launcher.exe\" %s %%*\r\n", argLine)
	vbsArgs := strings.ReplaceAll(argLine, `"`, `""`)
	startVbs := fmt.Sprintf("Set fso = CreateObject(\"Scripting.FileSystemObject\")\r\nSet sh = CreateObject(\"WScript.Shell\")\r\ndir = fso.GetParentFolderName(WScript.ScriptFullName)\r\nsh.CurrentDirectory = dir\r\nsh.Run \"\"\"\" & dir & \"\\xcpc-launcher.exe\"\" %s\", 0, False\r\n", vbsArgs)
	startSh := fmt.Sprintf("#!/usr/bin/env bash\nset -e\nDIR=\"$(cd \"$(dirname \"$0\")\" && pwd)\"\nexec \"$DIR/xcpc-launcher\" %s \"$@\"\n", argLine)

	authNote := "本端为考场客户机（无需附带工作账号密码，开机直连即可）。"
	if spec.RequiresWorkerAuth {
		authNote = fmt.Sprintf(
			"本端为受控工作机，启动脚本已内置工作账号 [%s]（权限角色：%s）。\n请勿将此压缩包分发给无关人员或参赛选手；如凭证泄露可在管理后台重置或删除该账号。",
			safeUser, embeddedRole,
		)
	}
	readme := fmt.Sprintf(
		"XCPC-Hub 一键启动包 (%s)\n========================================\n服务端地址: %s\n赛事 ID: %s\n机房 ID: %s\n\n使用说明:\n1. 解压本压缩包到目标机器本地目录。\n2. Windows 双击运行 start.bat；Linux/macOS 运行 chmod +x start.sh && ./start.sh。\n3. 启动器将自动校时并通过局域网 P2P 拉取最新客户端运行。\n\n安全提示:\n%s\n",
		appID, serverURL, contestID, roomID, authNote,
	)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	addTextFile := func(name, content string) error {
		fh := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()}
		if strings.HasSuffix(name, ".sh") {
			fh.SetMode(0755)
		}
		fw, err := zw.CreateHeader(fh)
		if err != nil {
			return err
		}
		_, err = fw.Write([]byte(content))
		return err
	}

	_ = addTextFile("start.bat", startBat)
	_ = addTextFile("start_silent.vbs", startVbs)
	_ = addTextFile("start.sh", startSh)
	_ = addTextFile("README.txt", readme)

	{
		_ = launcherName
		fh := &zip.FileHeader{Name: "xcpc-launcher.exe", Method: zip.Deflate, Modified: time.Now()} // 启动脚本固定调用这个文件名
		fh.SetMode(0755)
		if fw, err := zw.CreateHeader(fh); err == nil {
			_, _ = fw.Write(launcherBytes)
		}
	}

	_ = zw.Close()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="xcpc-%s-bundle.zip"`, appID))
	if safeUser != "" {
		w.Header().Set("X-Worker-Account", safeUser)
		w.Header().Set("X-Worker-Role", embeddedRole)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}
