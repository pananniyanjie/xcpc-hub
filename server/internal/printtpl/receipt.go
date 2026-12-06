package printtpl

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"sync"

	"github.com/boombuler/barcode/code128"
	"github.com/skip2/go-qrcode"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"xcpc-hub/server/internal/pdfutil"
)

// 气球回执（热敏小票）位图模板。
// 热敏打印机 203dpi = 8 点/毫米；58mm 纸可打印宽 48mm（384 点），80mm 纸 72mm（576 点）。
// 服务端按模板把每张回执渲染成 1 位位图，再封装为 ESC/POS 光栅指令（GS v 0），打印端原样发送。

const (
	KindReceipt = "receipt"
	DotsPerMM   = 8.0
)

// ReceiptTemplate 气球回执模板
type ReceiptTemplate struct {
	PaperMM  int     `json:"paper_mm"`  // 58 | 80
	HeightMM float64 `json:"height_mm"` // 画布高度
	Elements []Elem  `json:"elements"`
}

// ReceiptWidthMM 可打印宽度
func ReceiptWidthMM(paper int) float64 {
	if paper >= 80 {
		return 72
	}
	return 48
}

func DefaultReceipt() ReceiptTemplate {
	return ReceiptTemplate{
		PaperMM: 58, HeightMM: 92,
		Elements: []Elem{
			{ID: "rp", Type: "text", X: 0, Y: 0, W: 48, H: 7, Text: "【重打票 #{reprint}】", Size: 14, Bold: true, Align: "C", Invert: true, When: "reprint"},
			{ID: "fb", Type: "text", X: 0, Y: 8, W: 48, H: 7, Text: "★ 全场一血 ★", Size: 14, Bold: true, Align: "C", Invert: true, When: "first_blood"},
			{ID: "title", Type: "text", X: 0, Y: 16, W: 48, H: 7, Text: "XCPC 气球派发单", Size: 14, Bold: true, Align: "C", Fit: true},
			{ID: "l1", Type: "line", X: 0, Y: 24, W: 48, H: 0.4},
			{ID: "seat", Type: "text", X: 0, Y: 25.5, W: 48, H: 11, Text: "{room} {seat}", Size: 24, Bold: true, Align: "C", Fit: true},
			{ID: "l2", Type: "line", X: 0, Y: 37.5, W: 48, H: 0.4},
			{ID: "prob", Type: "text", X: 0, Y: 39, W: 48, H: 9, Text: "{problem} 题 · {color}", Size: 18, Bold: true, Align: "L", Fit: true},
			{ID: "team", Type: "text", X: 0, Y: 49, W: 48, H: 5, Text: "{team}", Size: 9, Align: "L", Fit: true},
			{ID: "org", Type: "text", X: 0, Y: 54.5, W: 48, H: 5, Text: "{org}", Size: 9, Align: "L", Fit: true},
			{ID: "time", Type: "text", X: 0, Y: 60, W: 48, H: 4.5, Text: "{time} · {task}", Size: 7.5, Align: "L", Fit: true},
			{ID: "qr", Type: "qr", X: 13, Y: 66, W: 22, H: 22},
		},
	}
}

func (t *ReceiptTemplate) Normalize() {
	if t.PaperMM >= 72 {
		t.PaperMM = 80
	} else {
		t.PaperMM = 58
	}
	if t.HeightMM <= 0 {
		t.HeightMM = 92
	}
	t.HeightMM = clampF(t.HeightMM, 20, 300)
	t.Elements = normElems(t.Elements, ReceiptWidthMM(t.PaperMM), t.HeightMM)
	for i := range t.Elements {
		if t.Elements[i].Type == "barcode" && t.Elements[i].H < 6 {
			t.Elements[i].H = 6
		}
	}
}

func LoadReceipt(db *sql.DB, contestID string) (ReceiptTemplate, bool) {
	t := DefaultReceipt()
	custom := false
	if raw := loadRaw(db, contestID, KindReceipt); raw != "" {
		var c ReceiptTemplate
		if json.Unmarshal([]byte(raw), &c) == nil {
			t, custom = c, true
		}
	}
	t.Normalize()
	return t, custom
}

func ParseReceipt(body []byte) (ReceiptTemplate, error) {
	var t ReceiptTemplate
	if err := json.Unmarshal(body, &t); err != nil {
		return t, err
	}
	t.Normalize()
	return t, nil
}

// ReceiptData 一张回执的数据
type ReceiptData struct {
	Vars       map[string]string
	FirstBlood bool
	Reprint    bool
	ScanCode   string // 二维码内容
	BarCode    string // 条码内容（任务号）
}

