package cds

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
)

const eventFeedBatchSize = 256

func (e *Engine) handleEventFeed(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	ctx := r.Context()
	query := r.URL.Query()
	stream := query.Get("stream") != "false"
	wroteResponse := false
	fail := func(err error) {
		if ctx.Err() != nil {
			return
		}
		log.Printf("CDS event feed for %q: %v", cid, err)
		if wroteResponse {
			// A finite download must fail if it stops before the requested range is sent.
			panic(http.ErrAbortHandler)
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not read event feed"})
	}

	if _, err := e.GetContestState(cid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
		} else {
			fail(err)
		}
		return
	}

	var lastSeq int64
	token := query.Get("since_token")
	if token == "" {
		token = query.Get("since_id")
		if token == "0" {
			token = ""
		}
	}
	if token != "" {
		seq, err := strconv.ParseInt(strings.TrimPrefix(token, "cds"), 10, 64)
		if err == nil && seq > 0 {
			err = e.Store.DB.QueryRowContext(ctx, `SELECT seq FROM clics_events WHERE contest_id = ? AND seq = ?`, cid, seq).Scan(&lastSeq)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				fail(err)
				return
			}
		}
		if lastSeq == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unknown event feed cursor"})
			return
		}
	}

	if lastSeq == 0 || stream {
		if err := e.EnsureEventFeedMetadata(cid); err != nil {
			fail(err)
			return
		}
	}

	_, role := e.ResolveCaller(r)
	privileged := IsPrivilegedRole(role)
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	var live <-chan bus.FeedEvent
	flusher, _ := w.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
			wroteResponse = true
		}
	}
	if stream {
		// The bus only wakes the reader. The database supplies every event and its order.
		id, ch := e.Bus.SubscribeFeed(cid, 1)
		live = ch
		defer e.Bus.UnsubscribeFeed(id)
	}

	sendPending := func() error {
		var throughSeq int64
		if err := e.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM clics_events WHERE contest_id = ?`, cid).Scan(&throughSeq); err != nil {
			return err
		}
		for lastSeq < throughSeq {
			events, err := e.readFeedBatch(ctx, cid, lastSeq, throughSeq)
			if err != nil {
				return err
			}
			if len(events) == 0 {
				break
			}
			frozen := false
			if !privileged {
				state, err := e.GetContestState(cid)
				if err != nil {
					return err
				}
				frozen = state["frozen"] != nil && state["thawed"] == nil
			}
			for _, ev := range events {
				ev = e.SanitizeEventForRole(cid, ev, role, frozen)
				line, err := json.Marshal(ev)
				if err != nil {
					return fmt.Errorf("event %s: %w", ev.Token, err)
				}
				wroteResponse = true
				if _, err := w.Write(append(line, '\n')); err != nil {
					return err
				}
				lastSeq = ev.Seq
			}
			if stream {
				flush()
			}
		}
		return nil
	}

	if err := sendPending(); err != nil {
		fail(err)
		return
	}
	if !stream {
		return
	}
	if !wroteResponse {
		flush()
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		heartbeat := false
		select {
		case <-ctx.Done():
			return
		case _, ok := <-live:
			if !ok {
				return
			}
		case <-keepalive.C:
			heartbeat = true
		}
		if err := sendPending(); err != nil {
			fail(err)
			return
		}
		if heartbeat {
			if _, err := w.Write([]byte("\n")); err != nil {
				return
			}
			flush()
		}
	}
}

func (e *Engine) readFeedBatch(ctx context.Context, cid string, afterSeq, throughSeq int64) ([]bus.FeedEvent, error) {
	rows, err := e.Store.DB.QueryContext(ctx, `
		SELECT seq, token, event_type, entity_id, data_json, is_frozen
		FROM clics_events WHERE contest_id = ? AND seq > ? AND seq <= ? ORDER BY seq LIMIT ?
	`, cid, afterSeq, throughSeq, eventFeedBatchSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := make([]bus.FeedEvent, 0, eventFeedBatchSize)
	for rows.Next() {
		ev := bus.FeedEvent{ContestID: cid}
		var id sql.NullString
		var data string
		var frozen int
		if err := rows.Scan(&ev.Seq, &ev.Token, &ev.Type, &id, &data, &frozen); err != nil {
			return nil, err
		}
		if id.Valid {
			ev.ID = &id.String
		}
		if ev.Token == "" {
			// Older rows can be visible before AppendEvent stores their derived token.
			ev.Token = fmt.Sprintf("cds%d", ev.Seq)
		}
		ev.Data = json.RawMessage(data)
		ev.IsFrozen = frozen == 1
		events = append(events, ev)
	}
	return events, rows.Err()
}

// EnsureEventFeedMetadata adds available metadata to feeds that started with a partial history.
func (e *Engine) EnsureEventFeedMetadata(cid string) error {
	e.feedBootstrapMu.Lock()
	defer e.feedBootstrapMu.Unlock()

	type objectKey struct{ kind, id string }
	present := make(map[objectKey]bool)
	problemCounts := make(map[string]*int64)
	rows, err := e.Store.DB.Query(`
		SELECT ev.event_type, COALESCE(ev.entity_id, ''),
		       CASE WHEN ev.event_type = 'problems' THEN ev.data_json ELSE '' END
		FROM clics_events ev
		JOIN (
			SELECT MAX(seq) AS seq FROM clics_events
			WHERE contest_id = ? AND event_type IN
				('contest', 'contests', 'state', 'judgement-types', 'languages', 'groups', 'organizations', 'problems', 'teams')
			GROUP BY event_type, entity_id
		) latest ON latest.seq = ev.seq
	`, cid)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key objectKey
		var data string
		if err := rows.Scan(&key.kind, &key.id, &data); err != nil {
			return err
		}
		switch key.kind {
		case "contest", "contests":
			key = objectKey{kind: "contest"}
		case "state":
			key.id = ""
		case "problems":
			var problem struct {
				TestDataCount *int64 `json:"test_data_count"`
			}
			if json.Unmarshal([]byte(data), &problem) == nil {
				problemCounts[key.id] = problem.TestDataCount
			}
		}
		present[key] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}

	if !present[objectKey{kind: "contest"}] {
		contest, err := e.buildContestObject(cid)
		if err != nil {
			return err
		}
		if _, err := e.AppendEvent(cid, "contest", &cid, contest, false); err != nil {
			return err
		}
	}

	problems, err := e.listProblems(cid)
	if err != nil {
		return err
	}
	teams, err := e.BuildGraftedTeams(cid, true)
	if err != nil {
		return err
	}

	collections := []struct {
		kind    string
		objects []map[string]interface{}
	}{
		{"judgement-types", standardJudgementTypes},
		{"languages", standardLanguages},
		{"groups", e.listGroups(cid)},
		{"organizations", e.listOrganizations(cid)},
		{"problems", problems},
		{"teams", teams},
	}
	for _, collection := range collections {
		for _, obj := range collection.objects {
			id := obj["id"].(string)
			count, hasCount := obj["test_data_count"].(int64)
			oldCount := problemCounts[id]
			countChanged := collection.kind == "problems" && hasCount && (oldCount == nil || *oldCount != count)
			if !present[objectKey{kind: collection.kind, id: id}] || countChanged {
				if _, err := e.AppendEvent(cid, collection.kind, &id, obj, false); err != nil {
					return err
				}
			}
		}
	}

	if !present[objectKey{kind: "state"}] {
		state, err := e.GetContestState(cid)
		if err != nil {
			return err
		}
		if _, err := e.AppendEvent(cid, "state", nil, state, false); err != nil {
			return err
		}
	}
	return nil
}
