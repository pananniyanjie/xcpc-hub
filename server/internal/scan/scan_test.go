package scan

import (
	"strings"
	"testing"
	"time"
)

func TestXCPC1AllSixTypesAndTamperExpirationRejection(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	signer := NewSigner("test-secret-key-2026", func() time.Time { return now })

	types := []string{TypeDevice, TypeBalloon, TypePrint, TypeSeat, TypeTeamBadge, TypeAwardCert}
	for _, ct := range types {
		code := signer.Generate(ct, "c2026", "ent_001")
		parsed, err := signer.Verify(code)
		if err != nil {
			t.Fatalf("verify %s (%s) failed: %v", ct, code, err)
		}
		if parsed.Type != ct || parsed.ContestID != "c2026" || parsed.EntityID != "ent_001" {
			t.Fatalf("unexpected parsed payload for %s: %+v", ct, parsed)
		}
	}

	// Tampered signature must be rejected
	valid := signer.Generate(TypeSeat, "c2026", "seat_302_001")
	tampered := valid[:len(valid)-4] + "FFFF"
	if _, err := signer.Verify(tampered); err == nil {
		t.Fatalf("expected tampered signature to fail verification")
	}

	// Expired DEV dynamic QR must be rejected when clock advances beyond validity window
	devCode := signer.Generate(TypeDevice, "c2026", "pc_01")
	futureSigner := NewSigner("test-secret-key-2026", func() time.Time { return now.Add(15 * time.Minute) })
	if _, err := futureSigner.Verify(devCode); err == nil {
		t.Fatalf("expected expired DEV QR to fail verification")
	}

	// Render QR PNG & Code128 SVG helpers
	pngBytes, err := RenderQRPNG(valid, 128)
	if err != nil || len(pngBytes) < 100 {
		t.Fatalf("expected valid QR PNG, err=%v len=%d", err, len(pngBytes))
	}
	svg := RenderCode128SVG("302-001", 40)
	if !strings.Contains(svg, "<svg") {
		t.Fatalf("expected valid Code128 SVG, got %q", svg)
	}
}
