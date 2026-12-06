package api

import (
	"os"
	"strings"
	"testing"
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
