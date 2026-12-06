package adapter

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"xcpc-hub/server/internal/cds"
)

type SyncStatus struct {
	ContestID    string    `json:"contest_id"`
	UpstreamType string    `json:"upstream_type"`
	Running      bool      `json:"running"`
	EventsSynced int64     `json:"events_synced"`
	LastToken    string    `json:"last_token"`
	LastSyncAt   time.Time `json:"last_sync_at"`
	LastError    string    `json:"last_error,omitempty"`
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
		client:  &http.Client{Timeout: 25 * time.Second},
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

func (r *Runner) AllStatuses() []SyncStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []SyncStatus
	for _, s := range r.stats {
		out = append(out, *s)
	}
	return out
}

// StartCLICSOrZJYYCOJ polls or streams from ZJYYCOJ (/api/resolver-api/contests/{id}) or DOMjudge standard CLICS API.
func (r *Runner) StartCLICSOrZJYYCOJ(contestID, upstreamType, baseURL, username, password string, pollInterval time.Duration) {
	r.Stop(contestID)
	ctx, cancel := context.WithCancel(context.Background())
	st := &SyncStatus{
		ContestID:    contestID,
		UpstreamType: upstreamType,
		Running:      true,
	}
	r.mu.Lock()
	r.cancels[contestID] = cancel
	r.stats[contestID] = st
	r.mu.Unlock()

	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}

	go func() {
		defer r.Stop(contestID)
		baseURL = strings.TrimRight(baseURL, "/")
		feedBase := baseURL
		if !strings.Contains(feedBase, "/contests/") {
			feedBase = fmt.Sprintf("%s/contests/%s", baseURL, contestID)
		}

		for {
			select {
			case <-ctx.Done():
				return
			default:
			}

			r.mu.RLock()
			lastTok := st.LastToken
			r.mu.RUnlock()

			feedURL := feedBase + "/event-feed?stream=false"
			if lastTok != "" {
				feedURL += "&since_token=" + lastTok
			}
			req, err := http.NewRequestWithContext(ctx, "GET", feedURL, nil)
			if err != nil {
				r.recordErr(contestID, err)
				return
			}
			if username != "" {
				auth := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
				req.Header.Set("Authorization", "Basic "+auth)
			}

			resp, err := r.client.Do(req)
			if err != nil {
				r.recordErr(contestID, err)
			} else {
				scanner := bufio.NewScanner(resp.Body)
				buf := make([]byte, 0, 256*1024)
				scanner.Buffer(buf, 8*1024*1024)
				for scanner.Scan() {
					line := strings.TrimSpace(scanner.Text())
					if line == "" {
						continue
					}
					tok, count, perr := r.processNDJSONLine(contestID, line)
					if perr == nil {
						r.mu.Lock()
						st.EventsSynced += int64(count)
						if tok != "" {
							st.LastToken = tok
						}
						st.LastSyncAt = time.Now()
						st.LastError = ""
						r.mu.Unlock()
					}
				}
				_ = resp.Body.Close()
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(pollInterval):
			}
		}
	}()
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
			_, cnt, err := r.processNDJSONLine(contestID, line)
			if err == nil {
				total += cnt
			}
		}
		return total, scanner.Err()
	}

	r.Stop(contestID)
	ctx, cancel := context.WithCancel(context.Background())
	st := &SyncStatus{
		ContestID:    contestID,
		UpstreamType: "replay",
		Running:      true,
		ReplaySpeed:  speed,
	}
	r.mu.Lock()
	r.cancels[contestID] = cancel
	r.stats[contestID] = st
	r.mu.Unlock()

	go func() {
		defer f.Close()
		// 只结束本次回放：期间若已开始新的回放，不能把新回放一起停掉
		defer func() {
			cancel()
			r.mu.Lock()
			if r.stats[contestID] == st {
				delete(r.cancels, contestID)
				st.Running = false
			}
			r.mu.Unlock()
		}()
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
			if err == nil {
				r.mu.Lock()
				st.EventsSynced += int64(cnt)
				st.LastToken = tok
				st.LastSyncAt = time.Now()
				r.mu.Unlock()
			}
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
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		var items []json.RawMessage
		if err := json.Unmarshal(env.Data, &items); err != nil {
			return env.Token, 0, err
		}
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
			if err := r.cdsEng.IngestUpstreamEvent(contestID, env.Type, idPtr, item2); err == nil {
				ingested++
			}
		}
		return env.Token, ingested, nil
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

func (r *Runner) recordErr(contestID string, err error) {
	r.mu.Lock()
	if st, ok := r.stats[contestID]; ok {
		st.LastError = err.Error()
		st.LastSyncAt = time.Now()
	}
	r.mu.Unlock()
}
