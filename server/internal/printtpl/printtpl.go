// Package printtpl 保存与渲染可自由拖拽编辑的打印模板（桌签、代码打印封面）。
//
// 模板由若干元素组成（文字 / 二维码 / 矩形 / 线条），坐标与尺寸单位均为毫米，
// 原点为桌签单元格（或代码打印封面横幅）的左上角。文字支持 {seat} 等占位符。
// 模板按赛事 + 种类存储于 print_templates 表。
package printtpl

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
)

const (
	KindSticker    = "sticker"
	KindPrintCover = "print_cover"
)

// 桌签版面：A4，左右边距 8mm、上下 12mm，单元格之间无间隙（与物料打印一致）
const (
	StickerMarginX = 8.0
	StickerMarginY = 12.0
	// 代码打印封面横幅宽度（A4 左右各留 10mm）
	CoverWidth = 190.0
)

// StickerCell 返回给定行列数时单元格尺寸（mm）
func StickerCell(cols, rows int) (w, h float64) {
	return (210 - 2*StickerMarginX) / float64(cols), (297 - 2*StickerMarginY) / float64(rows)
}

// Elem 模板元素
type Elem struct {
	ID     string  `json:"id"`
	Type   string  `json:"type"` // text | qr | rect | line
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	Text   string  `json:"text,omitempty"`
	Size   float64 `json:"size,omitempty"`  // 字号 pt
	Bold   bool    `json:"bold,omitempty"`  // 粗体
	Align  string  `json:"align,omitempty"` // L | C | R
	Color  string  `json:"color,omitempty"` // 文字 / 线条颜色
	Fill   string  `json:"fill,omitempty"`  // 矩形底色，空为透明
	Border float64 `json:"border,omitempty"`
	Fit    bool    `json:"fit,omitempty"` // 文字过长时自动缩小字号
	// 以下仅用于气球回执（位图）
	Invert bool   `json:"invert,omitempty"` // 黑底白字
	When   string `json:"when,omitempty"`   // 显示条件：空=总是 | first_blood | not_first_blood | reprint
}

// Line 旧版“按行”模板（仅用于读取旧数据后转换）
type Line struct {
	Text  string  `json:"text"`
	Size  float64 `json:"size"`
	Bold  bool    `json:"bold"`
	Align string  `json:"align"`
	Color string  `json:"color"`
}

// StickerTemplate 桌签模板
type StickerTemplate struct {
	Cols     int    `json:"cols"`
	Rows     int    `json:"rows"`
	Border   bool   `json:"border"` // 裁切边框
	Elements []Elem `json:"elements"`
	// 旧版字段
	Lines    []Line  `json:"lines,omitempty"`
	ShowQR   *bool   `json:"show_qr,omitempty"`
	QRSizeMM float64 `json:"qr_size_mm,omitempty"`
	QRPos    string  `json:"qr_pos,omitempty"`
}

// CoverTemplate 代码打印封面模板
type CoverTemplate struct {
	BannerH         float64 `json:"banner_h"` // 横幅高度 mm
	BannerColor     string  `json:"banner_color"`
	Elements        []Elem  `json:"elements"`
	CompactHeader   string  `json:"compact_header"` // 关闭封面时的一行抬头
	CompactQR       bool    `json:"compact_qr"`
	CodeFontSize    float64 `json:"code_font_size"`
	ShowLineNumbers bool    `json:"show_line_numbers"`
	SyntaxColor     bool    `json:"syntax_color"`
	Footer          string  `json:"footer"`
	// 旧版字段
	Lines  []Line `json:"lines,omitempty"`
	ShowQR *bool  `json:"show_qr,omitempty"`
}

func DefaultSticker() StickerTemplate {
	return StickerTemplate{
		Cols: 2, Rows: 5, Border: true,
		Elements: []Elem{
			{ID: "seat", Type: "text", X: 4, Y: 3, W: 66, H: 9, Text: "{seat} · {room}", Size: 18, Bold: true, Align: "L", Fit: true},
			{ID: "team", Type: "text", X: 4, Y: 13, W: 66, H: 6, Text: "{team}", Size: 11, Bold: true, Align: "L", Fit: true},
			{ID: "org", Type: "text", X: 4, Y: 20, W: 66, H: 5, Text: "{org} {class}", Size: 9, Align: "L", Fit: true},
			{ID: "acc", Type: "text", X: 4, Y: 26, W: 66, H: 5, Text: "账号: {account} ({team_id})", Size: 9, Align: "L", Fit: true},
			{ID: "qr", Type: "qr", X: 70, Y: 3, W: 24, H: 24},
		},
	}
}

