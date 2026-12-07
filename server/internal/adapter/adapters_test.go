package adapter

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/storage"
)

type testTransport func(*http.Request) (*http.Response, error)

func (transport testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestUpstreamReadsOpenFeedAndResumesFromLastEvent(t *testing.T) {
	const contestID = "live-test"
	const token = "run+/=&"
	runner, events := upstreamTestRunner(t, contestID)
	closeFirst := make(chan struct{})
	secondClosed := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		username, password, basic := req.BasicAuth()
		if req.URL.Path != "/api/icpc/contests/remote/event-feed" || req.URL.Query().Get("stream") != "true" ||
			!basic || username != "reader" || password != "fixture" {
			http.Error(w, "unexpected feed request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		switch req.URL.Query().Get("since_token") {
		case "":
			_, _ = fmt.Fprintln(w)
			writeTestRun(w, "first", token)
			w.(http.Flusher).Flush()
			select {
			case <-closeFirst:
				_, _ = io.WriteString(w, `{"token":"partial","type":"runs"`)
			case <-req.Context().Done():
			}
		case token:
			writeTestRun(w, "second", "next")
			w.(http.Flusher).Flush()
			<-req.Context().Done()
			close(secondClosed)
		default:
			http.Error(w, "unexpected cursor", http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	defer runner.Stop(contestID)

	runner.StartCLICSOrZJYYCOJ(contestID, "zjyycoj", upstream.URL+"/api/icpc/contests/remote", "reader", "fixture", 20*time.Millisecond)
	expectUpstreamRun(t, events, "first")
	close(closeFirst)
	expectUpstreamRun(t, events, "second")
	if statuses := runner.AllStatuses(); len(statuses) != 1 || statuses[0].FeedMode != FeedModeStream {
		t.Fatalf("open feed status = %+v", statuses)
	}
	runner.Stop(contestID)
	select {
	case <-secondClosed:
	case <-time.After(3 * time.Second):
		t.Fatal("stopping sync did not cancel the open feed")
	}
}

func TestUpstreamNegotiatesSnapshotAndRecoversExpiredCursor(t *testing.T) {
	for _, testCase := range []struct{ name, streamParam string }{
		{"standard request", ""},
		{"legacy snapshot", "false"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			const contestID = "snapshot-test"
			runner, events := upstreamTestRunner(t, contestID)
			var snapshots atomic.Int32
			var rejectedCursor atomic.Bool
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Query().Get("stream") != testCase.streamParam {
					http.Error(w, "unsupported stream parameter", http.StatusBadRequest)
					return
				}
				switch req.URL.Query().Get("since_token") {
				case "expired":
					rejectedCursor.Store(true)
					http.Error(w, "expired token", http.StatusBadRequest)
				case "":
					if snapshots.Add(1) == 1 {
						writeTestRun(w, "first", "expired")
					} else {
						writeTestRun(w, "fresh", "current")
					}
				}
			}))
			defer upstream.Close()
			defer runner.Stop(contestID)
			runner.StartCLICSOrZJYYCOJ(contestID, "domjudge", upstream.URL+"/api", "", "", 20*time.Millisecond)
			expectUpstreamRun(t, events, "first")
			expectUpstreamRun(t, events, "fresh")
			if !rejectedCursor.Load() || snapshots.Load() != 2 {
				t.Fatal("expected a rejected resume request followed by a fresh snapshot")
			}
			if statuses := runner.AllStatuses(); len(statuses) != 1 || statuses[0].FeedMode != FeedModePoll {
				t.Fatalf("snapshot feed status = %+v", statuses)
			}
		})
	}
}

func upstreamTestRunner(t *testing.T, contestID string) (*Runner, <-chan bus.FeedEvent) {
	t.Helper()
	store, err := storage.Open("sqlite", filepath.Join(t.TempDir(), "upstream.db"), "admin", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.DB.Exec(`INSERT INTO contests (id, name, created_at) VALUES (?, 'Streaming fixture', ?)`, contestID, time.Now().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	eventBus := bus.NewEventBus()
	id, events := eventBus.SubscribeFeed(contestID, 8)
	t.Cleanup(func() { eventBus.UnsubscribeFeed(id) })
	return NewRunner(cds.NewEngine(store, eventBus)), events
}

func writeTestRun(w http.ResponseWriter, id, token string) {
	_ = json.NewEncoder(w).Encode(bus.FeedEvent{
		Type: "runs", ID: &id, Token: token, Data: json.RawMessage(`{"judgement_id":"j1","ordinal":1}`),
	})
}

func expectUpstreamRun(t *testing.T, events <-chan bus.FeedEvent, want string) {
	t.Helper()
	select {
	case ev := <-events:
		if ev.Type != "runs" || ev.ID == nil || *ev.ID != want {
			t.Fatalf("expected run %q, got %+v", want, ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("did not receive run %q", want)
	}
}

func TestRestartUpstreamKeepsReplacementRunning(t *testing.T) {
	runner := NewRunner(nil)
	const contestID = "local-contest"
	t.Cleanup(func() { runner.Stop(contestID) })
	oldStarted := make(chan struct{})
	releaseOld := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseOld) }) }
	t.Cleanup(release)
	replacements := make(chan struct{}, 1)
	runner.client.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "old-oj.example" {
			close(oldStarted)
			<-req.Context().Done()
			<-releaseOld
			return nil, req.Context().Err()
		}
		select {
		case replacements <- struct{}{}:
		default:
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	wait := func(ch <-chan struct{}, message string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal(message)
		}
	}

	runner.StartCLICSOrZJYYCOJ(contestID, "domjudge", "http://old-oj.example/api", "", "", 50*time.Millisecond)
	wait(oldStarted, "old source did not start")
	runner.StartCLICSOrZJYYCOJ(contestID, "zjyycoj", "http://new-oj.example/api", "", "", 50*time.Millisecond)
	wait(replacements, "replacement source did not start")
	release()
	wait(replacements, "replacement stopped polling after the old request exited")
	if statuses := runner.AllStatuses(); len(statuses) != 1 || !statuses[0].Running || statuses[0].UpstreamType != "zjyycoj" || statuses[0].LastError != "" {
		t.Fatalf("replacement status = %+v", statuses)
	}
}
