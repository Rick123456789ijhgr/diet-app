// Package recognition 封裝模組四食物辨識的 Go 應用服務層：
// 驗證上傳影像、建立背景辨識任務，並呼叫 Python gRPC RecognitionService。
package recognition

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"

	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
	"github.com/your-org/diet-app/api/internal/job"
	"github.com/your-org/diet-app/api/internal/platform/aiclient"
)

const (
	// JobKindFoodRecognition 是 jobs.kind 的固定名稱。
	JobKindFoodRecognition = "food_recognition"
	// MaxImageBytes 是單張辨識照片解碼後的最大位元組數（12 MiB）。
	MaxImageBytes = 12 << 20
	// MaxHintRunes 是使用者補充線索的最大字元數。
	MaxHintRunes = 200
	// DefaultRPCTimeout 須足以容納 Python 3 次串列 VLM 呼叫（單次預設 30s）。
	DefaultRPCTimeout = 95 * time.Second
)

// ValidationError 表示辨識提交請求的參數不合法。
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// JobSubmitter 是建立非同步任務的介面；正式實作為 *job.Service。
type JobSubmitter interface {
	Submit(ctx context.Context, userID, kind string, runner job.Runner) (job.Job, error)
}

// Client 是呼叫 Python RecognitionService 的 gRPC 介面；正式實作為 *aiclient.Client。
type Client interface {
	RecognizeFood(ctx context.Context, in *dietaiv1.RecognizeFoodRequest, opts ...grpc.CallOption) (*dietaiv1.RecognizeFoodResponse, error)
}

// SubmitInput 是提交食物照片辨識的輸入。
type SubmitInput struct {
	UserID      string
	ImageBase64 string
	Hint        string
}

// Service 協調食物辨識請求驗證、非同步排程與 gRPC 呼叫。
type Service struct {
	jobs       JobSubmitter
	client     Client
	rpcTimeout time.Duration
}

// NewService 建立食物辨識服務。
func NewService(jobs JobSubmitter, client Client) *Service {
	return &Service{
		jobs:       jobs,
		client:     client,
		rpcTimeout: DefaultRPCTimeout,
	}
}

// SubmitFood 驗證影像與線索後提交非同步辨識任務，立即回傳建立好的 Job。
func (s *Service) SubmitFood(ctx context.Context, in SubmitInput) (job.Job, error) {
	encoded := strings.TrimSpace(in.ImageBase64)
	if encoded == "" {
		return job.Job{}, &ValidationError{Field: "image_base64", Message: "image_base64 不可為空"}
	}
	rawBytes, err := decodeBase64Image(encoded)
	if err != nil {
		return job.Job{}, err
	}
	hint := strings.TrimSpace(in.Hint)
	if len([]rune(hint)) > MaxHintRunes {
		return job.Job{}, &ValidationError{
			Field:   "hint",
			Message: fmt.Sprintf("hint 最多 %d 個字元", MaxHintRunes),
		}
	}

	return s.jobs.Submit(ctx, in.UserID, JobKindFoodRecognition, func(bgCtx context.Context) (any, error) {
		rpcCtx, cancel := context.WithTimeout(bgCtx, s.rpcTimeout)
		defer cancel()

		resp, err := s.client.RecognizeFood(rpcCtx, &dietaiv1.RecognizeFoodRequest{
			Image: &dietaiv1.ImageInput{
				Source: &dietaiv1.ImageInput_Encoded{Encoded: rawBytes},
			},
			Hint: hint,
		})
		if err != nil {
			return nil, mapAIError(err)
		}
		rawJSON, err := protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: false}.Marshal(resp)
		if err != nil {
			return nil, fmt.Errorf("recognition: 序列化辨識結果失敗: %w", err)
		}
		return json.RawMessage(rawJSON), nil
	})
}

func decodeBase64Image(encoded string) ([]byte, error) {
	pad := 0
	if strings.HasSuffix(encoded, "==") {
		pad = 2
	} else if strings.HasSuffix(encoded, "=") {
		pad = 1
	}
	if base64.StdEncoding.DecodedLen(len(encoded))-pad > MaxImageBytes {
		return nil, &ValidationError{Field: "image_base64", Message: "影像大小超過上限（12 MB）"}
	}
	rawBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(rawBytes) == 0 {
		return nil, &ValidationError{Field: "image_base64", Message: "image_base64 不是合法的 base64 編碼"}
	}
	if len(rawBytes) > MaxImageBytes {
		return nil, &ValidationError{Field: "image_base64", Message: "影像大小超過上限（12 MB）"}
	}
	if !isSupportedImageFormat(rawBytes) {
		return nil, &ValidationError{Field: "image_base64", Message: "僅支援 JPEG 或 PNG 影像格式"}
	}
	return rawBytes, nil
}

// isSupportedImageFormat 檢查 JPEG（FF D8 FF）與 PNG（89 50 4E 47 0D 0A 1A 0A）檔頭魔數，
// 避免非影像或任意位元組穿透至 gRPC 與 Python 服務。
func isSupportedImageFormat(b []byte) bool {
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		return true
	}
	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	return len(b) >= len(pngHeader) && bytes.Equal(b[:len(pngHeader)], pngHeader)
}

func mapAIError(err error) error {
	var ae *aiclient.Error
	if errors.As(err, &ae) {
		switch ae.Reason {
		case "VLM_UNAVAILABLE", "VLM_DEPENDENCY_MISSING":
			return &job.PublicError{Code: ae.Reason, Message: "辨識服務尚未啟用外部模型，請聯絡管理員", Err: err}
		case "CATALOG_UNAVAILABLE":
			return &job.PublicError{Code: ae.Reason, Message: "食物資料庫暫時無法讀取，請稍後再試", Err: err}
		case "VLM_CALL_FAILED", "VLM_INVALID_RESPONSE", "AI_UNAVAILABLE":
			return &job.PublicError{Code: ae.Reason, Message: "外部辨識模型暫時無法回應，請稍後再試", Err: err}
		case "INVALID_PARAMS", "INVALID_CONFIG":
			return &job.PublicError{Code: ae.Reason, Message: "影像或辨識參數無效，請重新拍攝後再試", Err: err}
		}
	}
	return err
}
