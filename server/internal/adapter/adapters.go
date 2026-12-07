package adapter

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"xcpc-hub/server/internal/cds"
)

const (
	FeedModeStream          = "stream"
	FeedModePoll            = "poll"
	upstreamResponseTimeout = 25 * time.Second
	upstreamIdleTimeout     = 130 * time.Second
)

var errUpstreamFeedTimeout = errors.New("评测事件流读取超时")

type SyncStatus struct {
	ContestID    string    `json:"contest_id"`
	UpstreamType string    `json:"upstream_type"`
	Running      bool      `json:"running"`
	EventsSynced int64     `json:"events_synced"`
	LastToken    string    `json:"last_token"`
	LastSyncAt   time.Time `json:"last_sync_at"`
	LastError    string    `json:"last_error,omitempty"`
	FeedMode     string    `json:"feed_mode,omitempty"`
	ReplaySpeed  float64   `json:"replay_speed,omitempty"`
}

type Runner struct {
	mu      sync.RWMutex
	cdsEng  *cds.Engine
	cancels map[string]context.CancelFunc
	stats   map[string]*SyncStatus
	client  *http.Client
	teamMap TeamMapLoader
}

func NewRunner(cdsEng *cds.Engine) *Runner {
	return &Runner{
		cdsEng:  cdsEng,
		cancels: make(map[string]context.CancelFunc),
		stats:   make(map[string]*SyncStatus),
		client:  &http.Client{},
	}
}

func (r *Runner) Stop(contestID string) {
	r.mu.Lock()
	if cancel, ok := r.cancels[contestID]; ok {
		cancel()
		delete(r.cancels, contestID)
	}
	if st, ok := r.stats[contestID]; ok {
		st.Running = false
	}
	r.mu.Unlock()
}

func (r *Runner) startRun(st *SyncStatus) (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	cid := st.ContestID
	r.mu.Lock()
	if previous := r.cancels[cid]; previous != nil {
		previous()
	}
	r.cancels[cid] = cancel
	r.stats[cid] = st
	r.mu.Unlock()

	return ctx, func() {
		cancel()
		r.mu.Lock()
		// 旧同步任务退出时，只清理自己的状态。
		if r.stats[cid] == st {
			delete(r.cancels, cid)
		}
		st.Running = false
		r.mu.Unlock()
	}
}

func (r *Runner) AllStatuses() []SyncStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []SyncStatus
	for _, s := range r.stats {
		out = append(out, *s)
	}
	return out
}

// StartCLICSOrZJYYCOJ connects to an upstream CLICS event feed and resumes it after disconnects.
func (r *Runner) StartCLICSOrZJYYCOJ(contestID, upstreamType, baseURL, username, password string, pollInterval time.Duration) {
	st := &SyncStatus{
		ContestID:    contestID,
		UpstreamType: upstreamType,
		Running:      true,
	}
	ctx, finish := r.startRun(st)
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}

	go func() {
		defer finish()
		base, err := url.Parse(baseURL)
		if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
			r.recordErr(st, errors.New("评测事件流地址无效"))
			return
		}
		if !strings.Contains(base.Path, "/contests/") {
			base = base.JoinPath("contests", url.PathEscape(contestID))
		}
		feed := base.JoinPath("event-feed")

		streamParam := "true"
		for ctx.Err() == nil {
			r.mu.RLock()
			lastToken := st.LastToken
			r.mu.RUnlock()

			query := feed.Query()
			query.Del("stream")
			if streamParam != "" {
				query.Set("stream", streamParam)
			}
			query.Del("since_token")
			if lastToken != "" {
				query.Set("since_token", lastToken)
			}
			feed.RawQuery = query.Encode()

			status, err := r.readUpstreamFeed(ctx, st, feed.String(), username, password)
			if ctx.Err() != nil {
				return
			}
			if status == http.StatusBadRequest && lastToken != "" {
				// CLICS rejects cursors it cannot resume with HTTP 400.
				r.mu.Lock()
				st.LastToken = ""
				r.mu.Unlock()
				continue
			}
			if streamParam != "false" && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusNotImplemented) {
				// Try the standard URL without an extension, then the legacy snapshot query.
				if streamParam == "true" {
					streamParam = ""
				} else {
					streamParam = "false"
				}
				continue
			}
			if err != nil {
				r.recordErr(st, err)
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(pollInterval):
			}
		}
	}()
}

