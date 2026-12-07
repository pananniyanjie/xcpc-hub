package api

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var segToken string

func pushSeg(t *testing.T, mux http.Handler, path string, startMs int64) int {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader([]byte("TSDATA")))
	if segToken != "" {
		req.Header.Set("X-Device-Token", segToken)
	}
	req.Header.Set("X-Segment-Duration", "2.000")
	req.Header.Set("X-Segment-Start", strconv.FormatInt(startMs, 10))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code
}

func getBody(mux http.Handler, path string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestVideoPushAndBackfill(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	now := time.Now()
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at, exam_stage, coach_live_enabled, coach_live_delay_sec) VALUES ('cv', '视频杯', '` + now.Format(time.RFC3339) + `', 'RUNNING', 1, 60)`,
		`INSERT INTO rooms (id, name) VALUES ('R1', '一号机房')`,
		`INSERT INTO seats (id, room_id, seat_code) VALUES ('S1', 'R1', 'A01')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', 'cv', 'T1', '一队')`,
		`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES ('cv', 'S1', 'T1', '')`,
		`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, status, last_seen_at) VALUES ('pc1', 'exam', 'R1', 'S1', 'cv', 'online', '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	// 没有设备凭据的上传被拒绝（B-04）
	segToken = ""
	if c := pushSeg(t, mux, "/api/v1/media/push/cv/pc1/seg_000001.ts", 0); c != 401 {
		t.Fatalf("push without token = %d", c)
	}
	segToken = srv.issueDeviceToken("pc1", "cv")
	if segToken == "" || srv.issueDeviceToken("pc1", "cv") != "" {
		t.Fatal("device token must be issued exactly once")
	}
	defer func() { segToken = "" }()
	// 非法文件名（播放列表、路径穿越）拒绝
	if c := pushSeg(t, mux, "/api/v1/media/push/cv/pc1/live.m3u8", 0); c != 400 {
		t.Fatalf("m3u8 push = %d", c)
	}
	// 推送 2 分钟前到现在的分片
	base := now.Add(-2 * time.Minute).UnixMilli()
	for i := 0; i < 60; i++ {
		if c := pushSeg(t, mux, fmt.Sprintf("/api/v1/media/push/cv/pc1/seg_%06d.ts", i), base+int64(i)*2000); c != 200 {
			t.Fatalf("push %d = %d", i, c)
		}
	}
	// 监考视角：直播列表最后 6 段，带开始时间
	tok := srv.signWatchToken(watchClaims{ContestID: "cv", TeamID: "T1", Viewer: "p", Role: "proctor", Exp: now.Add(time.Minute).Unix()})
	code, pl := getBody(mux, "/api/v1/media/watch/"+tok+"/live.m3u8")
	if code != 200 || strings.Count(pl, "#EXTINF") != 6 || !strings.Contains(pl, "seg_000059.ts") || !strings.Contains(pl, "#EXT-X-PROGRAM-DATE-TIME") {
		t.Fatalf("live playlist %d:\n%s", code, pl)
	}
	if code, _ := getBody(mux, "/api/v1/media/watch/"+tok+"/seg_000059.ts"); code != 200 {
		t.Fatalf("segment = %d", code)
	}
	// 教练延迟 60 秒：最新分片不应出现
	ctok := srv.signWatchToken(watchClaims{ContestID: "cv", TeamID: "T1", Viewer: "c", Role: "coach", DelaySec: 60, Exp: now.Add(time.Minute).Unix()})
	_, cpl := getBody(mux, "/api/v1/media/watch/"+ctok+"/live.m3u8")
	if strings.Contains(cpl, "seg_000059.ts") || !strings.Contains(cpl, "seg_000029.ts") {
		t.Fatalf("delayed playlist:\n%s", cpl)
	}
	// 比赛结束后教练立即无法取画面（S-04）
	_, _ = db.Exec(`UPDATE contests SET exam_stage = 'ENDED_LOCKED' WHERE id = 'cv'`)
	if code, _ := getBody(mux, "/api/v1/media/watch/"+ctok+"/live.m3u8"); code != 403 {
		t.Fatalf("coach after end = %d", code)
	}

	// 事件录制 + 回溯：路径为 /backfill/{cid}/{clientId}/{recId}/{file}
	recID := srv.TriggerEventRecording("cv", "T1", "", "", "test", "测试事件")
	if c := pushSeg(t, mux, "/api/v1/media/backfill/cv/pc1/"+recID+"/seg_000010.ts", base+20000); c != 200 {
		t.Fatalf("backfill = %d", c)
	}
	segToken = srv.issueDeviceToken("other", "cv")
	if c := pushSeg(t, mux, "/api/v1/media/backfill/cv/other/"+recID+"/seg_000011.ts", base+22000); c != 403 {
		t.Fatalf("backfill by other device = %d", c)
	}
	if _, err := os.Stat(filepath.Join(srv.Cfg.DataDir, "recordings", "cv", recID, "seg_000010.ts")); err != nil {
		t.Fatal(err)
	}
	rtok := srv.signWatchToken(watchClaims{ContestID: "cv", TeamID: "T1", Viewer: "p", Role: "proctor", RecID: recID, Exp: now.Add(time.Minute).Unix()})
	code, rpl := getBody(mux, "/api/v1/media/watch/"+rtok+"/index.m3u8")
	if code != 200 || !strings.Contains(rpl, "seg_000010.ts") || !strings.Contains(rpl, "#EXT-X-ENDLIST") {
		t.Fatalf("recording playlist %d:\n%s", code, rpl)
	}
}
