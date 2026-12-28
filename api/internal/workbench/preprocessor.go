package workbench

import (
	"context"
	"log/slog"
	"net/http"

	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
	"github.com/your-org/diet-app/api/internal/coldstart"
	"github.com/your-org/diet-app/api/internal/platform/requestid"
)

// Preprocessor 以 Python 的 PreprocessService 與 LabelService 實作 coldstart.Preprocessor：
// 每張照片做品質檢查；條碼照片另做條碼解碼，營養標示照片另做標示前處理（只取四角與警告）
// 與營養標示讀取（LabelService.ParseLabel，結果預填到草稿）。
//
// 與 Service 不同，這裡直接送出影像本體（ImageInput.Encoded）而非 image_id，因此不依賴 Python
// 的開發模式暫存區，只需要正式的服務。所有呼叫都用預設設定（不帶覆寫）。
//
// 營養標示讀取在 Python 內會再做一次前處理；仍保留單獨的 PreprocessLabel，原因有二：
//   - OCR 引擎無法使用或逾時時，照樣取得四角與前處理警告。
//   - ParseLabelResponse.warnings 混合前處理與讀取階段的代碼，分不出哪些屬於照片本身
//     （Warnings）、哪些屬於讀取結果（LabelReading.Warnings）；要合併成一次呼叫需先改 proto。
//
// 兩個呼叫直接附上檔案時，Python 都不回傳處理後的影像（只供工作台檢視），回應只有寬高。
type Preprocessor struct {
	ai     dietaiv1.PreprocessServiceClient
	label  dietaiv1.LabelServiceClient
	logger *slog.Logger
}

// NewPreprocessor 以兩個服務的客戶端建立 Preprocessor（正式皆為 aiclient.Client）；
// label 為 nil 時不做營養標示讀取。
func NewPreprocessor(ai dietaiv1.PreprocessServiceClient, label dietaiv1.LabelServiceClient) *Preprocessor {
	return &Preprocessor{ai: ai, label: label, logger: slog.Default()}
}

// WithLogger 設定用於記錄前處理 5xx 內部錯誤的日誌器；nil 時沿用既有設定。
func (p *Preprocessor) WithLogger(logger *slog.Logger) *Preprocessor {
	if logger != nil {
		p.logger = logger
	}
	return p
}

// formatError 依 api/CLAUDE.md 規則產出要寫入資料庫並回給前端的錯誤訊息：
// 4xx（例如無法解碼、OCR_UNAVAILABLE）保留明確原因；5xx（連線失敗、逾時、內部例外）
// 只寫固定訊息與 request_id，內部原文僅記進日誌，避免洩漏主機位址或例外細節。
func (p *Preprocessor) formatError(ctx context.Context, stage string, err error) string {
	e := toError(err)
	if e.Status < http.StatusInternalServerError {
		return stage + "：" + e.Message
	}
	reqID := requestid.From(ctx)
	if p.logger != nil {
		p.logger.ErrorContext(ctx, "coldstart: 前處理失敗",
			"request_id", reqID, "stage", stage, "code", e.Code, "err", err)
	}
	msg := stage + "：伺服器發生未預期的錯誤"
	if reqID != "" {
		msg += "（request_id：" + reqID + "）"
	}
	return msg
}

var _ coldstart.Preprocessor = (*Preprocessor)(nil)

