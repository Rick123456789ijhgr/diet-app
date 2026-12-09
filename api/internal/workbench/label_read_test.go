package workbench

import (
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"

	api "github.com/your-org/diet-app/api/gen/openapi/workbenchapi"
	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
	"github.com/your-org/diet-app/api/internal/platform/aiclient"
)

func q(value, unit string) *dietaiv1.LabelQuantity {
	return &dietaiv1.LabelQuantity{Value: value, Unit: unit}
}

func TestReadLabel(t *testing.T) {
	var got *dietaiv1.ReadLabelRequest
	ai := &fakeAI{readLabel: func(r *dietaiv1.ReadLabelRequest) (*dietaiv1.ReadLabelResponse, error) {
		got = r
		resp := &dietaiv1.ReadLabelResponse{Reading: &dietaiv1.ParseLabelResponse{
			Cells:     []*dietaiv1.LabelCell{{Field: "protein", Basis: "per_serving", Quantity: q("2.1", "g")}},
			Columns:   []string{"per_serving", "per_100g"},
			Fields:    []*dietaiv1.LabelFieldValues{{Field: "protein", Values: []*dietaiv1.LabelQuantity{q("2.1", "g"), q("7", "g")}}},
			Lines:     []string{"蛋白質 2.1 公克 7.0 公克"},
			Boxes:     []*dietaiv1.OcrTextBox{{Text: "蛋白質", X: 1, Y: 2, W: 3, H: 4, Score: 0.9}},
			Image:     &dietaiv1.ImageOutput{Data: &dietaiv1.ImageOutput_ArtifactId{ArtifactId: "ocr"}, Width: 600, Height: 900},
			Quad:      corners(),
			Checks:    []*dietaiv1.LabelRuleResult{{Rule: "atwater", Passed: false, Detail: "差 25%"}},
			OcrEngine: "fake 1.0",
		}}
		if r.GetImageId() == "with-truth" {
			resp.Truth = &dietaiv1.LabelTruthScore{
				Columns: []string{"per_serving", "per_100g"}, Correct: 1, Total: 2,
				Cells: []*dietaiv1.LabelTruthCell{
					{Field: "protein", Column: "per_serving", Expected: q("2.1", "g"), Got: q("2.1", "g"), Correct: true},
					{Field: "sodium", Column: "per_100g", Expected: q("417", "mg")}, // 沒讀到
				},
			}
		}
		if r.GetImageId() == "bad-truth" {
			resp.TruthError = "protein 的真值 'x' 不是數值"
		}
		return resp, nil
	}}
	srv := newServer(t, ai, true)
	url := srv.URL + "/workbench/v1/dev/label-read"

	res := decode[api.LabelReadResult](t, postJSON(t, url, `{"image_id":"with-truth","config":{"line_overlap":0.6}}`))
	if got.GetImageId() != "with-truth" || got.GetConfigJson() != `{"line_overlap":0.6}` {
		t.Errorf("送給 Python 的請求 = %v", got)
	}
	if res.Image.ArtifactId != "ocr" || len(res.Quad) != 4 || res.OcrEngine != "fake 1.0" || res.Lines[0] != "蛋白質 2.1 公克 7.0 公克" {
		t.Errorf("讀取結果 = %+v", res)
	}
	if res.Cells[0] != (api.LabelReadingCell{Field: "protein", Basis: "per_serving", Value: "2.1", Unit: "g"}) ||
		res.Fields[0].Values[1].Value != "7" || res.Boxes[0].Score != 0.9 || res.Checks[0].Passed {
		t.Errorf("格、欄位、文字框或驗證 = %+v", res)
	}
	if res.Warnings == nil || res.Steps == nil {
		t.Error("空的陣列應輸出 []，不是 null")
	}
	if res.Truth == nil || res.Truth.Correct != 1 || res.Truth.Total != 2 || res.TruthError != nil {
		t.Fatalf("真值 = %+v", res.Truth)
	}
	if c := res.Truth.Cells[0]; c.Got == nil || c.Got.Value != "2.1" || !c.Correct {
		t.Errorf("讀對的格 = %+v", c)
	}
	if c := res.Truth.Cells[1]; c.Got != nil || c.Correct || c.Expected.Value != "417" {
		t.Errorf("沒讀到的格 = %+v", c)
	}

	if res := decode[api.LabelReadResult](t, postJSON(t, url, `{"image_id":"plain"}`)); res.Truth != nil || res.TruthError != nil {
		t.Errorf("沒有真值 = %+v %v", res.Truth, res.TruthError)
	}
	if res := decode[api.LabelReadResult](t, postJSON(t, url, `{"image_id":"bad-truth"}`)); res.TruthError == nil {
		t.Error("真值格式錯誤應回傳 truth_error")
	}
}

func TestReadLabelErrors(t *testing.T) {
	ai := &fakeAI{readLabel: func(*dietaiv1.ReadLabelRequest) (*dietaiv1.ReadLabelResponse, error) {
		return nil, &aiclient.Error{Code: codes.FailedPrecondition, Reason: "OCR_UNAVAILABLE"}
	}}
	resp := postJSON(t, newServer(t, ai, true).URL+"/workbench/v1/dev/label-read", `{"image_id":"x"}`)
	if resp.StatusCode != http.StatusConflict || decode[api.Error](t, resp).Code != "OCR_UNAVAILABLE" {
		t.Errorf("OCR 不可用 = %d", resp.StatusCode)
	}
	// 開發工具未啟用：與其他 /dev 路由相同回 404
	resp = postJSON(t, newServer(t, ai, false).URL+"/workbench/v1/dev/label-read", `{"image_id":"x"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("開發工具未啟用 = %d", resp.StatusCode)
	}
}
