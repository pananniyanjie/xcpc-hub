package cds_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"xcpc-hub/server/internal/adapter"
	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/presws"
	"xcpc-hub/server/internal/storage"
)

func TestEnhancedCDSFreezeFilterAndPresentationWS(t *testing.T) {
	tmp := t.TempDir()
	store, err := storage.Open("sqlite", filepath.Join(tmp, "cds.db"), "admin", "admin123")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	evBus := bus.NewEventBus()
	eng := cds.NewEngine(store, evBus)
	presHub := presws.NewHub(eng)
	runner := adapter.NewRunner(eng)

	acCount := 0
	fbCount := 0
	eng.OnAC = func(cid, sid, tid, pid string, isFB bool) {
		acCount++
		if isFB {
			fbCount++
		}
	}

	// Build sample NDJSON feed with both array-packed metadata (ZJYYCOJ offline style) and frozen/unfrozen judgements
	sampleNDJSON := strings.Join([]string{
		`{"type":"contest","id":null,"data":{"id":"c2026","name":"第七届多校程序设计赛","start_time":"2026-11-30T13:00:00.000+08:00","duration":"4:00:00.000","scoreboard_freeze_duration":"1:00:00.000","penalty_time":20}}`,
		`{"type":"problems","id":null,"data":[{"id":"p1","label":"A","name":"签到大吉","ordinal":0},{"id":"p2","label":"B","name":"动态规划","ordinal":1}]}`,
		`{"type":"teams","id":null,"data":[{"id":"2001652806216888320","name":"陈旌","label":"2001652806216888320","hidden":false,"organization_name":"浙江育英职业技术学院"}]}`,
		`{"type":"submissions","id":"s1","data":{"id":"s1","team_id":"2001652806216888320","problem_id":"p1","language_id":"2","time":"2026-11-30T13:10:00.000+08:00","contest_time":"0:10:00.000"}}`,
		`{"type":"judgements","id":"j1","data":{"id":"j1","submission_id":"s1","judgement_type_id":"AC","start_time":"2026-11-30T13:10:01.000+08:00","start_contest_time":"0:10:01.000","end_time":"2026-11-30T13:10:02.000+08:00","end_contest_time":"0:10:02.000"}}`,
		`{"type":"state","id":null,"data":{"started":"2026-11-30T13:00:00.000+08:00","frozen":"2026-11-30T16:00:00.000+08:00"}}`,
		`{"type":"submissions","id":"s2","data":{"id":"s2","team_id":"2001652806216888320","problem_id":"p2","language_id":"2","time":"2026-11-30T16:20:00.000+08:00","contest_time":"3:20:00.000"}}`,
		`{"type":"judgements","id":"j2","data":{"id":"j2","submission_id":"s2","judgement_type_id":"AC","start_time":"2026-11-30T16:20:01.000+08:00","start_contest_time":"3:20:01.000","end_time":"2026-11-30T16:20:02.000+08:00","end_contest_time":"3:20:02.000"}}`,
	}, "\n")

	feedPath := filepath.Join(tmp, "sample.ndjson")
	_ = os.WriteFile(feedPath, []byte(sampleNDJSON), 0644)

	ingested, err := runner.ReplayNDJSONFile("c2026", feedPath, 0)
	if err != nil || ingested != 9 {
		t.Fatalf("replay failed: ingested=%d err=%v", ingested, err)
	}
	if acCount != 2 || fbCount != 2 {
		t.Fatalf("expected 2 ACs and 2 FBs, got ac=%d fb=%d", acCount, fbCount)
	}

	mux := http.NewServeMux()
	eng.RegisterRoutes(mux)
	presHub.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Verify snowflake label normalization & RGB grafting on /teams and /problems
	resp, err := http.Get(srv.URL + "/api/contests/c2026/teams")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /teams failed: %v", err)
	}
	var teams []map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&teams)
	resp.Body.Close()
	if len(teams) != 1 || teams[0]["label"] != "T001" {
		t.Fatalf("expected snowflake label normalized to T001, got %+v", teams)
	}

	// Verify PUBLIC scoreboard hides frozen solve (shows 1 solved, 1 pending)
	respPub, _ := http.Get(srv.URL + "/api/contests/c2026/scoreboard")
	var sbPub map[string]interface{}
	_ = json.NewDecoder(respPub.Body).Decode(&sbPub)
	respPub.Body.Close()
	pubRow := sbPub["rows"].([]interface{})[0].(map[string]interface{})
	if int(pubRow["score"].(map[string]interface{})["num_solved"].(float64)) != 1 {
		t.Fatalf("public scoreboard leaked frozen solve! row=%+v", pubRow)
	}

	// Verify ADMIN scoreboard sees ALL solves during freeze (2 solved)
	reqAdm, _ := http.NewRequest("GET", srv.URL+"/api/contests/c2026/scoreboard", nil)
	reqAdm.SetBasicAuth("admin", "admin123")
	respAdm, _ := http.DefaultClient.Do(reqAdm)
	var sbAdm map[string]interface{}
	_ = json.NewDecoder(respAdm.Body).Decode(&sbAdm)
	respAdm.Body.Close()
	admRow := sbAdm["rows"].([]interface{})[0].(map[string]interface{})
	if int(admRow["score"].(map[string]interface{})["num_solved"].(float64)) != 2 {
		t.Fatalf("admin scoreboard should see 2 solved during freeze, got %+v", admRow)
	}

	// Verify official /presentation/ws handshake & remote property switch
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/presentation/ws?name=HallScreen1&uid=1a2b&version=1.0&role=!admin"
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial /presentation/ws failed: %v", err)
	}
	defer wsConn.Close()

	var updated int
	deadline := time.Now().Add(1 * time.Second)
	for updated == 0 && time.Now().Before(deadline) {
		updated = presHub.SetProperties(nil, map[string]string{"presentation": "scoreboard"})
		if updated == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if updated != 1 {
		t.Fatalf("expected 1 presentation client updated, got %d", updated)
	}
	_, msgBytes, err := wsConn.ReadMessage()
	if err != nil || !strings.Contains(string(msgBytes), `"scoreboard"`) {
		t.Fatalf("expected presentation property frame, got err=%v msg=%s", err, string(msgBytes))
	}
}
