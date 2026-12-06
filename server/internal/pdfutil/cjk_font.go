package pdfutil

import (
	"os"
	"sync"

	"github.com/jung-kurt/gofpdf"
)

var (
	fontOnce   sync.Once
	cachedTTF  []byte
	cachedPath string
)

var candidateCJKFontPaths = []string{
	// Windows system pure TTF CJK fonts
	`C:\Windows\Fonts\simhei.ttf`,
	`C:\Windows\Fonts\Deng.ttf`,
	`C:\Windows\Fonts\simkai.ttf`,
	`C:\Windows\Fonts\simfang.ttf`,
	// Linux / Docker Noto / WenQuanYi CJK TTF fonts
	"/usr/share/fonts/noto/NotoSansSC-Regular.ttf",
	"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttf",
	"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttf",
	"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttf",
	"/usr/share/fonts/truetype/wqy/wqy-microhei.ttf",
	"/usr/share/fonts/wqy-microhei/wqy-microhei.ttc",
	// macOS fallback
	"/System/Library/Fonts/STHeiti Medium.ttc",
}

func loadCJKFontBytes() ([]byte, string) {
	fontOnce.Do(func() {
		if envPath := os.Getenv("XCPC_PDF_FONT_PATH"); envPath != "" {
			if b, err := os.ReadFile(envPath); err == nil && len(b) > 0 {
				cachedTTF = b
				cachedPath = envPath
				return
			}
		}
		for _, p := range candidateCJKFontPaths {
			if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
				cachedTTF = b
				cachedPath = p
				return
			}
		}
	})
	return cachedTTF, cachedPath
}

// BindCJKFont registers a UTF-8 CJK TrueType font onto the given gofpdf document.
// Returns the registered font family name ("CJK") and true when CJK rendering is active,
// or ("Helvetica", false) if no system/configured TTF font could be found.
func BindCJKFont(pdf *gofpdf.Fpdf) (family string, ok bool) {
	ttf, _ := loadCJKFontBytes()
	if len(ttf) == 0 {
		return "Helvetica", false
	}
	pdf.AddUTF8FontFromBytes("CJK", "", ttf)
	pdf.AddUTF8FontFromBytes("CJK", "B", ttf)
	if pdf.Error() != nil {
		pdf.ClearError()
		return "Helvetica", false
	}
	return "CJK", true
}

// LoadedFontPath returns the resolved CJK font path (for diagnostics & tests).
func LoadedFontPath() string {
	_, p := loadCJKFontBytes()
	return p
}

// CJKFontBytes 返回已找到的中文 TrueType 字体数据（供位图渲染使用），找不到时返回 nil
func CJKFontBytes() []byte {
	b, _ := loadCJKFontBytes()
	return b
}
