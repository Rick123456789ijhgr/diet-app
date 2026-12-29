package recognition

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
	"github.com/your-org/diet-app/api/internal/job"
	"github.com/your-org/diet-app/api/internal/platform/aiclient"
)

const testUserID = "11111111-1111-4111-8111-111111111111"

type fakeClient struct {
	resp *dietaiv1.RecognizeFoodResponse
	err  error
	got  *dietaiv1.RecognizeFoodRequest
}

func (f *fakeClient) RecognizeFood(_ context.Context, in *dietaiv1.RecognizeFoodRequest, _ ...grpc.CallOption) (*dietaiv1.RecognizeFoodResponse, error) {
	f.got = in
	if f.err != nil {
		return nil, f.err
	}
	return f.resp, nil
}

func validJPEGBase64() string {
	return base64.StdEncoding.EncodeToString([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10})
}

func TestSubmitFoodValidatesInput(t *testing.T) {
	jobs := job.NewService(job.NewMemoryStore())
	svc := NewService(jobs, &fakeClient{})

	cases := []struct {
		name string
		in   SubmitInput
	}{
		{name: "空白影像", in: SubmitInput{UserID: testUserID, ImageBase64: "   "}},
		{name: "非法 base64", in: SubmitInput{UserID: testUserID, ImageBase64: "%%%not-base64%%%"}},
		{name: "非 JPEG/PNG 格式", in: SubmitInput{UserID: testUserID, ImageBase64: base64.StdEncoding.EncodeToString([]byte("plain text"))}},
		{name: "hint 過長", in: SubmitInput{UserID: testUserID, ImageBase64: validJPEGBase64(), Hint: strings.Repeat("飯", MaxHintRunes+1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.SubmitFood(context.Background(), tc.in)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("預期 ValidationError，實際 %v", err)
			}
		})
	}
}

func TestSubmitFoodExecutesAndMapsErrors(t *testing.T) {
	store := job.NewMemoryStore()
	jobs := job.NewService(store)
	cli := &fakeClient{
		resp: &dietaiv1.RecognizeFoodResponse{
			Model:         "fake/v1",
			PromptVersion: "food-rag-v1",
			SampleCount:   3,
			Items: []*dietaiv1.GroundedFoodItem{
				{
					DetectedName:    "白飯",
					MatchedKind:     "food",
					MatchedId:       "00000000-0000-4000-9000-000000000001",
					MatchedName:     "白飯",
					CalibratedGrams: "200",
				},
			},
		},
	}
	svc := NewService(jobs, cli)

	j, err := svc.SubmitFood(context.Background(), SubmitInput{
		UserID:      testUserID,
		ImageBase64: validJPEGBase64(),
		Hint:        "  便當  ",
	})
	if err != nil {
		t.Fatalf("SubmitFood 失敗: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := jobs.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	got, err := jobs.GetForUser(context.Background(), j.ID, testUserID)
	if err != nil || got.Status != job.StatusSucceeded {
		t.Fatalf("預期 succeeded，實際 %+v err=%v", got, err)
	}
	if !strings.Contains(string(got.Result), `"detected_name"`) || !strings.Contains(string(got.Result), `"白飯"`) {
		t.Fatalf("結果 JSON 應含 snake_case 欄位，實際 %s", got.Result)
	}
	if cli.got.GetHint() != "便當" {
		t.Errorf("Hint = %q, want 便當", cli.got.GetHint())
	}

	// AI 錯誤轉成安全的 PublicError 訊息
	jobs2 := job.NewService(job.NewMemoryStore(), job.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	svc2 := NewService(jobs2, &fakeClient{
		err: &aiclient.Error{Code: codes.Unavailable, Reason: "VLM_CALL_FAILED", Message: "secret upstream url"},
	})
	j2, err := svc2.SubmitFood(context.Background(), SubmitInput{
		UserID:      testUserID,
		ImageBase64: validJPEGBase64(),
	})
	if err != nil {
		t.Fatalf("SubmitFood err case: %v", err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	if err := jobs2.Shutdown(ctx2); err != nil {
		t.Fatalf("Shutdown jobs2: %v", err)
	}
	got2, err := jobs2.GetForUser(context.Background(), j2.ID, testUserID)
	if err != nil || got2.Status != job.StatusFailed || strings.Contains(got2.Error, "secret") {
		t.Fatalf("VLM 錯誤應轉為安全中文訊息，實際 %+v", got2)
	}
}
