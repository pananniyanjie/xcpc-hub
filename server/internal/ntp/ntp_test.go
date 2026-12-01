package ntp

import (
	"testing"
	"time"
)

func TestNTPServiceStartStopAndUpstreamHoldover(t *testing.T) {
	// Use an unreachable upstream to verify graceful local-clock holdover without panics/errors
	svc := NewService("127.0.0.1:0", []string{"127.0.0.1:1"}, 3600)
	if err := svc.Start(); err != nil {
		t.Fatalf("NTP start failed: %v", err)
	}
	defer svc.Stop()

	now := svc.Now()
	if time.Since(now) > 5*time.Second || time.Since(now) < -5*time.Second {
		t.Fatalf("expected calibrated Now() close to local wall clock on holdover, got %v", now)
	}

	st := svc.Status()
	if st.ListenUDPAddr == "" {
		t.Fatalf("expected non-empty ListenAddr in NTP status: %+v", st)
	}

	// Verify NTP packet response builder produces valid 48-byte RFC5905 server reply
	req := make([]byte, 48)
	req[0] = 0x23 // LI=0, VN=4, Mode=3 (Client)
	resp := buildNTPResponse(req, now, now, 2)
	if len(resp) != 48 || (resp[0]&0x07) != 4 {
		t.Fatalf("expected 48-byte Mode=4 NTP server response, got len=%d firstByte=0x%x", len(resp), resp[0])
	}
}