func (r *Runner) readUpstreamFeed(ctx context.Context, st *SyncStatus, feedURL, username, password string) (int, error) {
	requestCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, feedURL, nil)
	if err != nil {
		return 0, err
	}
	if username != "" {
		req.SetBasicAuth(username, password)
	}

	// Bound connection setup and each idle read. An active response can stay open indefinitely.
	deadline := time.AfterFunc(upstreamResponseTimeout, func() { cancel(errUpstreamFeedTimeout) })
	defer deadline.Stop()
	resp, err := r.client.Do(req)
	deadline.Stop()
	if err != nil {
		if cause := context.Cause(requestCtx); cause != nil {
			return 0, cause
		}
		var requestError *url.Error
		if errors.As(err, &requestError) {
			err = requestError.Err
		}
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("评测事件流返回 HTTP %d", resp.StatusCode)
	}
	mode := FeedModeStream
	if req.URL.Query().Get("stream") == "false" || resp.ContentLength >= 0 {
		mode = FeedModePoll
	}
	r.recordFeedRead(st, mode, "", 0)

	scanner := bufio.NewScanner(upstreamFeedReader{Reader: resp.Body, deadline: deadline})
	scanner.Buffer(make([]byte, 0, 256*1024), 8*1024*1024)
	for scanner.Scan() {
		if err := context.Cause(requestCtx); err != nil {
			return resp.StatusCode, err
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			r.recordFeedRead(st, mode, "", 0)
			continue
		}
		token, count, err := r.processNDJSONLine(st.ContestID, line)
		if err != nil {
			if count > 0 {
				r.recordFeedRead(st, mode, "", count)
			}
			return resp.StatusCode, fmt.Errorf("处理评测事件失败: %w", err)
		}
		r.recordFeedRead(st, mode, token, count)
	}
	if cause := context.Cause(requestCtx); cause != nil {
		return resp.StatusCode, cause
	}
	if err := scanner.Err(); err != nil {
		return resp.StatusCode, err
	}
	// A finite response still provides a valid incremental snapshot. The next request can stream again.
	r.recordFeedRead(st, FeedModePoll, "", 0)
	return resp.StatusCode, nil
}

type upstreamFeedReader struct {
	io.Reader
	deadline *time.Timer
}

func (r upstreamFeedReader) Read(p []byte) (int, error) {
	r.deadline.Reset(upstreamIdleTimeout)
	defer r.deadline.Stop()
	return r.Reader.Read(p)
}

func (r *Runner) recordFeedRead(st *SyncStatus, mode, token string, count int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st.FeedMode = mode
	st.EventsSynced += int64(count)
	if token != "" {
		st.LastToken = token
	}
	st.LastSyncAt = time.Now()
	st.LastError = ""
}

// ReplayNDJSONFile replays any historical event-feed.ndjson (supports BOTH array-packed offline dumps and standard single-object CLICS streams).
// If speed <= 0, it performs an instant bulk import for testing/archival restore.
func (r *Runner) ReplayNDJSONFile(contestID, filePath string, speed float64) (int, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return 0, err
	}

	if speed <= 0 {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 512*1024), 16*1024*1024)
		total := 0
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			_, cnt, _ := r.processNDJSONLine(contestID, line)
			total += cnt
		}
		return total, scanner.Err()
	}

	st := &SyncStatus{
		ContestID:    contestID,
		UpstreamType: "replay",
		Running:      true,
		ReplaySpeed:  speed,
	}
	ctx, finish := r.startRun(st)

	go func() {
		defer f.Close()
		defer finish()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 512*1024), 16*1024*1024)
		delay := time.Duration(float64(20*time.Millisecond) / speed)
		if delay < time.Millisecond {
			delay = time.Millisecond
		}
		for scanner.Scan() {
			select {
			case <-ctx.Done():
				return
			default:
			}
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			tok, cnt, err := r.processNDJSONLine(contestID, line)
			r.mu.Lock()
			st.EventsSynced += int64(cnt)
			if err == nil {
				st.LastToken = tok
				st.LastSyncAt = time.Now()
			}
			r.mu.Unlock()
			if strings.Contains(line, `"submissions"`) || strings.Contains(line, `"judgements"`) {
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
		}
		if err := scanner.Err(); err != nil {
			r.mu.Lock()
			st.LastError = err.Error()
			r.mu.Unlock()
		}
	}()

	return 0, nil
}

// processNDJSONLine unpacks both standard {"type":"teams","id":"1","data":{...}} and ZJYYCOJ offline {"type":"teams","id":null,"data":[{...}]}.
func (r *Runner) processNDJSONLine(contestID, line string) (token string, ingested int, err error) {
	var env struct {
		Type  string          `json:"type"`
		ID    *string         `json:"id"`
		Token string          `json:"token"`
		Data  json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(line), &env); err != nil {
		return "", 0, err
	}
	if env.Type == "" || len(env.Data) == 0 {
		return "", 0, errors.New("事件缺少 type 或 data")
	}
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		var items []json.RawMessage
		if err := json.Unmarshal(env.Data, &items); err != nil {
			return env.Token, 0, err
		}
		var firstErr error
		for _, item := range items {
			var idHolder struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(item, &idHolder)
			var idPtr *string
			if idHolder.ID != "" {
				idCopy := idHolder.ID
				idPtr = &idCopy
			}
			item2, skip := r.rewriteTeams(contestID, env.Type, item)
			if skip {
				continue
			}
			if err := r.cdsEng.IngestUpstreamEvent(contestID, env.Type, idPtr, item2); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			ingested++
		}
		return env.Token, ingested, firstErr
	}
	data, skip := r.rewriteTeams(contestID, env.Type, env.Data)
	if skip {
		return env.Token, 0, nil
	}
	if err := r.cdsEng.IngestUpstreamEvent(contestID, env.Type, env.ID, data); err != nil {
		return env.Token, 0, err
	}
	return env.Token, 1, nil
}

func (r *Runner) recordErr(st *SyncStatus, err error) {
	r.mu.Lock()
	st.LastError = err.Error()
	r.mu.Unlock()
}
