package api

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// 录像导出（06 §5.3）：打包为 ZIP，内含
//   - 录像.mp4：服务器能找到 ffmpeg（PATH 或环境变量 XCPC_FFMPEG）时转封装生成，元数据写入导出人与时间；
//   - 否则 hls/index.m3u8 + 分片：可直接用 VLC 等播放器打开；
//   - 事件列表.txt：队伍、机位、录制时段、事件，以及导出水印（导出人、导出时间）。
// 每次导出写入操作日志。

func ffmpegPath() string {
	if p := strings.TrimSpace(os.Getenv("XCPC_FFMPEG")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return ""
}

// handleExportRecording GET /api/v1/contests/{cid}/teams/{tid}/recordings/{rid}/export
func (s *Server) handleExportRecording(w http.ResponseWriter, r *http.Request) {
	cid, tid, rid := r.PathValue("cid"), r.PathValue("tid"), r.PathValue("rid")
	var seat, trigger, start, backfill, end, status, evRaw string
	if err := s.Store.DB.QueryRow(`
		SELECT COALESCE(seat_code,''), trigger_type, start_time, backfill_from, end_time, status, COALESCE(events_json,'[]')
		FROM video_recordings WHERE id = ? AND contest_id = ? AND team_id = ?
	`, rid, cid, tid).Scan(&seat, &trigger, &start, &backfill, &end, &status, &evRaw); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "录像不存在"})
		return
	}
	recDir := filepath.Join(s.Cfg.DataDir, "recordings", safeSegment(cid), safeSegment(rid))
	segs := readSegIndex(recDir)
	if len(segs) == 0 {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "这段录像在服务器上没有画面（考试机尚未上传）"})
		return
	}
	var teamName string
	_ = s.Store.DB.QueryRow(`SELECT name FROM teams WHERE id = ? AND contest_id = ?`, tid, cid).Scan(&teamName)
	exporter := "未知"
	if subj := s.resolveRequestSubject(r); subj != nil {
		exporter = subj.DisplayName
		if subj.Username != "" && subj.Username != subj.DisplayName {
			exporter += "（" + subj.Username + "）"
		}
	}
	now := s.NTP.Now()
	watermark := fmt.Sprintf("导出人 %s · 导出时间 %s", exporter, now.Format("2006-01-02 15:04:05"))

	var evs []map[string]string
	_ = json.Unmarshal([]byte(evRaw), &evs)
	var info strings.Builder
	fmt.Fprintf(&info, "XCPC 竞赛助手 · 事件录像\r\n\r\n")
	fmt.Fprintf(&info, "参赛方：%s\r\n机位：%s\r\n录像编号：%s\r\n触发方式：%s\r\n", teamName, seat, rid, trigger)
	fmt.Fprintf(&info, "录制时段：%s 至 %s（含事件前回溯，回溯起点 %s）\r\n", start, end, backfill)
	fmt.Fprintf(&info, "画面实际覆盖：%s 至 %s，共 %d 个分片\r\n", time.UnixMilli(segs[0].StartMs).Format(time.RFC3339),
		time.UnixMilli(segs[len(segs)-1].StartMs+int64(segs[len(segs)-1].Dur*1000)).Format(time.RFC3339), len(segs))
	if status == "RECORDING" {
		info.WriteString("注意：导出时录像仍在录制，内容不完整。\r\n")
	}
	info.WriteString("\r\n事件：\r\n")
	if len(evs) == 0 {
		info.WriteString("  （无）\r\n")
	}
	for _, e := range evs {
		fmt.Fprintf(&info, "  %s  %s\r\n", e["time"], e["summary"])
	}
	fmt.Fprintf(&info, "\r\n%s\r\n本文件仅用于赛事纪律研判，请勿外传。\r\n", watermark)

	// 先尝试生成 MP4（转封装，不重新编码）
	var mp4 string
	if ff := ffmpegPath(); ff != "" {
		tmp, err := os.MkdirTemp("", "xcpc-rec-")
		if err == nil {
			defer os.RemoveAll(tmp)
			list := filepath.Join(tmp, "index.m3u8")
			pl := buildPlaylist(segs, false, 0, filepath.ToSlash(recDir)+"/")
			if os.WriteFile(list, []byte(pl), 0644) == nil {
				out := filepath.Join(tmp, "out.mp4")
				ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
				cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "file,crypto", "-allowed_extensions", "ALL",
					"-i", list, "-c", "copy", "-metadata", "title="+teamName+" "+seat+" "+rid, "-metadata", "comment="+watermark, "-movflags", "+faststart", out)
				if cmd.Run() == nil {
					mp4 = out
				}
				cancel()
			}
		}
	}

	name := fmt.Sprintf("录像-%s-%s-%s.zip", seat, teamName, now.Format("20060102-1504"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", attachName(name))
	zw := zip.NewWriter(w)
	addFile := func(zname, path string) {
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		dst, err := zw.CreateHeader(&zip.FileHeader{Name: zname, Method: zip.Store, Modified: now})
		if err == nil {
			_, _ = io.Copy(dst, f)
		}
	}
	if fw, err := zw.Create("事件列表.txt"); err == nil {
		_, _ = fw.Write([]byte("\ufeff" + info.String()))
	}
	if mp4 != "" {
		addFile("录像.mp4", mp4)
	} else {
		if fw, err := zw.Create("hls/index.m3u8"); err == nil {
			_, _ = fw.Write([]byte(buildPlaylist(segs, false, 0, "")))
		}
		for _, e := range segs {
			addFile("hls/"+e.Name, filepath.Join(recDir, e.Name))
		}
		if fw, err := zw.Create("说明.txt"); err == nil {
			_, _ = fw.Write([]byte("\ufeff服务器未安装 ffmpeg，未生成 MP4。\r\n用 VLC 等播放器打开 hls/index.m3u8 即可播放；也可在装有 ffmpeg 的电脑上执行：\r\nffmpeg -i hls/index.m3u8 -c copy 录像.mp4\r\n"))
		}
	}
	_ = zw.Close()
	format := "HLS"
	if mp4 != "" {
		format = "MP4"
	}
	s.auditFromReq(r, cid, "导出录像", "recording", rid, fmt.Sprintf("%s %s · %s", seat, teamName, format), "medium")
}
