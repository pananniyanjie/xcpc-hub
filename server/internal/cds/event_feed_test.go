package cds_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/storage"
)

const resolverFeedPath = "/api/contests/resolver-fixture/event-feed"

func newResolverFeed(t *testing.T) (*cds.Engine, *http.ServeMux) {
	t.Helper()
	store, err := storage.Open("sqlite", filepath.Join(t.TempDir(), "cds.db"), "admin", "admin123")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	store.DB.SetMaxOpenConns(1)
	engine := cds.NewEngine(store, bus.NewEventBus())
	mux := http.NewServeMux()
	engine.RegisterRoutes(mux)
	for _, stmt := range []string{
		`INSERT INTO contests (id, name, created_at, start_time, duration_sec, freeze_duration_sec, started_at, frozen_at, ended_at, finalized_at)
		 VALUES ('resolver-fixture', 'Resolver Fixture', '2026-12-07T10:00:00+08:00', '2026-12-07T10:00:00+08:00', 7200, 3600,
		 '2026-12-07T10:00:00+08:00', '2026-12-07T11:00:00+08:00', '2026-12-07T12:00:00+08:00', '2026-12-07T12:05:00+08:00')`,
		`INSERT INTO organizations (id, contest_id, name) VALUES ('school', 'resolver-fixture', 'Fixture School')`,
		`INSERT INTO groups (id, contest_id, name) VALUES ('participants', 'resolver-fixture', 'Participants')`,
		`INSERT INTO teams (id, contest_id, icpc_id, org_id, name) VALUES ('t1', 'resolver-fixture', 't1', 'school', 'Team One')`,
		`INSERT INTO problems (id, contest_id, label, name, test_data_count) VALUES ('p1', 'resolver-fixture', 'A', 'Problem A', 1)`,
	} {
		if _, err := store.DB.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return engine, mux
}

func TestEventFeedRepairsPartialHistory(t *testing.T) {
	engine, mux := newResolverFeed(t)
	for _, event := range []struct{ kind, data string }{
		{"submissions", `{"id":"s1","team_id":"t1","problem_id":"p1","language_id":"2","time":"2026-12-07T11:30:00+08:00","contest_time":"1:30:00.000"}`},
		{"judgements", `{"id":"j1","submission_id":"s1","judgement_type_id":"AC","start_time":"2026-12-07T11:30:00+08:00","start_contest_time":"1:30:00.000","end_time":"2026-12-07T11:30:01+08:00","end_contest_time":"1:30:01.000"}`},
	} {
		if err := engine.IngestUpstreamEvent("resolver-fixture", event.kind, nil, json.RawMessage(event.data)); err != nil {
			t.Fatal(err)
		}
	}

	var adminFeed string
	for _, privileged := range []bool{true, false, true} {
		req := httptest.NewRequest(http.MethodGet, resolverFeedPath+"?stream=false", nil)
		if privileged {
			req.SetBasicAuth("admin", "admin123")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.HasSuffix(rec.Body.String(), "\n") {
			t.Fatalf("invalid NDJSON response: status %d, body %q", rec.Code, rec.Body)
		}
		if privileged {
			if adminFeed != "" && adminFeed != rec.Body.String() {
				t.Fatal("reading the full feed again changed the event history")
			}
			adminFeed = rec.Body.String()
		}

		seen := make(map[string]bool)
		scanner := bufio.NewScanner(rec.Body)
		for scanner.Scan() {
			var event bus.FeedEvent
			if err := json.Unmarshal(scanner.Bytes(), &event); err != nil || event.Token == "" {
				t.Fatalf("invalid event %q: %v", scanner.Text(), err)
			}
			key := event.Type
			if event.ID != nil {
				key += "/" + *event.ID
			}
			seen[key] = true
			if key == "judgements/j1" && strings.Contains(string(event.Data), `"judgement_type_id":"AC"`) != privileged {
				t.Fatalf("unexpected judgement visibility for privileged=%t", privileged)
			}
			if key == "state" && !strings.Contains(string(event.Data), `"finalized":"2026-12-07T12:05:00+08:00"`) {
				t.Fatalf("state missing finalized timestamp: %s", event.Data)
			}
			if key == "state" && !strings.Contains(string(event.Data), `"end_of_updates":null`) {
				t.Fatalf("a contest that is still frozen cannot be done updating: %s", event.Data)
			}
			if key == "problems/p1" && !strings.Contains(string(event.Data), `"test_data_count":1`) {
				t.Fatalf("problem metadata missing test data count: %s", event.Data)
			}
		}
		if err := scanner.Err(); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"contest/resolver-fixture", "state", "groups/participants", "organizations/school", "teams/t1", "problems/p1", "languages/2", "judgement-types/AC", "submissions/s1", "judgements/j1"} {
			if !seen[key] {
				t.Errorf("feed missing %s", key)
			}
		}
	}
}

func TestEventFeedResumesInDatabaseOrder(t *testing.T) {
	engine, mux := newResolverFeed(t)
	initial := httptest.NewRecorder()
	mux.ServeHTTP(initial, httptest.NewRequest(http.MethodGet, resolverFeedPath+"?stream=false", nil))
	var last bus.FeedEvent
	scanner := bufio.NewScanner(initial.Body)
	for scanner.Scan() {
		if err := json.Unmarshal(scanner.Bytes(), &last); err != nil {
			t.Fatal(err)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if last.Token == "" {
		t.Fatal("missing initial cursor")
	}

	server := httptest.NewServer(mux)
	defer server.Close()
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get(server.URL + resolverFeedPath + "?since_token=" + last.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}

	// Exercise the case where the first committed row's bus notification was dropped.
	result, err := engine.Store.DB.Exec(`INSERT INTO clics_events (contest_id, token, event_type, entity_id, data_json, created_at)
		VALUES ('resolver-fixture', '', 'clarifications', 'earlier', '{"id":"earlier"}', '2026-12-07T12:06:00+08:00')`)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	id := "later"
	later, err := engine.AppendEvent("resolver-fixture", "clarifications", &id, map[string]string{"id": id}, false)
	if err != nil {
		t.Fatal(err)
	}

	scanner = bufio.NewScanner(resp.Body)
	for _, want := range []string{fmt.Sprintf("cds%d", seq), later.Token} {
		if !scanner.Scan() {
			t.Fatalf("missing %s: %v", want, scanner.Err())
		}
		var event bus.FeedEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil || event.Token != want {
			t.Fatalf("want %s, got %s: %v", want, scanner.Text(), err)
		}
	}

	foreign, err := engine.AppendEvent("other-contest", "state", nil, map[string]string{}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"invalid", foreign.Token, "cds999999"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, resolverFeedPath+"?stream=false&since_token="+token, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("token %q: want 400, got %d", token, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("%s?stream=false&since_id=%d", resolverFeedPath, seq), nil))
	var event bus.FeedEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &event); err != nil || event.Token != later.Token {
		t.Fatalf("legacy cursor did not resume at %s: %s (%v)", later.Token, rec.Body, err)
	}
}
