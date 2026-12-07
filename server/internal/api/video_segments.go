package api

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 视频分片索引：每个目录（直播缓冲 / 某段录像）下一个 index.jsonl，记录分片名、时长和开始时间（服务器时间）。
// 直播与录像播放列表都由服务器按索引生成，不使用考试机上传的播放列表。

type segEntry struct {
	Name    string  `json:"n"`
	Dur     float64 `json:"d"`
	StartMs int64   `json:"t"`
}

var segIndexMu sync.Mutex

func segFromRequest(name, durH, startH string, now time.Time) segEntry {
	d, _ := strconv.ParseFloat(durH, 64)
	if d <= 0 || d > 30 {
		d = 2
	}
	t, _ := strconv.ParseInt(startH, 10, 64)
	// 开始时间缺失或明显不合理时用接收时间估算
	if t <= 0 || math.Abs(float64(t-now.UnixMilli())) > float64(24*time.Hour/time.Millisecond) {
		t = now.UnixMilli() - int64(d*1000)
	}
	return segEntry{Name: name, Dur: d, StartMs: t}
}

func appendSegIndex(dir string, e segEntry) {
	segIndexMu.Lock()
	defer segIndexMu.Unlock()
	f, err := os.OpenFile(filepath.Join(dir, "index.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	_, _ = f.Write(append(b, '\n'))
}

// readSegIndex 返回按开始时间排序、去重后的分片。
func readSegIndex(dir string) []segEntry {
	segIndexMu.Lock()
	f, err := os.Open(filepath.Join(dir, "index.jsonl"))
	if err != nil {
		segIndexMu.Unlock()
		return nil
	}
	m := map[string]segEntry{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e segEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Name != "" {
			m[e.Name] = e
		}
	}
	f.Close()
	segIndexMu.Unlock()
	out := make([]segEntry, 0, len(m))
	for _, e := range m {
		if _, err := os.Stat(filepath.Join(dir, e.Name)); err == nil {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartMs == out[j].StartMs {
			return out[i].Name < out[j].Name
		}
		return out[i].StartMs < out[j].StartMs
	})
	return out
}

// pruneLiveDir 删除直播缓冲中超过 keep 的旧分片，并重写索引。
func pruneLiveDir(dir string, keep time.Duration, now time.Time) {
	segs := readSegIndex(dir)
	cut := now.Add(-keep).UnixMilli()
	kept := []segEntry{}
	for _, e := range segs {
		if e.StartMs < cut {
			_ = os.Remove(filepath.Join(dir, e.Name))
		} else {
			kept = append(kept, e)
		}
	}
	if len(kept) == len(segs) {
		return
	}
	segIndexMu.Lock()
	defer segIndexMu.Unlock()
	var sb strings.Builder
	for _, e := range kept {
		b, _ := json.Marshal(e)
		sb.Write(b)
		sb.WriteByte('\n')
	}
	_ = os.WriteFile(filepath.Join(dir, "index.jsonl"), []byte(sb.String()), 0644)
}

// buildPlaylist 生成 HLS 播放列表。live=true 时只列最后 n 段（滑动窗口）；否则为完整点播列表。
func buildPlaylist(segs []segEntry, live bool, n int, urlPrefix string) string {
	if live && len(segs) > n {
		segs = segs[len(segs)-n:]
	}
	maxDur := 2.0
	for _, e := range segs {
		if e.Dur > maxDur {
			maxDur = e.Dur
		}
	}
	var sb strings.Builder
	sb.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	fmt.Fprintf(&sb, "#EXT-X-TARGETDURATION:%d\n", int(math.Ceil(maxDur)))
	seq := 0
	if len(segs) > 0 {
		// 用开始时间（每 2 秒一个序号）作为媒体序号，保证滑动窗口单调递增
		seq = int(segs[0].StartMs / 2000)
	}
	fmt.Fprintf(&sb, "#EXT-X-MEDIA-SEQUENCE:%d\n", seq)
	if !live {
		sb.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
	}
	var prevEnd int64
	for i, e := range segs {
		if i > 0 && e.StartMs-prevEnd > 3000 {
			sb.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&sb, "#EXT-X-PROGRAM-DATE-TIME:%s\n", time.UnixMilli(e.StartMs).Format("2006-01-02T15:04:05.000Z07:00"))
		fmt.Fprintf(&sb, "#EXTINF:%.3f,\n%s%s\n", e.Dur, urlPrefix, e.Name)
		prevEnd = e.StartMs + int64(e.Dur*1000)
	}
	if !live {
		sb.WriteString("#EXT-X-ENDLIST\n")
	}
	return sb.String()
}

// playerTimeline 返回播放器需要的录像窗口与事件（B-05）。录像只列出服务器上确实有画面的时间段。
func (s *Server) playerTimeline(cid, teamID, viewer string) ([]map[string]any, []map[string]any) {
	recs := []map[string]any{}
	rows, err := s.Store.DB.Query(`SELECT id, trigger_type, status, start_time, end_time, events_json FROM video_recordings WHERE contest_id = ? AND team_id = ? ORDER BY start_time`, cid, teamID)
	if err == nil {
		type rec struct{ id, trig, status, start, end, evs string }
		list := []rec{}
		for rows.Next() {
			var x rec
			if rows.Scan(&x.id, &x.trig, &x.status, &x.start, &x.end, &x.evs) == nil {
				list = append(list, x)
			}
		}
		rows.Close()
		for _, x := range list {
			segs := readSegIndex(filepath.Join(s.Cfg.DataDir, "recordings", safeSegment(cid), safeSegment(x.id)))
			var evs []map[string]string
			_ = json.Unmarshal([]byte(x.evs), &evs)
			item := map[string]any{"id": x.id, "trigger_type": x.trig, "status": x.status, "start": x.start, "end": x.end, "events": evs, "has_media": len(segs) > 0}
			if len(segs) > 0 {
				last := segs[len(segs)-1]
				tok := s.signWatchToken(watchClaims{ContestID: cid, TeamID: teamID, Viewer: viewer, Role: "proctor", RecID: x.id, Exp: time.Now().Add(30 * time.Minute).Unix()})
				item["media_start"] = time.UnixMilli(segs[0].StartMs).Format(time.RFC3339Nano)
				item["media_end"] = time.UnixMilli(last.StartMs + int64(last.Dur*1000)).Format(time.RFC3339Nano)
				item["watch_url"] = fmt.Sprintf("/api/v1/media/watch/%s/index.m3u8", tok)
			}
			recs = append(recs, item)
		}
	}
	events := []map[string]any{}
	if rows, err := s.Store.DB.Query(`SELECT id, severity, title, created_at FROM proctor_alerts WHERE contest_id = ? AND team_id = ? ORDER BY created_at`, cid, teamID); err == nil {
		for rows.Next() {
			var id, sev, title, at string
			if rows.Scan(&id, &sev, &title, &at) == nil {
				events = append(events, map[string]any{"id": id, "severity": sev, "label": title, "at": at})
			}
		}
		rows.Close()
	}
	return recs, events
}
