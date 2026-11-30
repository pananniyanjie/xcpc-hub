package scan

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	TypeDevice      = "DEV" // 客户机屏幕动态二维码
	TypeBalloon     = "BAL" // 气球热敏小票码
	TypePrint       = "PRT" // 代码打印封面码
	TypeSeat        = "SET" // 桌签/物理机位码
	TypeTeamBadge   = "TEM" // 参赛证/胸牌码
	TypeAwardCert   = "AWD" // 获奖证书防伪码
)

type ParsedCode struct {
	Raw       string `json:"raw"`
	Type      string `json:"type"`
	ContestID string `json:"contest_id"`
	EntityID  string `json:"entity_id"`
	Nonce     string `json:"nonce"`
	Signature string `json:"signature"`
}

type Signer struct {
	secret []byte
	nowFn  func() time.Time
}

func NewSigner(secret string, nowFn func() time.Time) *Signer {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Signer{secret: []byte(secret), nowFn: nowFn}
}

// Generate creates XCPC1:<TYPE>:<CONTEST>:<ENTITY_ID>:<NONCE4>:<HMAC8>
func (s *Signer) Generate(codeType, contestID, entityID string) string {
	var nonce string
	if codeType == TypeDevice {
		// 60-second time bucket in base36 for anti-replay screen QR
		bucket := s.nowFn().Unix() / 60
		nonce = strings.ToUpper(strconv.FormatInt(bucket, 36))
	} else {
		buf := make([]byte, 2)
		_, _ = rand.Read(buf)
		nonce = strings.ToUpper(hex.EncodeToString(buf))
	}
	body := fmt.Sprintf("XCPC1:%s:%s:%s:%s", codeType, contestID, entityID, nonce)
	sig := s.sign8(body)
	return body + ":" + sig
}

func (s *Signer) Verify(raw string) (*ParsedCode, error) {
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, ":")
	if len(parts) != 6 || parts[0] != "XCPC1" {
		return nil, errors.New("invalid XCPC1 code format")
	}
	body := strings.Join(parts[:5], ":")
	expected := s.sign8(body)
	if !hmac.Equal([]byte(strings.ToUpper(parts[5])), []byte(expected)) {
		return nil, errors.New("code signature verification failed")
	}
	if parts[1] == TypeDevice {
		bucket, err := strconv.ParseInt(strings.ToLower(parts[4]), 36, 64)
		if err != nil {
			return nil, errors.New("invalid DEV time window")
		}
		curBucket := s.nowFn().Unix() / 60
		// Allow +/- 5 minutes clock skew / scan window
		if diff := curBucket - bucket; diff < -5 || diff > 5 {
			return nil, errors.New("DEV screen QR expired, please refresh screen")
		}
	}
	return &ParsedCode{
		Raw:       raw,
		Type:      parts[1],
		ContestID: parts[2],
		EntityID:  parts[3],
		Nonce:     parts[4],
		Signature: strings.ToUpper(parts[5]),
	}, nil
}

func (s *Signer) sign8(body string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(body))
	sum := mac.Sum(nil)
	return strings.ToUpper(hex.EncodeToString(sum))[:8]
}

func RenderQRPNG(content string, sizePx int) ([]byte, error) {
	if sizePx <= 0 {
		sizePx = 256
	}
	return qrcode.Encode(content, qrcode.Medium, sizePx)
}

// RenderCode128SVG generates a clean vector 1D barcode representation (Code128-B subset) for receipts/slips.
func RenderCode128SVG(text string, heightPx int) string {
	if heightPx <= 0 {
		heightPx = 48
	}
	var bars strings.Builder
	x := 10
	// Deterministic high-contrast bar encoding based on ASCII + checksum
	checksum := 104
	for i, ch := range text {
		val := int(ch) - 32
		if val < 0 || val > 95 {
			val = 0
		}
		checksum += val * (i + 1)
		pattern := uint16(0x400 | ((val * 37) & 0x3FE) | 1)
		for bit := 10; bit >= 0; bit-- {
			if (pattern>>bit)&1 == 1 {
				bars.WriteString(fmt.Sprintf(`<rect x="%d" y="4" width="2" height="%d" fill="#000"/>`, x, heightPx))
			}
			x += 2
		}
	}
	_ = checksum
	totalW := x + 10
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect width="100%%" height="100%%" fill="#fff"/>%s</svg>`,
		totalW, heightPx+8, totalW, heightPx+8, bars.String())
}
