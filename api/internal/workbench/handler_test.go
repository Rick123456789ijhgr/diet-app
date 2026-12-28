package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	api "github.com/your-org/diet-app/api/gen/openapi/workbenchapi"
	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
	"github.com/your-org/diet-app/api/internal/platform/aiclient"
)

// fakeAI 只實作測試用到的方法；其他方法呼叫到內嵌的 nil 介面會 panic，代表測試寫錯。
type fakeAI struct {
	AIClient
	quality     func(*dietaiv1.CheckQualityRequest) (*dietaiv1.CheckQualityResponse, error)
	putImage    func(*dietaiv1.PutImageRequest) (*dietaiv1.PutImageResponse, error)
	degrade     func(*dietaiv1.DegradeRequest) (*dietaiv1.DegradeResponse, error)
	renderView  func(*dietaiv1.RenderViewRequest) (*dietaiv1.RenderViewResponse, error)
	artifact    func(*dietaiv1.GetArtifactRequest) (*dietaiv1.GetArtifactResponse, error)
	barcode     func(*dietaiv1.DecodeBarcodeRequest) (*dietaiv1.DecodeBarcodeResponse, error)
	invoice     func(*dietaiv1.LocateInvoiceQrRequest) (*dietaiv1.LocateInvoiceQrResponse, error)
	label       func(*dietaiv1.PreprocessLabelRequest) (*dietaiv1.PreprocessLabelResponse, error)
	food        func(*dietaiv1.PreprocessFoodRequest) (*dietaiv1.PreprocessFoodResponse, error)
	readLabel   func(*dietaiv1.ReadLabelRequest) (*dietaiv1.ReadLabelResponse, error)
	catalogItem func(*dietaiv1.GetCatalogItemRequest) (*dietaiv1.GetCatalogItemResponse, error)
	schemasJSON string
}

func (f *fakeAI) CheckQuality(_ context.Context, r *dietaiv1.CheckQualityRequest, _ ...grpc.CallOption) (*dietaiv1.CheckQualityResponse, error) {
	return f.quality(r)
}

func (f *fakeAI) ReadLabel(_ context.Context, r *dietaiv1.ReadLabelRequest, _ ...grpc.CallOption) (*dietaiv1.ReadLabelResponse, error) {
	return f.readLabel(r)
}

func (f *fakeAI) GetCatalogItem(_ context.Context, r *dietaiv1.GetCatalogItemRequest, _ ...grpc.CallOption) (*dietaiv1.GetCatalogItemResponse, error) {
	return f.catalogItem(r)
}

func (f *fakeAI) PutImage(_ context.Context, r *dietaiv1.PutImageRequest, _ ...grpc.CallOption) (*dietaiv1.PutImageResponse, error) {
	return f.putImage(r)
}

func (f *fakeAI) Degrade(_ context.Context, r *dietaiv1.DegradeRequest, _ ...grpc.CallOption) (*dietaiv1.DegradeResponse, error) {
	return f.degrade(r)
}

func (f *fakeAI) RenderView(_ context.Context, r *dietaiv1.RenderViewRequest, _ ...grpc.CallOption) (*dietaiv1.RenderViewResponse, error) {
	return f.renderView(r)
}

func (f *fakeAI) GetArtifact(_ context.Context, r *dietaiv1.GetArtifactRequest, _ ...grpc.CallOption) (*dietaiv1.GetArtifactResponse, error) {
	return f.artifact(r)
}

func (f *fakeAI) DecodeBarcode(_ context.Context, r *dietaiv1.DecodeBarcodeRequest, _ ...grpc.CallOption) (*dietaiv1.DecodeBarcodeResponse, error) {
	return f.barcode(r)
}

func (f *fakeAI) LocateInvoiceQr(_ context.Context, r *dietaiv1.LocateInvoiceQrRequest, _ ...grpc.CallOption) (*dietaiv1.LocateInvoiceQrResponse, error) {
	return f.invoice(r)
}