func DefaultCover() CoverTemplate {
	return CoverTemplate{
		BannerH: 36, BannerColor: "#F0F4FF",
		Elements: []Elem{
			{ID: "seat", Type: "text", X: 4, Y: 3, W: 148, H: 11, Text: "{room}  {seat}", Size: 22, Bold: true, Align: "L", Fit: true},
			{ID: "team", Type: "text", X: 4, Y: 16, W: 148, H: 6, Text: "队伍: {team} ({team_id}) | 文件: {file} ({lang})", Size: 10, Align: "L", Fit: true},
			{ID: "time", Type: "text", X: 4, Y: 24, W: 148, H: 6, Text: "打印时间: {time} | 扫码核销派送或卡纸一键重打", Size: 10, Align: "L", Fit: true},
			{ID: "qr", Type: "qr", X: 158, Y: 2, W: 29, H: 29},
		},
		CompactHeader:   "{room}  {seat}  {team}  {file}",
		CompactQR:       true,
		CodeFontSize:    9,
		ShowLineNumbers: true,
		SyntaxColor:     true,
	}
}

// Placeholders 可用占位符（label 用于编辑器，sample 为画布上的示例值）
var Placeholders = map[string][]map[string]string{
	KindSticker: {
		{"key": "{seat}", "label": "机位号", "sample": "A-01"}, {"key": "{room}", "label": "机房", "sample": "1 号机房"},
		{"key": "{team}", "label": "队伍/选手", "sample": "示例队伍"}, {"key": "{org}", "label": "学校", "sample": "示例大学"},
		{"key": "{class}", "label": "班级", "sample": "计科 2401"}, {"key": "{account}", "label": "OJ 账号", "sample": "team001"},
		{"key": "{password}", "label": "OJ 密码", "sample": "Xy7#k2Pq"}, {"key": "{team_id}", "label": "队伍编号", "sample": "T001"},
		{"key": "{contest}", "label": "赛事名称", "sample": "程序设计竞赛"},
	},
	KindPrintCover: {
		{"key": "{seat}", "label": "机位号", "sample": "A-01"}, {"key": "{room}", "label": "机房", "sample": "1 号机房"},
		{"key": "{team}", "label": "队伍/选手", "sample": "示例队伍"}, {"key": "{team_id}", "label": "队伍编号", "sample": "T001"},
		{"key": "{file}", "label": "文件名", "sample": "main.cpp"}, {"key": "{lang}", "label": "语言", "sample": "C++"},
		{"key": "{time}", "label": "打印时间", "sample": "14:05:32"}, {"key": "{job}", "label": "任务号", "sample": "prt_8f3a"},
		{"key": "{pages}", "label": "代码行数", "sample": "86"},
	},
	KindReceipt: {
		{"key": "{room}", "label": "机房", "sample": "1 号机房"}, {"key": "{seat}", "label": "机位号", "sample": "A-01"},
		{"key": "{problem}", "label": "题号", "sample": "C"}, {"key": "{color}", "label": "气球颜色", "sample": "红色"},
		{"key": "{team}", "label": "队伍/选手", "sample": "示例队伍"}, {"key": "{org}", "label": "学校", "sample": "示例大学"},
		{"key": "{time}", "label": "生成时间", "sample": "14:05:32"}, {"key": "{task}", "label": "任务号", "sample": "bt_8f3a21"},
		{"key": "{reprint}", "label": "重打次数", "sample": "1"}, {"key": "{contest}", "label": "赛事名称", "sample": "程序设计竞赛"},
	},
}

// Expand 替换占位符，并压缩多余空白与首尾分隔符
func Expand(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	out = strings.Join(strings.Fields(out), " ")
	return strings.Trim(out, " ·|/-")
}

// RGB 解析 #RRGGBB，失败返回 def
func RGB(hex string, def [3]int) [3]int {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) != 6 {
		return def
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return def
	}
	return [3]int{int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}
}

