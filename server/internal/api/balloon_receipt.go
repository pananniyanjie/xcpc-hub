package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"xcpc-hub/server/internal/printtpl"
)

// 气球回执位图：
//   GET /api/v1/balloons/{id}/receipt?format=escpos|png
// 服务端按赛事的回执模板（print_templates kind=receipt）渲染 1 位位图；
// escpos 返回可直接写入热敏打印机的 ESC/POS 光栅指令，png 用于预览。

func receiptDataFromTask(t map[string]any, contestName string) printtpl.ReceiptData {
	str := func(k string) string { v, _ := t[k].(string); return v }
	reprints, _ := t["reprint_count"].(int)
	fb, _ := t["is_first_blood"].(bool)
	ts := str("created_at")
	if tt, err := time.Parse(time.RFC3339, ts); err == nil {
		ts = tt.Local().Format("15:04:05")
	} else if len(ts) >= 19 {
		ts = ts[11:19]
	}
	id := str("id")
	color := str("color_name")
	if color == "" {
		color = str("rgb")
	}
	return printtpl.ReceiptData{
		Vars: map[string]string{
			"room": str("room_name"), "seat": str("seat_code"), "problem": str("problem_label"), "color": color,
			"team": str("team_name"), "org": str("organization"), "time": ts, "task": id,
			"reprint": fmt.Sprint(reprints), "contest": contestName,
		},
		FirstBlood: fb, Reprint: reprints > 0, ScanCode: str("scan_code"), BarCode: id,
	}
}

func sampleReceiptData(kind string) printtpl.ReceiptData {
	v := map[string]string{}
	for _, p := range printtpl.Placeholders[kind] {
		v[strings.Trim(p["key"], "{}")] = p["sample"]
	}
	return printtpl.ReceiptData{Vars: v, FirstBlood: true, Reprint: true, ScanCode: "XCPC1:BAL:preview", BarCode: "bt_8f3a21"}
}

func writeReceipt(w http.ResponseWriter, format string, tpl printtpl.ReceiptTemplate, d printtpl.ReceiptData) {
	img := printtpl.RenderReceipt(tpl, d)
	if format == "escpos" {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Receipt-Width", fmt.Sprint(img.Bounds().Dx()))
		w.Header().Set("X-Receipt-Height", fmt.Sprint(img.Bounds().Dy()))
		_, _ = w.Write(printtpl.ReceiptEscPos(img))
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(printtpl.ReceiptPNG(img))
}

func (s *Server) handleBalloonReceipt(w http.ResponseWriter, r *http.Request) {
	t := s.LogiSvc.GetBalloonTaskDetail(r.PathValue("id"))
	if t == nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "气球任务不存在"})
		return
	}
	cid, _ := t["contest_id"].(string)
	var cname string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(name,'') FROM contests WHERE id=?`, cid).Scan(&cname)
	tpl, _ := printtpl.LoadReceipt(s.Store.DB, cid)
	// 预览“重打”效果：?reprint=1 时按下一次重打渲染
	d := receiptDataFromTask(t, cname)
	if r.URL.Query().Get("reprint") == "1" && !d.Reprint {
		d.Reprint, d.Vars["reprint"] = true, "1"
	}
	writeReceipt(w, r.URL.Query().Get("format"), tpl, d)
}
