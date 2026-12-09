package workbench

import (
	"context"

	api "github.com/your-org/diet-app/api/gen/openapi/workbenchapi"
	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
)

// ReadLabel 是營養標示讀取（模組二 Phase 5）：與冷啟動上傳的 LabelService.ParseLabel 同一流程，
// 暫存影像帶有欄位真值時，Python 另以 E2 的判定（evaluation.label.compare_fields）逐格比對。
// 數值一律是十進位字串，Go 原樣轉送，不經浮點數。
func (s *Service) ReadLabel(ctx context.Context, req api.ConfigRequest) (api.LabelReadResult, error) {
	var out api.LabelReadResult
	cfg, err := overrideJSON(req.Config)
	if err != nil {
		return out, err
	}
	resp, err := s.ai.ReadLabel(ctx, &dietaiv1.ReadLabelRequest{ImageId: req.ImageId, ConfigJson: cfg})
	if err != nil {
		return out, err
	}
	r := resp.GetReading()
	img, err := imageOutput(r.GetImage())
	if err != nil {
		return out, err
	}
	steps, err := stepList(r.GetSteps())
	if err != nil {
		return out, err
	}
	out = api.LabelReadResult{
		Image:     img,
		Quad:      pointList(r.GetQuad()),
		Columns:   nonNil(r.GetColumns()),
		Cells:     make([]api.LabelReadingCell, 0, len(r.GetCells())),
		Fields:    make([]api.LabelFieldValues, 0, len(r.GetFields())),
		Lines:     nonNil(r.GetLines()),
		Boxes:     make([]api.OcrBox, 0, len(r.GetBoxes())),
		Checks:    make([]api.LabelRuleCheck, 0, len(r.GetChecks())),
		OcrEngine: r.GetOcrEngine(),
		Warnings:  nonNil(r.GetWarnings()),
		Steps:     steps,
	}
	for _, c := range r.GetCells() {
		q := labelQuantity(c.GetQuantity())
		out.Cells = append(out.Cells, api.LabelReadingCell{Field: c.GetField(), Basis: c.GetBasis(), Value: q.Value, Unit: q.Unit})
	}
	for _, f := range r.GetFields() {
		values := make([]api.LabelQuantity, 0, len(f.GetValues()))
		for _, v := range f.GetValues() {
			values = append(values, labelQuantity(v))
		}
		out.Fields = append(out.Fields, api.LabelFieldValues{Field: f.GetField(), Values: values})
	}
	for _, b := range r.GetBoxes() {
		out.Boxes = append(out.Boxes, api.OcrBox{Text: b.GetText(), X: b.GetX(), Y: b.GetY(), W: b.GetW(), H: b.GetH(), Score: b.GetScore()})
	}
	for _, c := range r.GetChecks() {
		out.Checks = append(out.Checks, api.LabelRuleCheck{Rule: c.GetRule(), Passed: c.GetPassed(), Detail: c.GetDetail()})
	}
	if t := resp.GetTruth(); t != nil {
		score := &api.LabelTruthScore{
			Columns: nonNil(t.GetColumns()),
			Correct: t.GetCorrect(),
			Total:   t.GetTotal(),
			Cells:   make([]api.LabelTruthCell, 0, len(t.GetCells())),
		}
		for _, c := range t.GetCells() {
			cell := api.LabelTruthCell{
				Field: c.GetField(), Column: c.GetColumn(), Expected: labelQuantity(c.GetExpected()), Correct: c.GetCorrect(),
			}
			if c.GetGot() != nil { // 沒讀到時 Python 不設定
				got := labelQuantity(c.GetGot())
				cell.Got = &got
			}
			score.Cells = append(score.Cells, cell)
		}
		out.Truth = score
	}
	if e := resp.GetTruthError(); e != "" {
		out.TruthError = &e
	}
	return out, nil
}

func labelQuantity(q *dietaiv1.LabelQuantity) api.LabelQuantity {
	return api.LabelQuantity{Value: q.GetValue(), Unit: q.GetUnit()}
}
