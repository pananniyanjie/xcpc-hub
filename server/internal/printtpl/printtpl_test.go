package printtpl

import (
	"bytes"
	"testing"

	"github.com/jung-kurt/gofpdf"
)

func TestExpandAndNormalize(t *testing.T) {
	if got := Expand("{org} {class}", map[string]string{"org": "某大学", "class": ""}); got != "某大学" {
		t.Fatalf("got %q", got)
	}
	if Expand("{seat} · {room}", map[string]string{"seat": "A1", "room": ""}) != "A1" {
		t.Fatal("trailing separator not trimmed")
	}
	st := StickerTemplate{Cols: 99, Rows: -1, Elements: []Elem{
		{Type: "text", X: 500, Y: 2, W: 1000, H: 5, Size: 100, Align: "?"},
		{Type: "qr", X: 1, Y: 1, W: 20, H: 5},
		{Type: "evil", X: 1, Y: 1, W: 1, H: 1},
	}}
	st.Normalize()
	cw, _ := StickerCell(2, 5)
	if st.Cols != 2 || st.Rows != 5 || len(st.Elements) != 2 {
		t.Fatalf("normalize: %+v", st)
	}
	e := st.Elements[0]
	if e.W != cw || e.X > cw || e.Size != 72 || e.Align != "L" || e.ID == "" {
		t.Fatalf("text elem: %+v", e)
	}
	if q := st.Elements[1]; q.W != q.H {
		t.Fatalf("qr not square: %+v", q)
	}
	if c := RGB("#ff8000", [3]int{}); c != [3]int{255, 128, 0} {
		t.Fatalf("rgb %v", c)
	}
}

func TestLegacyLinesConverted(t *testing.T) {
	no := false
	st := StickerTemplate{Cols: 2, Rows: 5, Lines: []Line{{Text: "{seat}", Size: 18}, {Text: "{team}", Size: 11}}, ShowQR: &no}
	st.Normalize()
	if len(st.Elements) != 2 || st.Elements[1].Y <= st.Elements[0].Y || st.Lines != nil {
		t.Fatalf("legacy: %+v", st)
	}
	cv := CoverTemplate{Lines: []Line{{Text: "x"}}}
	cv.Normalize()
	if len(cv.Elements) != 2 || cv.BannerH != 36 { // 文字 + 默认二维码
		t.Fatalf("legacy cover: %+v", cv)
	}
}

func TestDrawElems(t *testing.T) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	qr := 0
	tpl := DefaultSticker()
	DrawElems(pdf, 8, 12, tpl.Elements, DrawOpts{FontFam: "Helvetica", SX: 0.5, SY: 0.5, Vars: map[string]string{"seat": "A1"}, QR: func(x, y, s float64) {
		qr++
		if s != 12 {
			t.Errorf("qr scaled size = %v", s)
		}
	}})
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil || qr != 1 {
		t.Fatalf("draw: err=%v qr=%d", err, qr)
	}
}