func visible(e Elem, d ReceiptData) bool {
	switch e.When {
	case "first_blood":
		return d.FirstBlood
	case "not_first_blood":
		return !d.FirstBlood
	case "reprint":
		return d.Reprint
	}
	return true
}

// layoutReceipt 去掉不满足条件的元素；若隐藏元素所在的横向区域没有其他可见元素，下方内容上移以节省纸张
func layoutReceipt(t ReceiptTemplate, d ReceiptData) ([]Elem, float64) {
	els := append([]Elem(nil), t.Elements...)
	h := t.HeightMM
	for {
		idx := -1
		for i, e := range els {
			if !visible(e, d) {
				idx = i
				break
			}
		}
		if idx < 0 {
			break
		}
		hid := els[idx]
		els = append(els[:idx], els[idx+1:]...)
		top, bot := hid.Y, hid.Y+hid.H
		blocked := false
		for _, e := range els {
			if visible(e, d) && e.Y < bot-0.01 && e.Y+e.H > top+0.01 {
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}
		// 连同下方空隙一起收起：到下一个元素顶部为止
		next := h
		for _, e := range els {
			if e.Y >= bot-0.01 && e.Y < next {
				next = e.Y
			}
		}
		shift := next - top
		for i := range els {
			if els[i].Y >= bot-0.01 {
				els[i].Y -= shift
			}
		}
		h -= shift
	}
	return els, math.Max(10, h)
}

var (
	fontMu    sync.Mutex
	fontCache *opentype.Font
	faceCache = map[float64]font.Face{}
)

func faceFor(px float64) font.Face {
	fontMu.Lock()
	defer fontMu.Unlock()
	if fontCache == nil {
		if b := pdfutil.CJKFontBytes(); len(b) > 0 {
			if f, err := opentype.Parse(b); err == nil {
				fontCache = f
			}
		}
		if fontCache == nil {
			return nil
		}
	}
	key := math.Round(px*2) / 2
	if f, ok := faceCache[key]; ok {
		return f
	}
	f, err := opentype.NewFace(fontCache, &opentype.FaceOptions{Size: key, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	if len(faceCache) > 64 {
		faceCache = map[float64]font.Face{}
	}
	faceCache[key] = f
	return f
}

// RenderReceipt 渲染回执位图（灰度，0=黑 255=白）
func RenderReceipt(t ReceiptTemplate, d ReceiptData) *image.Gray {
	els, hmm := layoutReceipt(t, d)
	W := int(ReceiptWidthMM(t.PaperMM) * DotsPerMM)
	H := int(math.Ceil(hmm * DotsPerMM))
	img := image.NewGray(image.Rect(0, 0, W, H))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	black := color.Gray{Y: 0}
	white := color.Gray{Y: 255}
	dot := func(mm float64) int { return int(math.Round(mm * DotsPerMM)) }
	fill := func(r image.Rectangle, c color.Gray) {
		draw.Draw(img, r.Intersect(img.Bounds()), &image.Uniform{C: c}, image.Point{}, draw.Src)
	}
	for _, e := range els {
		r := image.Rect(dot(e.X), dot(e.Y), dot(e.X+e.W), dot(e.Y+e.H))
		switch e.Type {
		case "line":
			if r.Dy() < 1 {
				r.Max.Y = r.Min.Y + 1
			}
			if r.Dx() < 1 {
				r.Max.X = r.Min.X + 1
			}
			fill(r, black)
		case "rect":
			if e.Fill != "" {
				c := RGB(e.Fill, [3]int{255, 255, 255})
				// 浅色底在热敏纸上无法表现：亮度低于一半视为黑底
				if (c[0]*299+c[1]*587+c[2]*114)/1000 < 128 {
					fill(r, black)
				}
			}
			if e.Border > 0 {
				b := int(math.Max(1, math.Round(e.Border*DotsPerMM)))
				fill(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+b), black)
				fill(image.Rect(r.Min.X, r.Max.Y-b, r.Max.X, r.Max.Y), black)
				fill(image.Rect(r.Min.X, r.Min.Y, r.Min.X+b, r.Max.Y), black)
				fill(image.Rect(r.Max.X-b, r.Min.Y, r.Max.X, r.Max.Y), black)
			}
		case "qr":
			if d.ScanCode == "" {
				continue
			}
			q, err := qrcode.New(d.ScanCode, qrcode.Medium)
			if err != nil {
				continue
			}
			q.DisableBorder = true
			bm := q.Bitmap()
			n := len(bm)
			side := int(math.Min(float64(r.Dx()), float64(r.Dy())))
			mod := side / n
			if mod < 1 {
				mod = 1
			}
			off := image.Pt(r.Min.X+(side-mod*n)/2, r.Min.Y+(side-mod*n)/2)
			for y, row := range bm {
				for x, on := range row {
					if on {
						fill(image.Rect(off.X+x*mod, off.Y+y*mod, off.X+(x+1)*mod, off.Y+(y+1)*mod), black)
					}
				}
			}
		case "barcode":
			code := d.BarCode
			if code == "" {
				continue
			}
			bc, err := code128.Encode(asciiOnly(code))
			if err != nil {
				continue
			}
			mods := bc.Bounds().Dx()
			mw := r.Dx() / mods
			if mw < 1 {
				mw = 1
			}
			x0 := r.Min.X + (r.Dx()-mw*mods)/2
			for i := 0; i < mods; i++ {
				if c := color.GrayModel.Convert(bc.At(bc.Bounds().Min.X+i, 0)).(color.Gray); c.Y < 128 {
					fill(image.Rect(x0+i*mw, r.Min.Y, x0+(i+1)*mw, r.Max.Y), black)
				}
			}
		case "text":
			txt := Expand(e.Text, d.Vars)
			if txt == "" {
				continue
			}
			fg, bg := black, white
			if e.Invert {
				fill(r, black)
				fg, bg = white, black
			}
			_ = bg
			px := e.Size * 0.3528 * DotsPerMM
			face := faceFor(px)
			if face == nil {
				continue
			}
			wpx := fixed.I(r.Dx())
			if e.Fit {
				for px > 8 && font.MeasureString(face, txt) > wpx {
					px -= 1
					face = faceFor(px)
				}
			}
			for font.MeasureString(face, txt) > wpx && len([]rune(txt)) > 1 {
				rs := []rune(txt)
				txt = string(rs[:len(rs)-1])
			}
			tw := font.MeasureString(face, txt).Ceil()
			x := r.Min.X
			switch e.Align {
			case "C":
				x = r.Min.X + (r.Dx()-tw)/2
			case "R":
				x = r.Max.X - tw
			}
			m := face.Metrics()
			asc, desc := m.Ascent.Ceil(), m.Descent.Ceil()
			y := r.Min.Y + (r.Dy()+asc-desc)/2
			drw := &font.Drawer{Dst: img, Src: &image.Uniform{C: fg}, Face: face}
			passes := []int{0}
			if e.Bold {
				passes = []int{0, 1} // 热敏打印用双次偏移加粗
			}
			for _, dx := range passes {
				drw.Dot = fixed.P(x+dx, y)
				drw.DrawString(txt)
			}
		}
	}
	// 阈值化为纯黑白（抗锯齿边缘取中值）
	for i, v := range img.Pix {
		if v < 140 {
			img.Pix[i] = 0
		} else {
			img.Pix[i] = 255
		}
	}
	return img
}

func asciiOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 32 && r <= 126 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ReceiptPNG 位图编码为 PNG（预览用）
func ReceiptPNG(img *image.Gray) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// ReceiptEscPos 位图封装为 ESC/POS：初始化 → GS v 0 光栅（按 255 行分段）→ 走纸切纸
func ReceiptEscPos(img *image.Gray) []byte {
	var out bytes.Buffer
	out.Write([]byte{0x1b, 0x40}) // ESC @
	W, H := img.Bounds().Dx(), img.Bounds().Dy()
	bw := (W + 7) / 8
	for y0 := 0; y0 < H; y0 += 255 {
		h := H - y0
		if h > 255 {
			h = 255
		}
		out.Write([]byte{0x1d, 0x76, 0x30, 0x00, byte(bw), byte(bw >> 8), byte(h), byte(h >> 8)})
		for y := y0; y < y0+h; y++ {
			row := img.Pix[y*img.Stride : y*img.Stride+W]
			for bx := 0; bx < bw; bx++ {
				var v byte
				for bit := 0; bit < 8; bit++ {
					x := bx*8 + bit
					if x < W && row[x] < 128 {
						v |= 0x80 >> bit
					}
				}
				out.WriteByte(v)
			}
		}
	}
	out.Write([]byte{0x0a, 0x0a, 0x0a, 0x0a})
	out.Write([]byte{0x1d, 0x56, 0x42, 0x10}) // GS V 66 16 走纸并半切
	return out.Bytes()
}
