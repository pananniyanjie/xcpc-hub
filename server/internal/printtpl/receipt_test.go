package printtpl

import (
	"bytes"
	"os"
	"testing"
)

func sampleData(fb, rp bool) ReceiptData {
	return ReceiptData{
		Vars:       map[string]string{"room": "1 号机房", "seat": "A-01", "problem": "C", "color": "红色", "team": "示例队伍", "org": "示例大学", "time": "14:05:32", "task": "bt_8f3a21", "reprint": "1"},
		FirstBlood: fb, Reprint: rp, ScanCode: "XCPC1:BAL:xcpc2026:bt_8f3a21:sig", BarCode: "bt_8f3a21",
	}
}

func TestReceiptCollapse(t *testing.T) {
	tpl := DefaultReceipt()
	tpl.Normalize()
	full := RenderReceipt(tpl, sampleData(true, true))
	plain := RenderReceipt(tpl, sampleData(false, false))
	if full.Bounds().Dx() != 384 {
		t.Fatalf("58mm 纸宽应为 384 点，得到 %d", full.Bounds().Dx())
	}
	// 两条条件横幅各 8mm（含间隙）= 128 点
	if d := full.Bounds().Dy() - plain.Bounds().Dy(); d != 128 {
		t.Fatalf("隐藏一血/重打横幅后应收起 128 点，实际 %d", d)
	}
	black := 0
	for _, v := range plain.Pix {
		if v == 0 {
			black++
		} else if v != 255 {
			t.Fatal("位图应只含纯黑白")
		}
	}
	if black < 2000 {
		t.Fatalf("内容过少：%d 个黑点", black)
	}
	if os.Getenv("RECEIPT_PNG") != "" {
		_ = os.WriteFile(os.Getenv("RECEIPT_PNG"), ReceiptPNG(full), 0o644)
	}
}

func TestReceiptEscPos(t *testing.T) {
	tpl := DefaultReceipt()
	tpl.PaperMM = 80
	tpl.Normalize()
	img := RenderReceipt(tpl, sampleData(false, false))
	raw := ReceiptEscPos(img)
	if !bytes.HasPrefix(raw, []byte{0x1b, 0x40, 0x1d, 0x76, 0x30, 0x00, 72, 0}) {
		t.Fatalf("ESC/POS 头不正确：% x", raw[:8])
	}
	H := img.Bounds().Dy()
	bands := (H + 254) / 255
	want := 2 + bands*8 + 72*H + 4 + 4
	if len(raw) != want {
		t.Fatalf("长度 %d，期望 %d", len(raw), want)
	}
}

func TestReceiptBarcode(t *testing.T) {
	tpl := DefaultReceipt()
	tpl.Elements = append(tpl.Elements, Elem{ID: "bc", Type: "barcode", X: 4, Y: 88, W: 40, H: 3})
	tpl.HeightMM = 100
	tpl.Normalize()
	if tpl.Elements[len(tpl.Elements)-1].H != 6 {
		t.Fatal("条码高度应至少 6mm")
	}
	img := RenderReceipt(tpl, sampleData(false, false))
	y := int((88 - 16 + 3) * DotsPerMM) // 两条横幅收起 16mm 后条码中线
	dark := 0
	for x := 0; x < img.Bounds().Dx(); x++ {
		if img.GrayAt(x, y).Y == 0 {
			dark++
		}
	}
	if dark < 40 {
		t.Fatalf("条码行黑点过少：%d", dark)
	}
}