// Preprocess 依照片種類依序呼叫 Python。依 coldstart.Preprocessor 的約定不回傳錯誤：
// 任一步失敗就把原因寫進 Error 並回傳已取得的部分結果，前處理失敗不會讓上傳失敗。
//
// 各呼叫依序執行；ctx 由 coldstart.Service 傳入，沒有期限時每次呼叫各自套用 aiclient 的預設逾時。
func (p *Preprocessor) Preprocess(ctx context.Context, kind coldstart.Kind, data []byte) coldstart.ImagePreprocess {
	out := coldstart.ImagePreprocess{Warnings: []string{}}
	// 每次呼叫各建一個 ImageInput（共用同一份 data，不複製位元組）
	input := func() *dietaiv1.ImageInput {
		return &dietaiv1.ImageInput{Source: &dietaiv1.ImageInput_Encoded{Encoded: data}}
	}
	// 品質檢查與後續步驟可能回報相同的警告代碼，合併時去除重複並保留先後順序
	addWarnings := func(ws []string) {
		for _, w := range ws {
			if !contains(out.Warnings, w) {
				out.Warnings = append(out.Warnings, w)
			}
		}
	}

	q, err := p.ai.CheckQuality(ctx, &dietaiv1.CheckQualityRequest{Image: input()})
	if err != nil {
		out.Error = p.formatError(ctx, "品質檢查失敗", err)
		return out
	}
	// 品質未通過仍繼續做條碼／標示前處理，結果一併記錄；指標為 nil 表示品質檢查沒有執行成功
	passed := q.GetPassed()
	out.QualityPassed = &passed
	addWarnings(q.GetWarnings())

	switch kind {
	case coldstart.KindBarcode:
		resp, err := p.ai.DecodeBarcode(ctx, &dietaiv1.DecodeBarcodeRequest{Image: input()})
		if err != nil {
			out.Error = p.formatError(ctx, "條碼解碼失敗", err)
			return out
		}
		for _, h := range resp.GetHits() {
			out.Barcodes = append(out.Barcodes, coldstart.BarcodeHit{Format: h.GetFormat(), Text: h.GetText()})
		}
		addWarnings(resp.GetWarnings())
	case coldstart.KindLabel:
		resp, err := p.ai.PreprocessLabel(ctx, &dietaiv1.PreprocessLabelRequest{Image: input()})
		if err != nil {
			out.Error = p.formatError(ctx, "營養標示前處理失敗", err)
			return out
		}
		for _, pt := range resp.GetQuad() {
			out.LabelQuad = append(out.LabelQuad, coldstart.Point{X: pt.GetX(), Y: pt.GetY()})
		}
		addWarnings(resp.GetWarnings())
		if p.label == nil {
			return out
		}
		read, err := p.label.ParseLabel(ctx, &dietaiv1.ParseLabelRequest{Image: input()})
		if err != nil {
			// 四角與前處理警告已取得，只記錄讀取失敗的原因（例如 OCR_UNAVAILABLE、逾時）
			out.Error = p.formatError(ctx, "營養標示讀取失敗", err)
			return out
		}
		out.LabelReading = labelReading(read)
	}
	return out
}

// labelReading 把 ParseLabelResponse 轉成冷啟動保存的摘要；OCR 文字框與影像不保存（只需文字行對照原圖）。
// 讀取階段的警告放在 LabelReading.Warnings；前處理的警告已由 PreprocessLabel 取得，不重複合併。
func labelReading(r *dietaiv1.ParseLabelResponse) *coldstart.LabelReading {
	out := &coldstart.LabelReading{
		Columns:   nonNil(r.GetColumns()),
		Cells:     []coldstart.LabelCell{},
		Lines:     nonNil(r.GetLines()),
		Checks:    []coldstart.RuleCheck{},
		OCREngine: r.GetOcrEngine(),
		Warnings:  nonNil(r.GetWarnings()),
	}
	for _, c := range r.GetCells() {
		out.Cells = append(out.Cells, coldstart.LabelCell{
			Field: c.GetField(), Basis: c.GetBasis(),
			Value: c.GetQuantity().GetValue(), Unit: c.GetQuantity().GetUnit(),
		})
	}
	for _, c := range r.GetChecks() {
		out.Checks = append(out.Checks, coldstart.RuleCheck{Rule: c.GetRule(), Passed: c.GetPassed(), Detail: c.GetDetail()})
	}
	return out
}

// contains 回報 xs 是否含有 x；警告清單很短，線性搜尋即可。
func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