func clampF(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

func normElems(els []Elem, maxW, maxH float64) []Elem {
	out := make([]Elem, 0, len(els))
	for i, e := range els {
		if len(out) >= 30 {
			break
		}
		switch e.Type {
		case "text", "qr", "rect", "line", "barcode":
		default:
			continue
		}
		if e.ID == "" {
			e.ID = fmt.Sprintf("e%d", i+1)
		}
		e.W = clampF(e.W, 0.2, maxW)
		e.H = clampF(e.H, 0.2, maxH)
		e.X = clampF(e.X, -e.W+1, maxW-1)
		e.Y = clampF(e.Y, -e.H+1, maxH-1)
		if e.Type == "qr" {
			e.W = math.Max(e.W, 6)
			e.H = e.W
		}
		if e.Type == "text" {
			if e.Size <= 0 {
				e.Size = 10
			}
			e.Size = clampF(e.Size, 4, 72)
			if r := []rune(e.Text); len(r) > 200 {
				e.Text = string(r[:200])
			}
		}
		switch e.Align {
		case "L", "C", "R":
		default:
			e.Align = "L"
		}
		e.Border = clampF(e.Border, 0, 3)
		switch e.When {
		case "", "first_blood", "not_first_blood", "reprint":
		default:
			e.When = ""
		}
		out = append(out, e)
	}
	return out
}

// linesToElems 把旧版按行模板转换为元素
func linesToElems(lines []Line, x, y, w float64) []Elem {
	els := []Elem{}
	for i, l := range lines {
		size := l.Size
		if size <= 0 {
			size = 10
		}
		h := size * 0.3528 * 1.35
		els = append(els, Elem{ID: fmt.Sprintf("l%d", i+1), Type: "text", X: x, Y: y, W: w, H: h, Text: l.Text, Size: size, Bold: l.Bold, Align: l.Align, Color: l.Color, Fit: true})
		y += h
	}
	return els
}

// Normalize 修正越界值，并把旧版模板转换为元素
func (t *StickerTemplate) Normalize() {
	if t.Cols <= 0 || t.Cols > 6 {
		t.Cols = 2
	}
	if t.Rows <= 0 || t.Rows > 12 {
		t.Rows = 5
	}
	cw, ch := StickerCell(t.Cols, t.Rows)
	if len(t.Elements) == 0 && len(t.Lines) > 0 {
		qr := t.ShowQR == nil || *t.ShowQR
		qs := t.QRSizeMM
		if qs <= 0 {
			qs = 24
		}
		tx, tw := 4.0, cw-8
		if qr {
			tw -= qs + 3
			if t.QRPos == "left" {
				tx += qs + 3
			}
		}
		t.Elements = linesToElems(t.Lines, tx, 3, tw)
		if qr {
			qx := cw - qs - 3
			if t.QRPos == "left" {
				qx = 3
			}
			t.Elements = append(t.Elements, Elem{ID: "qr", Type: "qr", X: qx, Y: 3, W: qs, H: qs})
		}
	}
	t.Lines, t.ShowQR, t.QRSizeMM, t.QRPos = nil, nil, 0, ""
	t.Elements = normElems(t.Elements, cw, ch)
}

func (t *CoverTemplate) Normalize() {
	if t.BannerH <= 0 {
		t.BannerH = 36
	}
	t.BannerH = clampF(t.BannerH, 12, 120)
	if len(t.Elements) == 0 && len(t.Lines) > 0 {
		qr := t.ShowQR == nil || *t.ShowQR
		w := 186.0
		if qr {
			w = 150
		}
		t.Elements = linesToElems(t.Lines, 4, 3, w)
		if qr {
			t.Elements = append(t.Elements, Elem{ID: "qr", Type: "qr", X: 158, Y: 2, W: 29, H: 29})
		}
	}
	t.Lines, t.ShowQR = nil, nil
	if t.CodeFontSize <= 0 {
		t.CodeFontSize = 9
	}
	t.CodeFontSize = clampF(t.CodeFontSize, 6, 14)
	t.Elements = normElems(t.Elements, CoverWidth, t.BannerH)
	if r := []rune(t.Footer); len(r) > 200 {
		t.Footer = string(r[:200])
	}
	if r := []rune(t.CompactHeader); len(r) > 200 {
		t.CompactHeader = string(r[:200])
	}
}

func loadRaw(db *sql.DB, contestID, kind string) string {
	var raw string
	_ = db.QueryRow(`SELECT template_json FROM print_templates WHERE contest_id=? AND kind=?`, contestID, kind).Scan(&raw)
	return raw
}

// LoadSticker 读取赛事桌签模板，未保存时返回默认值
func LoadSticker(db *sql.DB, contestID string) (StickerTemplate, bool) {
	t := DefaultSticker()
	custom := false
	if raw := loadRaw(db, contestID, KindSticker); raw != "" {
		var c StickerTemplate
		if json.Unmarshal([]byte(raw), &c) == nil {
			t, custom = c, true
		}
	}
	t.Normalize()
	return t, custom
}

// LoadCover 读取代码打印封面模板
func LoadCover(db *sql.DB, contestID string) (CoverTemplate, bool) {
	t := DefaultCover()
	custom := false
	if raw := loadRaw(db, contestID, KindPrintCover); raw != "" {
		var c CoverTemplate
		if json.Unmarshal([]byte(raw), &c) == nil {
			t, custom = c, true
		}
	}
	t.Normalize()
	return t, custom
}

// ParseSticker / ParseCover 解析前端提交的模板
func ParseSticker(body []byte) (StickerTemplate, error) {
	var t StickerTemplate
	if err := json.Unmarshal(body, &t); err != nil {
		return t, err
	}
	t.Normalize()
	return t, nil
}

func ParseCover(body []byte) (CoverTemplate, error) {
	var t CoverTemplate
	if err := json.Unmarshal(body, &t); err != nil {
		return t, err
	}
	t.Normalize()
	return t, nil
}

// Save 保存模板
func Save(db *sql.DB, contestID, kind string, body []byte) (any, error) {
	var v any
	var err error
	switch kind {
	case KindSticker:
		v, err = ParseSticker(body)
	case KindPrintCover:
		v, err = ParseCover(body)
	case KindReceipt:
		v, err = ParseReceipt(body)
	default:
		return nil, fmt.Errorf("未知模板类型 %q", kind)
	}
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(v)
	now := time.Now().Format(time.RFC3339)
	if _, err := db.Exec(`DELETE FROM print_templates WHERE contest_id=? AND kind=?`, contestID, kind); err != nil {
		return nil, err
	}
	if _, err := db.Exec(`INSERT INTO print_templates (contest_id, kind, template_json, updated_at) VALUES (?, ?, ?, ?)`, contestID, kind, string(b), now); err != nil {
		return nil, err
	}
	return v, nil
}

// Reset 删除自定义模板（恢复默认）
func Reset(db *sql.DB, contestID, kind string) error {
	_, err := db.Exec(`DELETE FROM print_templates WHERE contest_id=? AND kind=?`, contestID, kind)
	return err
}

// DrawOpts 绘制参数
type DrawOpts struct {
	FontFam string
	// 元素坐标缩放（桌签行列与模板不同时按单元格比例缩放）
	SX, SY float64
	Vars   map[string]string
	Conv   func(string) string // 无中文字体时转换文本
	// QR 在 (x,y) 绘制边长 size 的二维码
	QR func(x, y, size float64)
}

// DrawElems 以 (ox,oy) 为原点绘制模板元素
func DrawElems(pdf *gofpdf.Fpdf, ox, oy float64, els []Elem, o DrawOpts) {
	if o.SX <= 0 {
		o.SX = 1
	}
	if o.SY <= 0 {
		o.SY = 1
	}
	fs := math.Min(o.SX, o.SY)
	for _, e := range els {
		x, y, w, h := ox+e.X*o.SX, oy+e.Y*o.SY, e.W*o.SX, e.H*o.SY
		switch e.Type {
		case "rect":
			style := ""
			if e.Fill != "" {
				c := RGB(e.Fill, [3]int{240, 244, 255})
				pdf.SetFillColor(c[0], c[1], c[2])
				style += "F"
			}
			if e.Border > 0 {
				c := RGB(e.Color, [3]int{15, 23, 42})
				pdf.SetDrawColor(c[0], c[1], c[2])
				pdf.SetLineWidth(e.Border)
				style += "D"
			}
			if style != "" {
				pdf.Rect(x, y, w, h, style)
			}
		case "line":
			c := RGB(e.Color, [3]int{15, 23, 42})
			pdf.SetFillColor(c[0], c[1], c[2])
			pdf.Rect(x, y, w, h, "F")
		case "qr":
			if o.QR != nil {
				s := math.Min(w, h)
				o.QR(x, y, s)
			}
		case "text":
			txt := Expand(e.Text, o.Vars)
			if txt == "" {
				continue
			}
			if o.Conv != nil {
				txt = o.Conv(txt)
			}
			style := ""
			if e.Bold {
				style = "B"
			}
			size := e.Size * fs
			pdf.SetFont(o.FontFam, style, size)
			if e.Fit {
				for size > 4 && pdf.GetStringWidth(txt) > w {
					size -= 0.5
					pdf.SetFont(o.FontFam, style, size)
				}
			}
			for pdf.GetStringWidth(txt) > w && len([]rune(txt)) > 1 {
				r := []rune(txt)
				txt = string(r[:len(r)-1])
			}
			c := RGB(e.Color, [3]int{15, 23, 42})
			pdf.SetTextColor(c[0], c[1], c[2])
			pdf.SetXY(x, y)
			pdf.CellFormat(w, h, txt, "", 0, e.Align+"M", false, 0, "")
		}
	}
	pdf.SetTextColor(15, 23, 42)
	pdf.SetDrawColor(0, 0, 0)
	pdf.SetLineWidth(0.2)
}