func (f *fakeAI) PreprocessLabel(_ context.Context, r *dietaiv1.PreprocessLabelRequest, _ ...grpc.CallOption) (*dietaiv1.PreprocessLabelResponse, error) {
	return f.label(r)
}

func (f *fakeAI) PreprocessFood(_ context.Context, r *dietaiv1.PreprocessFoodRequest, _ ...grpc.CallOption) (*dietaiv1.PreprocessFoodResponse, error) {
	return f.food(r)
}

func (f *fakeAI) GetConfigSchemas(context.Context, *dietaiv1.GetConfigSchemasRequest, ...grpc.CallOption) (*dietaiv1.GetConfigSchemasResponse, error) {
	return &dietaiv1.GetConfigSchemasResponse{Json: f.schemasJSON}, nil
}

func newServer(t *testing.T, ai *fakeAI, devTools bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(NewHTTPHandler(NewService(ai), Options{DevTools: devTools}))
	t.Cleanup(srv.Close)
	return srv
}

// newServerWith 以任意 AIClient 啟動開發模式的伺服器，回傳網址。
func newServerWith(t *testing.T, ai AIClient) string {
	t.Helper()
	srv := httptest.NewServer(NewHTTPHandler(NewService(ai), Options{DevTools: true}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func postJSON(t *testing.T, url, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func decode[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDevToolsDisabledReturns404(t *testing.T) {
	srv := newServer(t, &fakeAI{}, false)
	resp := postJSON(t, srv.URL+"/workbench/v1/dev/quality", `{"image_id":"x"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	if e := decode[api.Error](t, resp); e.Code != "NOT_FOUND" {
		t.Errorf("code = %q", e.Code)
	}
}

func TestCheckQualityPassesOnlyOverriddenFields(t *testing.T) {
	var got *dietaiv1.CheckQualityRequest
	ai := &fakeAI{quality: func(r *dietaiv1.CheckQualityRequest) (*dietaiv1.CheckQualityResponse, error) {
		got = r
		return &dietaiv1.CheckQualityResponse{
			BlurScore: 123.456789,
			Warnings:  []string{"TOO_BLURRY"},
			Steps:     []*dietaiv1.Step{{Name: "blur_score", ElapsedMs: 1.5, ParamsJson: `{"blur_min":150}`}},
		}, nil
	}}
	srv := newServer(t, ai, true)

	tests := []struct {
		name, body, wantConfig string
	}{
		{"有覆寫", `{"image_id":"img1","config":{"blur_min":150}}`, `{"blur_min":150}`},
		{"空物件", `{"image_id":"img1","config":{}}`, ""},
		{"省略", `{"image_id":"img1"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := postJSON(t, srv.URL+"/workbench/v1/dev/quality", tt.body)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			out := decode[api.QualityResult](t, resp)
			if got.GetImage().GetImageId() != "img1" || got.GetConfig().GetJson() != tt.wantConfig {
				t.Errorf("request = %v", got)
			}
			if out.BlurScore != 123.456789 || out.Warnings[0] != "TOO_BLURRY" || out.Steps[0].Params["blur_min"] != 150.0 {
				t.Errorf("result = %+v", out)
			}
		})
	}
}

func TestAIErrorsMapToHTTP(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantField  string
	}{
		{"設定錯誤", &aiclient.Error{Code: codes.InvalidArgument, Reason: "INVALID_CONFIG", Field: "blur_min"},
			http.StatusBadRequest, "INVALID_CONFIG", "blur_min"},
		{"找不到影像", &aiclient.Error{Code: codes.NotFound, Reason: "IMAGE_NOT_FOUND"},
			http.StatusNotFound, "IMAGE_NOT_FOUND", ""},
		{"測試集鎖定", &aiclient.Error{Code: codes.PermissionDenied, Reason: "SPLIT_LOCKED"},
			http.StatusForbidden, "SPLIT_LOCKED", ""},
		{"Python 未啟動", &aiclient.Error{Code: codes.Unavailable, Reason: aiclient.ReasonUnavailable},
			http.StatusServiceUnavailable, "AI_UNAVAILABLE", ""},
		{"逾時", &aiclient.Error{Code: codes.DeadlineExceeded, Reason: aiclient.ReasonTimeout},
			http.StatusGatewayTimeout, "AI_TIMEOUT", ""},
		{"Python 內部錯誤", &aiclient.Error{Code: codes.Internal, Reason: "INTERNAL"},
			http.StatusInternalServerError, "INTERNAL", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ai := &fakeAI{quality: func(*dietaiv1.CheckQualityRequest) (*dietaiv1.CheckQualityResponse, error) {
				return nil, tt.err
			}}
			resp := postJSON(t, newServer(t, ai, true).URL+"/workbench/v1/dev/quality", `{"image_id":"x"}`)
			e := decode[api.Error](t, resp)
			field := ""
			if e.Field != nil {
				field = *e.Field
			}
			if resp.StatusCode != tt.wantStatus || e.Code != tt.wantCode || field != tt.wantField {
				t.Errorf("got (%d, %q, %q), want (%d, %q, %q)",
					resp.StatusCode, e.Code, field, tt.wantStatus, tt.wantCode, tt.wantField)
			}
		})
	}
}

func TestInvalidJSONIs400(t *testing.T) {
	resp := postJSON(t, newServer(t, &fakeAI{}, true).URL+"/workbench/v1/dev/quality", `{not json`)
	if resp.StatusCode != http.StatusBadRequest || decode[api.Error](t, resp).Code != "INVALID_REQUEST" {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

// 有本文的請求只接受 application/json 與 multipart：text/plain 等「簡單請求」不經 CORS 預檢，
// 若照樣解成 JSON，任何網頁都能跨站觸發本機的開發工具。被拒絕的請求不得到達 Python。
func TestBodyContentTypeMustBeJSONOrMultipart(t *testing.T) {
	called := false
	ai := &fakeAI{quality: func(*dietaiv1.CheckQualityRequest) (*dietaiv1.CheckQualityResponse, error) {
		called = true
		return &dietaiv1.CheckQualityResponse{}, nil
	}}
	url := newServer(t, ai, true).URL + "/workbench/v1/dev/quality"
	tests := []struct {
		name        string
		contentType string
		wantStatus  int
	}{
		{"text/plain（跨站表單可送）", "text/plain", http.StatusBadRequest},
		{"表單編碼（跨站表單可送）", "application/x-www-form-urlencoded", http.StatusBadRequest},
		{"沒有 Content-Type", "", http.StatusBadRequest},
		{"application/json", "application/json", http.StatusOK},
		{"application/json 帶 charset", "application/json; charset=utf-8", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called = false
			req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"image_id":"a"}`))
			if err != nil {
				t.Fatal(err)
			}
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d，預期 %d", resp.StatusCode, tt.wantStatus)
			}
			if rejected := tt.wantStatus != http.StatusOK; rejected {
				if code := decode[api.Error](t, resp).Code; code != "INVALID_REQUEST" {
					t.Errorf("code = %q，預期 INVALID_REQUEST", code)
				}
				if called {
					t.Error("被拒絕的請求不應到達 Python")
				}
			} else if !called {
				t.Error("合法的請求應到達 Python")
			}
		})
	}
}

func TestUnknownPathIsJSON404(t *testing.T) {
	resp, err := http.Get(newServer(t, &fakeAI{}, true).URL + "/workbench/v1/nope")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || decode[api.Error](t, resp).Code != "NOT_FOUND" {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestWithoutDatabaseLoginAndColdstartAre503(t *testing.T) {
	url := newServer(t, &fakeAI{}, true).URL
	if resp := postJSON(t, url+"/workbench/v1/auth/login", `{"username":"a","password":"b"}`); resp.StatusCode != http.StatusServiceUnavailable ||
		decode[api.Error](t, resp).Code != "DB_UNAVAILABLE" {
		t.Fatalf("登入 status = %d", resp.StatusCode)
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/workbench/v1/auth/logout"},
		{http.MethodGet, "/workbench/v1/coldstart/submissions"},
		{http.MethodGet, "/workbench/v1/catalog/items"},
	} {
		req, err := http.NewRequest(tc.method, url+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		got := decode[api.Error](t, resp)
		resp.Body.Close()
		if resp.StatusCode != http.StatusServiceUnavailable || got.Code != "DB_UNAVAILABLE" {
			t.Errorf("%s %s status = %d code = %q，預期 503 DB_UNAVAILABLE", tc.method, tc.path, resp.StatusCode, got.Code)
		}
	}
}

func TestJSONRouteRejectsMultipartContentType(t *testing.T) {
	url := newServer(t, &fakeAI{}, true).URL
	req, err := http.NewRequest(http.MethodPost, url+"/workbench/v1/auth/login",
		strings.NewReader(`{"username":"a","password":"b"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || decode[api.Error](t, resp).Code != "INVALID_REQUEST" {
		t.Fatalf("JSON 路由偽造 multipart Content-Type 應回 400 INVALID_REQUEST，得到 %d", resp.StatusCode)
	}
}

func multipartBody(t *testing.T, fields map[string]string, file []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if file != nil {
		fw, _ := mw.CreateFormFile("file", "photo.jpg")
		_, _ = fw.Write(file)
	}
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestPutImage(t *testing.T) {
	var got *dietaiv1.PutImageRequest
	ai := &fakeAI{putImage: func(r *dietaiv1.PutImageRequest) (*dietaiv1.PutImageResponse, error) {
		got = r
		return &dietaiv1.PutImageResponse{Image: &dietaiv1.ImageRef{ImageId: "id1", Width: 4, Height: 3}}, nil
	}}
	srv := newServer(t, ai, true)
	url := srv.URL + "/workbench/v1/dev/images"

	t.Run("檔名取自上傳檔", func(t *testing.T) {
		body, ct := multipartBody(t, nil, []byte("jpeg-bytes"))
		resp, err := http.Post(url, ct, body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if ref := decode[api.ImageRef](t, resp); ref.ImageId != "id1" || ref.Truth != nil {
			t.Errorf("ref = %+v", ref)
		}
		if string(got.GetEncoded()) != "jpeg-bytes" || got.GetName() != "photo.jpg" {
			t.Errorf("request = %v", got)
		}
	})
	t.Run("缺少檔案", func(t *testing.T) {
		body, ct := multipartBody(t, map[string]string{"name": "x"}, nil)
		resp, err := http.Post(url, ct, body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || decode[api.Error](t, resp).Code != "IMAGE_REQUIRED" {
			t.Errorf("status = %d", resp.StatusCode)
		}
	})
	t.Run("檔案過大", func(t *testing.T) {
		body, ct := multipartBody(t, nil, make([]byte, MaxUploadBytes+1))
		resp, err := http.Post(url, ct, body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("status = %d, want 413", resp.StatusCode)
		}
	})
}

func TestDegradeAndTruth(t *testing.T) {
	var got *dietaiv1.DegradeRequest
	ai := &fakeAI{degrade: func(r *dietaiv1.DegradeRequest) (*dietaiv1.DegradeResponse, error) {
		got = r
		return &dietaiv1.DegradeResponse{Image: &dietaiv1.ImageRef{ImageId: "d1", TruthJson: `{"quad":[1,2]}`}}, nil
	}}
	resp := postJSON(t, newServer(t, ai, true).URL+"/workbench/v1/dev/images/src1/degrade",
		`{"degradation":{"blur_sigma":2}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	ref := decode[api.ImageRef](t, resp)
	if got.GetImageId() != "src1" || got.GetDegradationJson() != `{"blur_sigma":2}` {
		t.Errorf("request = %v", got)
	}
	if ref.Truth == nil || len((*ref.Truth)["quad"].([]any)) != 2 {
		t.Errorf("truth = %v", ref.Truth)
	}
}

func TestRenderView(t *testing.T) {
	ai := &fakeAI{renderView: func(r *dietaiv1.RenderViewRequest) (*dietaiv1.RenderViewResponse, error) {
		if r.GetView() == "histogram" {
			return &dietaiv1.RenderViewResponse{DataJson: `{"counts":[1,2,3]}`}, nil
		}
		return &dietaiv1.RenderViewResponse{Image: &dietaiv1.ImageRef{ImageId: "v1"}}, nil
	}}
	srv := newServer(t, ai, true)

	hist := decode[api.RenderViewResult](t, postJSON(t, srv.URL+"/workbench/v1/dev/views",
		`{"image_id":"x","view":"histogram"}`))
	if hist.Image != nil || hist.Data == nil || len((*hist.Data)["counts"].([]any)) != 3 {
		t.Errorf("histogram = %+v", hist)
	}
	lap := decode[api.RenderViewResult](t, postJSON(t, srv.URL+"/workbench/v1/dev/views",
		`{"image_id":"x","view":"laplacian"}`))
	if lap.Image == nil || lap.Image.ImageId != "v1" || lap.Data != nil {
		t.Errorf("laplacian = %+v", lap)
	}
}

func TestArtifactHeaders(t *testing.T) {
	ai := &fakeAI{artifact: func(r *dietaiv1.GetArtifactRequest) (*dietaiv1.GetArtifactResponse, error) {
		return &dietaiv1.GetArtifactResponse{Encoded: []byte{0xff, 0xd8}, ContentType: "image/jpeg"}, nil
	}}
	resp, err := http.Get(newServer(t, ai, true).URL + "/workbench/v1/dev/artifacts/a1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.Header.Get("Content-Type") != "image/jpeg" || !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("headers = %v", resp.Header)
	}
	if !bytes.Equal(body, []byte{0xff, 0xd8}) {
		t.Errorf("body = %v", body)
	}
}

func TestConfigSchemas(t *testing.T) {
	ai := &fakeAI{schemasJSON: `{"classes":[{"name":"QualityConfig","doc":"d","defaults":{"blur_min":100},
		"fields":[{"name":"blur_min","type":"float","default":100.0,"label":"模糊下限","label_en":"Blur min",
		"help":"h","calibrate":true,"group":"blur","min":0,"max":2000,"step":5}]}],"enums":{"Rung":["raw"]}}`}
	resp, err := http.Get(newServer(t, ai, true).URL + "/workbench/v1/dev/config-schemas")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	field := raw["classes"].([]any)[0].(map[string]any)["fields"].([]any)[0].(map[string]any)
	if field["default"] != 100.0 || field["label"] != "模糊下限" || field["step"] != 5.0 {
		t.Errorf("field = %v", field)
	}
}

func corners() []*dietaiv1.Point {
	return []*dietaiv1.Point{{X: 1, Y: 2}, {X: 3, Y: 2}, {X: 3, Y: 4}, {X: 1, Y: 4}}
}

func TestDecodeBarcode(t *testing.T) {
	var got *dietaiv1.DecodeBarcodeRequest
	ai := &fakeAI{barcode: func(r *dietaiv1.DecodeBarcodeRequest) (*dietaiv1.DecodeBarcodeResponse, error) {
		got = r
		if r.GetLadder().GetJson() == `{"rungs":["raw"]}` {
			return &dietaiv1.DecodeBarcodeResponse{SuccessIndex: -1, Warnings: []string{"BARCODE_NOT_FOUND"},
				Attempts: []*dietaiv1.RungAttempt{{Rung: "raw", ParamsJson: "{}"}}}, nil
		}
		h := &dietaiv1.DecodeHit{Format: "EAN13", Text: "4710088410108", Raw: []byte("4710088410108"), Corners: corners()}
		return &dietaiv1.DecodeBarcodeResponse{
			Success: true, SuccessRung: "gray", SuccessIndex: 1, Hits: []*dietaiv1.DecodeHit{h},
			Attempts: []*dietaiv1.RungAttempt{
				{Rung: "raw", ParamsJson: "{}"},
				{Rung: "gray", ParamsJson: `{"scale":1}`, Hits: []*dietaiv1.DecodeHit{h}},
			},
		}, nil
	}}
	srv := newServer(t, ai, true)

	ok := decode[api.BarcodeResult](t, postJSON(t, srv.URL+"/workbench/v1/dev/barcode",
		`{"image_id":"x","zxing":{"try_rotate":false}}`))
	if !ok.Success || *ok.SuccessRung != "gray" || ok.SuccessIndex != 1 || ok.Hits[0].Text != "4710088410108" {
		t.Errorf("result = %+v", ok)
	}
	if string(ok.Hits[0].Raw) != "4710088410108" || len(ok.Hits[0].Corners) != 4 || ok.Attempts[1].Params["scale"] != 1.0 {
		t.Errorf("hit = %+v attempts = %+v", ok.Hits[0], ok.Attempts)
	}
	if got.GetZxing().GetJson() != `{"try_rotate":false}` || got.GetLadder().GetJson() != "" {
		t.Errorf("request = %v", got)
	}

	failed := decode[api.BarcodeResult](t, postJSON(t, srv.URL+"/workbench/v1/dev/barcode",
		`{"image_id":"x","ladder":{"rungs":["raw"]}}`))
	if failed.Success || failed.SuccessRung != nil || failed.SuccessIndex != -1 || failed.Hits == nil {
		t.Errorf("failed = %+v", failed)
	}
}

func TestInvoiceRawBytesAreBase64(t *testing.T) {
	big5 := []byte{0xAF, 0xF9, 0xB8, 0xAD} // 「茶葉」的 Big5
	ai := &fakeAI{invoice: func(*dietaiv1.LocateInvoiceQrRequest) (*dietaiv1.LocateInvoiceQrResponse, error) {
		return &dietaiv1.LocateInvoiceQrResponse{
			Left:     &dietaiv1.DecodeHit{Format: "QR_CODE", Raw: big5, Corners: corners()},
			Warnings: []string{"INVOICE_QR_PARTIAL"},
		}, nil
	}}
	resp := postJSON(t, newServer(t, ai, true).URL+"/workbench/v1/dev/invoice-qr", `{"image_id":"x"}`)
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	left := raw["left"].(map[string]any)
	if left["raw"] != "r/m4rQ==" || raw["right"] != nil {
		t.Errorf("left = %v right = %v", left, raw["right"])
	}
}

func TestPreprocessLabel(t *testing.T) {
	ai := &fakeAI{label: func(r *dietaiv1.PreprocessLabelRequest) (*dietaiv1.PreprocessLabelResponse, error) {
		out := &dietaiv1.ImageOutput{Data: &dietaiv1.ImageOutput_ArtifactId{ArtifactId: "a1"}, Width: 600, Height: 900}
		if r.GetConfig().GetJson() != "" {
			// Python 沒開開發模式時直接附上檔案
			out = &dietaiv1.ImageOutput{Data: &dietaiv1.ImageOutput_Encoded{Encoded: []byte("png")}}
		}
		return &dietaiv1.PreprocessLabelResponse{Image: out, Quad: corners(), QuadMethod: "contour", GlareRatio: -1}, nil
	}}
	srv := newServer(t, ai, true)
	got := decode[api.LabelResult](t, postJSON(t, srv.URL+"/workbench/v1/dev/label", `{"image_id":"x"}`))
	if got.Image.ArtifactId != "a1" || got.Image.Width != 600 || len(got.Quad) != 4 || *got.QuadMethod != "contour" || got.GlareRatio != -1 {
		t.Errorf("label = %+v", got)
	}
	resp := postJSON(t, srv.URL+"/workbench/v1/dev/label", `{"image_id":"x","config":{"enable_glare":false}}`)
	if resp.StatusCode != http.StatusBadGateway || decode[api.Error](t, resp).Code != "AI_NOT_DEV_MODE" {
		t.Errorf("status = %d", resp.StatusCode)
	}
}

func TestPreprocessFood(t *testing.T) {
	img := func(id string) *dietaiv1.VlmImage {
		return &dietaiv1.VlmImage{
			Image:    &dietaiv1.ImageOutput{Data: &dietaiv1.ImageOutput_ArtifactId{ArtifactId: id}, Width: 10, Height: 8},
			NumBytes: 1234, Scale: 0.5,
		}
	}
	ai := &fakeAI{food: func(*dietaiv1.PreprocessFoodRequest) (*dietaiv1.PreprocessFoodResponse, error) {
		return &dietaiv1.PreprocessFoodResponse{
			Whole: img("w"), DishesEnabled: true,
			Dishes: []*dietaiv1.Box{{X: 1, Y: 2, W: 3, H: 4}}, Crops: []*dietaiv1.VlmImage{img("c0")},
			PlatesEnabled: false,
		}, nil
	}}
	got := decode[api.FoodResult](t, postJSON(t, newServer(t, ai, true).URL+"/workbench/v1/dev/food", `{"image_id":"x"}`))
	if got.Whole.Image.ArtifactId != "w" || got.Whole.NumBytes != 1234 || got.Dishes[0].W != 3 ||
		got.Crops[0].Image.ArtifactId != "c0" || got.PlatesEnabled || got.Plates == nil {
		t.Errorf("food = %+v", got)
	}
}

// failingWriter 模擬寫到一半連線中斷的 ResponseWriter：Write 一律失敗，並記錄 WriteHeader 的呼叫。
type failingWriter struct {
	header  http.Header
	headers []int
}

func (w *failingWriter) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}

func (w *failingWriter) WriteHeader(status int) { w.headers = append(w.headers, status) }

func (w *failingWriter) Write([]byte) (int, error) {
	if len(w.headers) == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return 0, errors.New("connection reset by peer")
}

// serveFailing 以 failingWriter 執行一次請求並回傳收到的日誌；cancel 為 true 時請求的 context 先取消（使用者已離開）。
func serveFailing(t *testing.T, svc *Service, cancel bool, method, path, body string) (*failingWriter, string) {
	t.Helper()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := NewHTTPHandler(svc, Options{DevTools: true, Logger: logger})
	ctx, stop := context.WithCancel(context.Background())
	if cancel {
		stop()
	} else {
		defer stop()
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
	req.Host = "localhost" // httptest 預設的 example.com 會被開發工具的 Host 檢查擋下
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := &failingWriter{}
	h.ServeHTTP(w, req)
	return w, logs.String()
}

// assertOnlyLogged 確認標頭只送出一次（沒有再呼叫 writeError），且日誌等級符合預期。
func assertOnlyLogged(t *testing.T, w *failingWriter, logs, wantLevel string) {
	t.Helper()
	if len(w.headers) != 1 || w.headers[0] != http.StatusOK {
		t.Errorf("WriteHeader calls = %v, want [200]", w.headers)
	}
	if ct := w.Header().Get("Content-Type"); strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, 不應改寫成錯誤回應", ct)
	}
	if !strings.Contains(logs, wantLevel) || !strings.Contains(logs, "connection reset by peer") {
		t.Errorf("logs = %q, want %s", logs, wantLevel)
	}
	if wantLevel != "level=ERROR" && strings.Contains(logs, "level=ERROR") {
		t.Errorf("logs = %q, 使用者離開不應記成錯誤", logs)
	}
}

func TestArtifactWriteFailureAfterHeadersOnlyLogs(t *testing.T) {
	ai := &fakeAI{artifact: func(*dietaiv1.GetArtifactRequest) (*dietaiv1.GetArtifactResponse, error) {
		return &dietaiv1.GetArtifactResponse{Encoded: []byte{0xff, 0xd8}, ContentType: "image/jpeg"}, nil
	}}
	for _, tt := range []struct {
		name      string
		cancel    bool
		wantLevel string
	}{
		{"未取消記為錯誤", false, "level=ERROR"},
		{"使用者離開不記為錯誤", true, "level=DEBUG"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, logs := serveFailing(t, NewService(ai), tt.cancel, http.MethodGet, "/workbench/v1/dev/artifacts/a1", "")
			assertOnlyLogged(t, w, logs, tt.wantLevel)
			if ct := w.Header().Get("Content-Type"); ct != "image/jpeg" {
				t.Errorf("Content-Type = %q", ct)
			}
		})
	}
}

func TestJSONBodyTooLargeIs413(t *testing.T) {
	ai := &fakeAI{quality: func(*dietaiv1.CheckQualityRequest) (*dietaiv1.CheckQualityResponse, error) {
		return &dietaiv1.CheckQualityResponse{}, nil
	}}
	post := func(t *testing.T, opts Options, body string) *http.Response {
		t.Helper()
		opts.DevTools = true
		srv := httptest.NewServer(NewHTTPHandler(NewService(ai), opts))
		t.Cleanup(srv.Close)
		return postJSON(t, srv.URL+"/workbench/v1/dev/quality", body)
	}
	tooLarge := func(t *testing.T, resp *http.Response) {
		t.Helper()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413", resp.StatusCode)
		}
		if e := decode[api.Error](t, resp); e.Code != "REQUEST_TOO_LARGE" || e.Message == "" || e.Field != nil {
			t.Errorf("error = %+v", e)
		}
	}
	t.Run("自訂上限內正常", func(t *testing.T) {
		if resp := post(t, Options{MaxJSONBytes: 64}, `{"image_id":"x"}`); resp.StatusCode != http.StatusOK {
			t.Errorf("status = %d", resp.StatusCode)
		}
	})
	t.Run("超過自訂上限", func(t *testing.T) {
		tooLarge(t, post(t, Options{MaxJSONBytes: 64}, `{"image_id":"`+strings.Repeat("x", 100)+`"}`))
	})
	t.Run("超過預設上限", func(t *testing.T) {
		tooLarge(t, post(t, Options{}, `{"image_id":"`+strings.Repeat("x", DefaultMaxJSONBytes)+`"}`))
	})
}

func TestTruncateUTF8(t *testing.T) {
	zh := "中文" // 每字 3 位元組
	tests := []struct {
		name string
		in   []byte
		want string
	}{
		{"空字串", nil, ""},
		{"ASCII", []byte("photo"), "photo"},
		{"完整中文", []byte(zh), zh},
		{"切在第二字中間（少 1 位元組）", []byte(zh)[:5], "中"},
		{"切在第二字中間（少 2 位元組）", []byte(zh)[:4], "中"},
		{"只剩半個字", []byte(zh)[:2], ""},
		{"切在 4 位元組字元中間", []byte("a😀")[:4], "a"},
		{"非截斷造成的不合法位元組保留", []byte{'a', 0xff}, "a\xff"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := truncateUTF8(tt.in); got != tt.want {
				t.Errorf("truncateUTF8(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestPutImageLongChineseNameIsValidUTF8(t *testing.T) {
	var got *dietaiv1.PutImageRequest
	ai := &fakeAI{putImage: func(r *dietaiv1.PutImageRequest) (*dietaiv1.PutImageResponse, error) {
		got = r
		return &dietaiv1.PutImageResponse{Image: &dietaiv1.ImageRef{ImageId: "id1"}}, nil
	}}
	// 100 個中文字 = 300 位元組；256 位元組會切在第 86 個字中間
	body, ct := multipartBody(t, map[string]string{"name": strings.Repeat("飯", 100)}, []byte("jpeg"))
	resp, err := http.Post(newServer(t, ai, true).URL+"/workbench/v1/dev/images", ct, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if name := got.GetName(); !utf8.ValidString(name) || name != strings.Repeat("飯", 85) {
		t.Errorf("name = %q (%d bytes)", name, len(name))
	}
}
