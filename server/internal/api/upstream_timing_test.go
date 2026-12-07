package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTimingFromNDJSON(t *testing.T) {
	feed := `{"type":"contest","id":null,"data":{"duration":"4:00:00.000","penalty_time":20,"scoreboard_freeze_duration":"1:00:00.000","name":"新生赛","start_time":"2025-11-21T12:30:00.000+08:00"}}
{"type":"problems","id":null,"data":[{"id":"1","label":"A"}]}
{"type":"state","id":null,"data":{"started":"2025-11-21T12:30:00.000+08:00","frozen":"2025-11-21T15:30:00.000+08:00","ended":"2025-11-21T16:30:00.000+08:00"}}`
	got := timingFromNDJSON(strings.NewReader(feed))
	if got.Name != "新生赛" || got.StartTime != "2025-11-21T12:30:00+08:00" || got.DurationSec != 14400 || got.FreezeSec != 3600 || got.PenaltyMinutes != 20 || got.Ended == "" {
		t.Fatalf("%+v", got)
	}
	// 用户提供的真实事件文件（存在时）
	if p := os.Getenv("XCPC_FEED"); p != "" {
		f, err := os.Open(p)
		if err == nil {
			defer f.Close()
			t.Logf("real feed: %+v", timingFromNDJSON(f))
		}
	}
}

func TestUpstreamTimingRefreshesScreens(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	cid := "timing_screen"
	base := "/api/v1/contests/" + cid
	admin := srv.Store.AdminToken()
	now := srv.NTP.Now()
	newStart := now.Add(5 * time.Minute).Format(time.RFC3339)
	oldStart := now.Add(time.Hour).Format(time.RFC3339)
	if _, err := srv.Store.DB.Exec(`INSERT INTO contests (id, name, start_time, created_at) VALUES (?, 'Timing', ?, ?)`, cid, oldStart, now.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	oj := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/contests/upstream-contest":
			respondJSON(w, http.StatusOK, map[string]any{
				"start_time": newStart, "duration": "3:00:00", "scoreboard_freeze_duration": "0:30:00", "penalty_time": 10,
			})
		case "/api/contests/upstream-contest/state":
			respondJSON(w, http.StatusOK, map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(oj.Close)
	checkScreen := func(path, start string) {
		t.Helper()
		rec, screen := doReqJSON(t, mux, http.MethodGet, base+path, admin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d: %s", path, rec.Code, rec.Body.String())
		}
		contest := screen["contest"].(map[string]any)
		if contest["start_time"] != start {
			t.Fatalf("%s start = %v, want %v", path, contest["start_time"], start)
		}
		if start == newStart && (contest["duration_sec"] != float64(10800) || contest["freeze_duration_sec"] != float64(1800)) {
			t.Fatalf("%s timing = %v", path, contest)
		}
	}
	rec, timing := doReqJSON(t, mux, http.MethodPost, base+"/upstream/timing", admin, map[string]any{
		"base_url": oj.URL + "/api", "ext_contest_id": "upstream-contest",
	})
	if rec.Code != http.StatusOK || timing["start_time"] != newStart {
		t.Fatalf("read OJ timing = %d %v", rec.Code, timing)
	}
	checkScreen("/screen/venue", oldStart)

	sub, events := srv.Bus.SubscribeSystem(8)
	t.Cleanup(func() { srv.Bus.UnsubscribeSystem(sub) })
	rec, _ = doReqJSON(t, mux, http.MethodPut, base, admin, map[string]any{
		"start_time": timing["start_time"], "duration_sec": timing["duration_sec"],
		"freeze_duration_sec": timing["freeze_duration_sec"], "penalty_minutes": timing["penalty_minutes"],
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("save OJ timing = %d %s", rec.Code, rec.Body.String())
	}
	select {
	case ev := <-events:
		payload, _ := ev.Payload.(map[string]string)
		if ev.ContestID != cid || ev.Topic != "screen" || payload["event"] != "contest_timing_updated" {
			t.Fatalf("unexpected screen refresh event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("screens did not receive a timing refresh event")
	}
	checkScreen("/screen/venue", newStart)
	checkScreen("/screen/command", newStart)
	_, control := doReqJSON(t, mux, http.MethodGet, base+"/screen-control", admin, nil)
	if control["stage"] != "countdown" {
		t.Fatalf("screen rundown stage = %v", control["stage"])
	}
}
