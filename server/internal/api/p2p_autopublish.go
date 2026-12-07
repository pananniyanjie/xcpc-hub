package api

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

func findExistingDir(candidates ...string) string {
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			return c
		}
	}
	return ""
}

func findExistingFile(candidates ...string) string {
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// packagedVersion 读取 packages/VERSION（发布脚本写入），没有时用默认版本号。
func packagedVersion(p string) string {
	dir := p
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		dir = filepath.Dir(p)
	}
	for _, f := range []string{filepath.Join(dir, "VERSION"), filepath.Join(dir, "..", "VERSION")} {
		if b, err := os.ReadFile(f); err == nil {
			if v := strings.TrimSpace(string(b)); v != "" {
				return v
			}
		}
	}
	return "2.1.0"
}

func copyDirFiltered(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0755)
		}
		lower := strings.ToLower(filepath.ToSlash(rel))
		if strings.Contains(lower, "__pycache__") ||
			strings.HasPrefix(lower, "tests") ||
			strings.HasPrefix(lower, "data/") ||
			strings.HasSuffix(lower, ".pyc") ||
			strings.HasSuffix(lower, ".db") ||
			strings.HasSuffix(lower, ".log") {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

// AutoPublishBuiltinPackages scans workspace client directories on startup and publishes
// signed CAS P2P manifests for any role that has not been published yet, so xcpc-launcher.exe
// can pull and run balloon-client / print-client / screen-client / command-client / exam-client out of the box.
func (s *Server) AutoPublishBuiltinPackages() {
	stageRoot := filepath.Join(s.Cfg.DataDir, "_p2p_stage")
	_ = os.MkdirAll(stageRoot, 0755)

	// 0. 发布包自带的客户端成品（服务端同目录 packages/）：优先于源码目录。
	//    启动器通过环境变量 XCPC_SERVER_URL / XCPC_CONTEST_ID / XCPC_ROOM_ID / XCPC_STAFF_TOKEN 把连接信息交给客户端。
	//    同一版本只发布一次：重复发布会刷新发布时间，把管理员在“客户端分发”页上传的新版本顶掉。
	printerDone, examDone := false, false
	published := func(appID, version string) bool {
		var n int
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM cas_manifests WHERE app_id = ? AND version = ?`, appID, version).Scan(&n)
		return n > 0
	}
	if exe := findExistingFile(releasePaths(filepath.Join("packages", "printer", "XCPC-Printer.exe"))...); exe != "" {
		for _, spec := range []struct{ appID, mode string }{{"balloon-client", "balloon_printer"}, {"print-client", "code_printer"}} {
			if published(spec.appID, packagedVersion(exe)) {
				printerDone = true
				continue
			}
			stageDir := filepath.Join(stageRoot, spec.appID)
			_ = os.RemoveAll(stageDir)
			_ = os.MkdirAll(stageDir, 0755)
			if err := copyFile(exe, filepath.Join(stageDir, "XCPC-Printer.exe")); err != nil {
				log.Printf("[P2P] 准备打印站发布包失败：%v", err)
				continue
			}
			launchBat := "@echo off\r\nchcp 65001 >nul\r\ncd /d \"%~dp0\"\r\nset XCPC_PRINTER_MODE=" + spec.mode + "\r\n\"%~dp0XCPC-Printer.exe\" --mode " + spec.mode + " %*\r\nexit /b %ERRORLEVEL%\r\n"
			_ = os.WriteFile(filepath.Join(stageDir, "launch.bat"), []byte(launchBat), 0755)
			if mf, err := s.P2PMgr.PublishDirectory(spec.appID, packagedVersion(exe), "windows-amd64", "launch.bat", stageDir); err == nil {
				log.Printf("[P2P] 已发布随包客户端 %s v%s（%d 个文件）", mf.AppID, mf.Version, len(mf.Files))
				printerDone = true
			} else {
				log.Printf("[P2P] 发布 %s 失败：%v", spec.appID, err)
			}
		}
	}
	if dir := findExistingDir(releasePaths(filepath.Join("packages", "exam-client"))...); dir != "" {
		if _, err := os.Stat(filepath.Join(dir, "XCPC-Exam.exe")); err == nil && published("exam-client", packagedVersion(dir)) {
			examDone = true
		} else if err == nil {
			if mf, err := s.P2PMgr.PublishDirectory("exam-client", packagedVersion(dir), "windows-amd64", "XCPC-Exam.exe", dir); err == nil {
				log.Printf("[P2P] 已发布随包客户端 %s v%s（%d 个文件）", mf.AppID, mf.Version, len(mf.Files))
				examDone = true
			} else {
				log.Printf("[P2P] 发布考试端失败：%v", err)
			}
		}
	}

	// 1. Python Balloon & Code Printer Client (balloon-client & print-client)（开发环境：源码目录）
	if pySrc := findExistingDir(
		filepath.Join("clients", "balloon-printer"),
		filepath.Join("..", "clients", "balloon-printer"),
		filepath.Join("..", "..", "clients", "balloon-printer"),
	); pySrc != "" && !printerDone {
		for _, spec := range []struct {
			appID string
			mode  string
			entry string
		}{
			{"balloon-client", "balloon_printer", "balloon_client.py"},
			{"print-client", "code_printer", "print_client.py"},
		} {
			stageDir := filepath.Join(stageRoot, spec.appID)
			_ = os.RemoveAll(stageDir)
			if err := copyDirFiltered(pySrc, stageDir); err == nil {
				launchBat := "@echo off\r\nchcp 65001 >nul\r\ncd /d \"%~dp0\"\r\npython " + spec.entry + " --server \"%XCPC_SERVER_URL%\" --contest \"%XCPC_CONTEST_ID%\" --room \"%XCPC_ROOM_ID%\" --client-id \"%XCPC_CLIENT_ID%\" --token \"%XCPC_STAFF_TOKEN%\" %*\r\nexit /b %ERRORLEVEL%\r\n"
				_ = os.WriteFile(filepath.Join(stageDir, "launch.bat"), []byte(launchBat), 0755)
				if mf, err := s.P2PMgr.PublishDirectory(spec.appID, "2.1.0", "windows-amd64", "launch.bat", stageDir); err == nil {
					log.Printf("[P2P] Auto-published %s v%s (%d files)", mf.AppID, mf.Version, len(mf.Files))
				}
			}
		}
	}

	// 2. Web Kiosk Roles (screen-client, command-client, live-client)
	for _, webRole := range []struct {
		appID string
		route string
	}{
		{"screen-client", "/screen"},
		{"command-client", "/screen/command"},
		{"live-client", "/screen?scene=resolver"},
	} {
		stageDir := filepath.Join(stageRoot, webRole.appID)
		_ = os.RemoveAll(stageDir)
		_ = os.MkdirAll(stageDir, 0755)
		launchBat := "@echo off\r\nchcp 65001 >nul\r\nset TARGET=%XCPC_SERVER_URL%" + webRole.route + "\r\necho [XCPC-Hub] Opening %TARGET% ...\r\nstart \"\" msedge --app=\"%TARGET%\" --start-fullscreen 2>nul || start \"\" \"%TARGET%\"\r\n"
		_ = os.WriteFile(filepath.Join(stageDir, "launch.bat"), []byte(launchBat), 0755)
		if mf, err := s.P2PMgr.PublishDirectory(webRole.appID, "2.1.0", "windows-amd64", "launch.bat", stageDir); err == nil {
			log.Printf("[P2P] Auto-published %s v%s (%d files)", mf.AppID, mf.Version, len(mf.Files))
		}
	}

	// 3. Exam Client wrapper
	if examSrc := findExistingDir(
		filepath.Join("clients", "exam-client", "app"),
		filepath.Join("..", "clients", "exam-client", "app"),
		filepath.Join("..", "..", "clients", "exam-client", "app"),
	); examSrc != "" && !examDone {
		absExam, _ := filepath.Abs(examSrc)
		stageDir := filepath.Join(stageRoot, "exam-client")
		_ = os.RemoveAll(stageDir)
		_ = os.MkdirAll(stageDir, 0755)
		launchBat := "@echo off\r\nchcp 65001 >nul\r\ncd /d \"" + absExam + "\"\r\nif exist \"node_modules\\electron\\dist\\electron.exe\" (\r\n  \"node_modules\\electron\\dist\\electron.exe\" . %*\r\n) else (\r\n  echo [XCPC-Hub] Electron runtime not found in " + absExam + "\r\n  pause\r\n)\r\n"
		_ = os.WriteFile(filepath.Join(stageDir, "launch.bat"), []byte(launchBat), 0755)
		if mf, err := s.P2PMgr.PublishDirectory("exam-client", "2.1.0", "windows-amd64", "launch.bat", stageDir); err == nil {
			log.Printf("[P2P] Auto-published %s v%s (%d files)", mf.AppID, mf.Version, len(mf.Files))
		}
	}
}
