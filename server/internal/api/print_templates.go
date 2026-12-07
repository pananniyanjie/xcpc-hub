package api

import (
	"encoding/json"
	"io"
	"net/http"

	"xcpc-hub/server/internal/domain/logistics"
	"xcpc-hub/server/internal/domain/room"
	"xcpc-hub/server/internal/printtpl"
)

// 座位贴纸 / 代码打印封面的自定义模板（验收问题 #9）
//   GET    /api/v1/contests/{cid}/print-templates/{kind}          读取（含默认值、占位符说明）
//   PUT    /api/v1/contests/{cid}/print-templates/{kind}          保存
//   DELETE /api/v1/contests/{cid}/print-templates/{kind}          恢复默认
//   POST   /api/v1/contests/{cid}/print-templates/{kind}/preview  用提交的（未保存）模板渲染预览 PDF

func validTplKind(k string) bool {
	return k == printtpl.KindSticker || k == printtpl.KindPrintCover || k == printtpl.KindReceipt
}

func (s *Server) handleGetPrintTemplate(w http.ResponseWriter, r *http.Request) {
	cid, kind := r.PathValue("cid"), r.PathValue("kind")
	if !validTplKind(kind) {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未知模板类型"})
		return
	}
	var tpl, def any
	var custom bool
	switch kind {
	case printtpl.KindSticker:
		tpl, custom = printtpl.LoadSticker(s.Store.DB, cid)
		def = printtpl.DefaultSticker()
	case printtpl.KindReceipt:
		tpl, custom = printtpl.LoadReceipt(s.Store.DB, cid)
		def = printtpl.DefaultReceipt()
	default:
		tpl, custom = printtpl.LoadCover(s.Store.DB, cid)
		def = printtpl.DefaultCover()
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"kind": kind, "template": tpl, "default": def, "custom": custom,
		"placeholders": printtpl.Placeholders[kind],
	})
}

func (s *Server) handleSavePrintTemplate(w http.ResponseWriter, r *http.Request) {
	cid, kind := r.PathValue("cid"), r.PathValue("kind")
	if !validTplKind(kind) {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未知模板类型"})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	v, err := printtpl.Save(s.Store.DB, cid, kind, raw)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "模板格式错误：" + err.Error()})
		return
	}
	s.auditFromReq(r, cid, "print_template.save", "print_template", kind, "", "low")
	respondJSON(w, http.StatusOK, map[string]any{"template": v, "custom": true})
}

func (s *Server) handleResetPrintTemplate(w http.ResponseWriter, r *http.Request) {
	cid, kind := r.PathValue("cid"), r.PathValue("kind")
	if !validTplKind(kind) {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未知模板类型"})
		return
	}
	if err := printtpl.Reset(s.Store.DB, cid, kind); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.auditFromReq(r, cid, "print_template.reset", "print_template", kind, "", "low")
	respondJSON(w, http.StatusOK, map[string]any{"custom": false})
}

var previewCode = []string{
	"#include <bits/stdc++.h>",
	"using namespace std;",
	"",
	"// 预览：示例代码",
	"int main() {",
	"    int n; cin >> n;",
	"    long long s = 0;",
	"    for (int i = 1; i <= n; i++) s += i;",
	"    cout << s << endl;",
	"    return 0;",
	"}",
}

func (s *Server) handlePreviewPrintTemplate(w http.ResponseWriter, r *http.Request) {
	cid, kind := r.PathValue("cid"), r.PathValue("kind")
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	var pdf []byte
	var err error
	switch kind {
	case printtpl.KindSticker:
		t := printtpl.DefaultSticker()
		if err = json.Unmarshal(raw, &t); err != nil {
			break
		}
		t.Normalize()
		pdf, err = s.RoomSvc.RenderMaterialsPDF(cid, "stickers", room.StickerGridSpec{Template: &t, Limit: t.Cols * t.Rows})
	case printtpl.KindReceipt:
		var body struct {
			printtpl.ReceiptTemplate
			FirstBlood *bool `json:"sample_first_blood"`
			Reprint    *bool `json:"sample_reprint"`
		}
		body.ReceiptTemplate = printtpl.DefaultReceipt()
		if err = json.Unmarshal(raw, &body); err != nil {
			break
		}
		body.ReceiptTemplate.Normalize()
		d := sampleReceiptData(kind)
		if body.FirstBlood != nil {
			d.FirstBlood = *body.FirstBlood
		}
		if body.Reprint != nil {
			d.Reprint = *body.Reprint
		}
		writeReceipt(w, r.URL.Query().Get("format"), body.ReceiptTemplate, d)
		return
	case printtpl.KindPrintCover:
		var body struct {
			printtpl.CoverTemplate
			WithCover *bool `json:"with_cover"`
		}
		body.CoverTemplate = printtpl.DefaultCover()
		if err = json.Unmarshal(raw, &body); err != nil {
			break
		}
		body.CoverTemplate.Normalize()
		withCover := body.WithCover == nil || *body.WithCover
		pdf, err = logistics.RenderCodePrintPDF(body.CoverTemplate, "prt_preview", "1 号机房", "A-01", "team_demo", "示例队伍", "main.cpp", "C++", "XCPC1:PRT:preview", previewCode, withCover)
	default:
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未知模板类型"})
		return
	}
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="preview.pdf"`)
	_, _ = w.Write(pdf)
}
