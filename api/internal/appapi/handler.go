// Package appapi 是 APP 用 REST API（openapi/openapi.yaml）的 HTTP 轉接層。
//
// 採 oapi-codegen 的 strict server：handler 只做 HTTP ↔ 領域型別轉換，業務邏輯在各領域的 service（api/CLAUDE.md）。
// 錯誤本文一律為 {"code","message","field"}。
package appapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	api "github.com/your-org/diet-app/api/gen/openapi/appapi"
	"github.com/your-org/diet-app/api/internal/auth"
	"github.com/your-org/diet-app/api/internal/barcode"
	"github.com/your-org/diet-app/api/internal/diary"
	"github.com/your-org/diet-app/api/internal/job"
	"github.com/your-org/diet-app/api/internal/platform/requestid"
	"github.com/your-org/diet-app/api/internal/product"
	"github.com/your-org/diet-app/api/internal/recognition"
)

// AuthService 是身分驗證與工作階段管理介面；正式實作為 *auth.Service。
type AuthService interface {
	Login(ctx context.Context, username, password string) (auth.User, string, error)
	Authenticate(ctx context.Context, token string) (auth.User, error)
	Logout(ctx context.Context, token string) error
}

// BarcodeLookup 是條碼查詢的 service 介面；正式實作為 *barcode.Service。
type BarcodeLookup interface {
	Lookup(ctx context.Context, code string) (product.Product, error)
}

// CatalogSearcher 是食物與產品目錄搜尋介面；正式實作為 *product.ItemService。
type CatalogSearcher interface {
	Search(ctx context.Context, filter product.SearchFilter) (product.SearchResult, error)
}

// JobService 是長時間任務查詢與 SSE 訂閱介面；正式實作為 *job.Service。
type JobService interface {
	GetForUser(ctx context.Context, id, userID string) (job.Job, error)
	SubscribeForUser(ctx context.Context, id, userID string) (job.Job, <-chan job.Job, func(), error)
}

// RecognitionService 是模組四食物照片辨識服務介面；正式實作為 *recognition.Service。
type RecognitionService interface {
	SubmitFood(ctx context.Context, in recognition.SubmitInput) (job.Job, error)
}

// DiaryService 是飲食紀錄服務介面；正式實作為 *diary.Service。
type DiaryService interface {
	CreateEntry(ctx context.Context, in diary.CreateEntryInput) (diary.Entry, error)
	UpdateEntry(ctx context.Context, in diary.UpdateEntryInput) (diary.Entry, error)
	DeleteEntry(ctx context.Context, userID, entryID string) error
	ListEntries(ctx context.Context, userID string, opts diary.ListOptions) ([]diary.Entry, error)
}

// Options 是 APP API 依賴的各領域 service；nil 表示沒有設定資料庫，相關端點回 503 DB_UNAVAILABLE。
type Options struct {
	Auth        AuthService
	Barcode     BarcodeLookup
	Catalog     CatalogSearcher
	Jobs        JobService
	Recognition RecognitionService
	Diary       DiaryService
	Logger      *slog.Logger
}

// MaxBodyBytes 是一般 APP API 請求本文的上限（64 KiB）。
// MaxRecognitionBodyBytes 是食物辨識端點（含 base64 照片）的本文上限（16 MiB）。
const (
	MaxBodyBytes            = 64 << 10
	MaxRecognitionBodyBytes = 16 << 20
)

type tokenKey struct{}

// protectedOperations 列出必須提供合法 Bearer Token 的 OpenAPI operationID。
var protectedOperations = map[string]bool{
	"Logout":             true,
	"GetCurrentUser":     true,
	"SearchCatalogItems": true,
	"RecognizeFood":      true,
	"GetJob":             true,
	"StreamJobEvents":    true,
	"ListDiaryEntries":   true,
	"CreateDiaryEntry":   true,
	"UpdateDiaryEntry":   true,
	"DeleteDiaryEntry":   true,
}

// Register 把 APP API 的路由註冊到 mux（含 GET /healthz）。
func Register(mux *http.ServeMux, opts Options) {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	h := &handler{
		auth:        opts.Auth,
		barcode:     opts.Barcode,
		catalog:     opts.Catalog,
		jobs:        opts.Jobs,
		recognition: opts.Recognition,
		diary:       opts.Diary,
	}
	strict := api.NewStrictHandlerWithOptions(h, []api.StrictMiddlewareFunc{
		bearerAuthMiddleware(opts.Auth),
	}, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, requestError(err))
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			e := toError(err)
			if e.Status >= http.StatusInternalServerError && e.Code != codeDBUnavailable && e.Code != codeNotImplemented {
				reqID := requestid.From(r.Context())
				logger.ErrorContext(r.Context(), "appapi",
					"request_id", reqID, "path", r.URL.Path, "err", err)
				if reqID != "" {
					e = &Error{e.Status, e.Code, e.Message + "；回報問題時請附上 request_id：" + reqID, ""}
				}
			}
			writeError(w, e)
		},
	})
	api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		BaseRouter:  mux,
		Middlewares: []api.MiddlewareFunc{limitBody},
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, &Error{http.StatusBadRequest, "INVALID_REQUEST", err.Error(), ""})
		},
	})
}

func bearerAuthMiddleware(authSvc AuthService) api.StrictMiddlewareFunc {
	return func(f api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
		if !protectedOperations[operationID] {
			return f
		}
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			if authSvc == nil {
				return nil, errDBUnavailable
			}
			token := extractBearerToken(r.Header.Get("Authorization"))
			if token == "" {
				return nil, errUnauthenticated
			}
			user, err := authSvc.Authenticate(ctx, token)
			if errors.Is(err, auth.ErrUnauthenticated) {
				return nil, errUnauthenticated
			}
			if err != nil {
				return nil, err
			}
			ctx = auth.WithUser(ctx, user)
			ctx = context.WithValue(ctx, tokenKey{}, token)
			return f(ctx, w, r, request)
		}
	}
}

func extractBearerToken(header string) string {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

type handler struct {
	auth        AuthService
	barcode     BarcodeLookup
	catalog     CatalogSearcher
	jobs        JobService
	recognition RecognitionService
	diary       DiaryService
}

var _ api.StrictServerInterface = (*handler)(nil)

func (h *handler) GetHealth(context.Context, api.GetHealthRequestObject) (api.GetHealthResponseObject, error) {
	return api.GetHealth200TextResponse("ok"), nil
}

// ParseInvoice 屬於模組二 Phase 3，尚未實作。
func (h *handler) ParseInvoice(context.Context, api.ParseInvoiceRequestObject) (api.ParseInvoiceResponseObject, error) {
	return nil, errNotImplemented
}

// Login 驗證帳號密碼並回傳 Bearer Token。
func (h *handler) Login(ctx context.Context, req api.LoginRequestObject) (api.LoginResponseObject, error) {
	if h.auth == nil {
		return nil, errDBUnavailable
	}
	if req.Body == nil || strings.TrimSpace(req.Body.Username) == "" || req.Body.Password == "" {
		return api.Login400JSONResponse(errBody("INVALID_REQUEST", "帳號與密碼不可為空", "")), nil
	}
	user, token, err := h.auth.Login(ctx, req.Body.Username, req.Body.Password)
	switch {
	case err == nil:
		apiUser, err := toAPIAuthUser(user)
		if err != nil {
			return nil, err
		}
		return api.Login200JSONResponse{Token: token, User: apiUser}, nil
	case errors.Is(err, auth.ErrInvalidCredentials):
		return api.Login401JSONResponse(errBody("INVALID_CREDENTIALS", err.Error(), "")), nil
	case errors.Is(err, auth.ErrTooManyAttempts):
		return api.Login429JSONResponse(errBody("TOO_MANY_ATTEMPTS", err.Error(), "")), nil
	default:
		return nil, err
	}
}

// Logout 撤銷目前的 Bearer Token。
func (h *handler) Logout(ctx context.Context, _ api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	token, _ := ctx.Value(tokenKey{}).(string)
	if err := h.auth.Logout(ctx, token); err != nil {
		return nil, err
	}
	return api.Logout204Response{}, nil
}

// GetCurrentUser 回傳目前登入者的基本資訊。
func (h *handler) GetCurrentUser(ctx context.Context, _ api.GetCurrentUserRequestObject) (api.GetCurrentUserResponseObject, error) {
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, errUnauthenticated
	}
	apiUser, err := toAPIAuthUser(user)
	if err != nil {
		return nil, err
	}
	return api.GetCurrentUser200JSONResponse(apiUser), nil
}

// RecognizeFood 提交食物照片給模組四服務執行非同步辨識，立即回傳 202 與任務 ID。
func (h *handler) RecognizeFood(ctx context.Context, req api.RecognizeFoodRequestObject) (api.RecognizeFoodResponseObject, error) {
	if h.recognition == nil {
		return nil, errDBUnavailable
	}
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, errUnauthenticated
	}
	if req.Body == nil {
		return api.RecognizeFood400JSONResponse(errBody("INVALID_REQUEST", "請求本文不可為空", "")), nil
	}
	hint := ""
	if req.Body.Hint != nil {
		hint = *req.Body.Hint
	}

	j, err := h.recognition.SubmitFood(ctx, recognition.SubmitInput{
		UserID:      user.ID,
		ImageBase64: req.Body.ImageBase64,
		Hint:        hint,
	})
	var ve *recognition.ValidationError
	switch {
	case err == nil:
		apiJob, err := toAPIJob(j)
		if err != nil {
			return nil, err
		}
		return api.RecognizeFood202JSONResponse(apiJob), nil
	case errors.As(err, &ve):
		return api.RecognizeFood400JSONResponse(errBody("INVALID_REQUEST", ve.Message, ve.Field)), nil
	case errors.Is(err, job.ErrTooManyJobs):
		return api.RecognizeFood429JSONResponse(errBody("TOO_MANY_REQUESTS", err.Error(), "")), nil
	case errors.Is(err, job.ErrShuttingDown):
		return nil, &Error{http.StatusServiceUnavailable, "SERVER_SHUTTING_DOWN", "伺服器正在重新啟動，請稍後再試", ""}
	default:
		return nil, err
	}
}

// GetJob 查詢屬於目前登入者的長時間任務狀態與結果。
func (h *handler) GetJob(ctx context.Context, req api.GetJobRequestObject) (api.GetJobResponseObject, error) {
	if h.jobs == nil {
		return nil, errDBUnavailable
	}
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, errUnauthenticated
	}
	j, err := h.jobs.GetForUser(ctx, req.Id.String(), user.ID)
	if errors.Is(err, job.ErrNotFound) {
		return api.GetJob404JSONResponse(errBody("JOB_NOT_FOUND", "找不到指定的任務", "id")), nil
	}
	if err != nil {
		return nil, err
	}
	apiJob, err := toAPIJob(j)
	if err != nil {
		return nil, err
	}
	return api.GetJob200JSONResponse(apiJob), nil
}

// StreamJobEvents 以 SSE 訂閱屬於目前登入者的長時間任務狀態更新。
func (h *handler) StreamJobEvents(ctx context.Context, req api.StreamJobEventsRequestObject) (api.StreamJobEventsResponseObject, error) {
	if h.jobs == nil {
		return nil, errDBUnavailable
	}
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, errUnauthenticated
	}
	initial, updates, unsub, err := h.jobs.SubscribeForUser(ctx, req.Id.String(), user.ID)
	if errors.Is(err, job.ErrNotFound) {
		return api.StreamJobEvents404JSONResponse(errBody("JOB_NOT_FOUND", "找不到指定的任務", "id")), nil
	}
	if err != nil {
		return nil, err
	}
	return jobSSEResponse{
		ctx:     ctx,
		initial: initial,
		updates: updates,
		unsub:   unsub,
	}, nil
}

// SearchCatalogItems 搜尋產品與食藥署食物，供 APP 確認修正頁重新綁定資料庫品項。
func (h *handler) SearchCatalogItems(ctx context.Context, req api.SearchCatalogItemsRequestObject) (api.SearchCatalogItemsResponseObject, error) {
	if h.catalog == nil {
		return nil, errDBUnavailable
	}
	filter := product.SearchFilter{Limit: 20}
	if req.Params.Q != nil {
		q := strings.TrimSpace(*req.Params.Q)
		if len([]rune(q)) > 100 {
			return api.SearchCatalogItems400JSONResponse(errBody("INVALID_REQUEST", "q 最多 100 個字元", "q")), nil
		}
		filter.Query = q
	}
	if req.Params.Kind != nil {
		if !req.Params.Kind.Valid() {
			return api.SearchCatalogItems400JSONResponse(errBody("INVALID_REQUEST", "kind 必須為 product 或 food", "kind")), nil
		}
		filter.Kind = product.ItemKind(*req.Params.Kind)
	}
	if req.Params.Limit != nil {
		if *req.Params.Limit < 1 || *req.Params.Limit > 50 {
			return api.SearchCatalogItems400JSONResponse(errBody("INVALID_REQUEST", "limit 須介於 1 與 50 之間", "limit")), nil
		}
		filter.Limit = *req.Params.Limit
	}
	res, err := h.catalog.Search(ctx, filter)
	if err != nil {
		return nil, err
	}
	items := make([]api.CatalogSearchItem, 0, len(res.Items))
	for _, it := range res.Items {
		apiItem, err := toAPICatalogSearchItem(it)
		if err != nil {
			return nil, err
		}
		items = append(items, apiItem)
	}
	return api.SearchCatalogItems200JSONResponse{Items: items, Total: res.Total}, nil
}

// CreateDiaryEntry 接收使用者確認後的食物清單，由 Go 計算營養素並寫入飲食紀錄。
func (h *handler) CreateDiaryEntry(ctx context.Context, req api.CreateDiaryEntryRequestObject) (api.CreateDiaryEntryResponseObject, error) {
	if h.diary == nil {
		return nil, errDBUnavailable
	}
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, errUnauthenticated
	}
	if req.Body == nil || len(req.Body.Items) == 0 {
		return api.CreateDiaryEntry400JSONResponse(errBody("INVALID_REQUEST", "items 不可為空", "items")), nil
	}

	in := diary.CreateEntryInput{
		UserID: user.ID,
		Items:  make([]diary.CreateItemInput, 0, len(req.Body.Items)),
	}
	if req.Body.EatenAt != nil {
		in.EatenAt = *req.Body.EatenAt
	}
	if req.Body.MealType != nil {
		in.MealType = diary.MealType(*req.Body.MealType)
	}
	if req.Body.Note != nil {
		in.Note = *req.Body.Note
	}
	if req.Body.JobId != nil {
		in.JobID = req.Body.JobId.String()
	}
	if req.Body.RawRecognitionJson != nil {
		raw, err := json.Marshal(req.Body.RawRecognitionJson)
		if err != nil {
			return api.CreateDiaryEntry400JSONResponse(
				errBody("INVALID_REQUEST", "raw_recognition_json 無法序列化", "raw_recognition_json"),
			), nil
		}
		in.RawRecognitionJSON = raw
	}
	for i, it := range req.Body.Items {
		ci := diary.CreateItemInput{
			DisplayName:    it.DisplayName,
			ConfirmedGrams: it.ConfirmedGrams,
		}
		if it.PredictedGrams != nil {
			ci.PredictedGrams = *it.PredictedGrams
		}
		if (it.ItemKind == nil) != (it.ItemId == nil) {
			return api.CreateDiaryEntry400JSONResponse(
				errBody("INVALID_REQUEST", "item_kind 與 item_id 須同時提供或同時省略", fmt.Sprintf("items[%d]", i)),
			), nil
		}
		if it.ItemKind != nil && it.ItemId != nil {
			ci.ItemRef = &product.ItemRef{
				Kind: product.ItemKind(*it.ItemKind),
				ID:   it.ItemId.String(),
			}
		}
		in.Items = append(in.Items, ci)
	}

	entry, err := h.diary.CreateEntry(ctx, in)
	var ve *diary.ValidationError
	switch {
	case err == nil:
		out, err := toAPIDiaryEntry(entry)
		if err != nil {
			return nil, err
		}
		return api.CreateDiaryEntry201JSONResponse(out), nil
	case errors.As(err, &ve):
		return api.CreateDiaryEntry400JSONResponse(errBody("INVALID_REQUEST", ve.Message, ve.Field)), nil
	case errors.Is(err, diary.ErrItemNotFound):
		return api.CreateDiaryEntry400JSONResponse(errBody("ITEM_NOT_FOUND", err.Error(), "items")), nil
	case errors.Is(err, diary.ErrInvalidJob):
		return api.CreateDiaryEntry400JSONResponse(errBody("INVALID_JOB", err.Error(), "job_id")), nil
	default:
		return nil, err
	}
}

// ListDiaryEntries 依時間範圍查詢目前登入者的飲食紀錄列表。
func (h *handler) ListDiaryEntries(ctx context.Context, req api.ListDiaryEntriesRequestObject) (api.ListDiaryEntriesResponseObject, error) {
	if h.diary == nil {
		return nil, errDBUnavailable
	}
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, errUnauthenticated
	}
	opts := diary.ListOptions{
		From: req.Params.From,
		To:   req.Params.To,
	}
	if req.Params.Limit != nil {
		opts.Limit = *req.Params.Limit
	}
	entries, err := h.diary.ListEntries(ctx, user.ID, opts)
	var ve *diary.ValidationError
	if errors.As(err, &ve) {
		return api.ListDiaryEntries400JSONResponse(errBody("INVALID_REQUEST", ve.Message, ve.Field)), nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]api.DiaryEntry, 0, len(entries))
	for _, e := range entries {
		ae, err := toAPIDiaryEntry(e)
		if err != nil {
			return nil, err
		}
		out = append(out, ae)
	}
	return api.ListDiaryEntries200JSONResponse(out), nil
}

// UpdateDiaryEntry 修改目前登入者的指定飲食紀錄，並由 Go 重新依資料庫計算八項營養素。
func (h *handler) UpdateDiaryEntry(ctx context.Context, req api.UpdateDiaryEntryRequestObject) (api.UpdateDiaryEntryResponseObject, error) {
	if h.diary == nil {
		return nil, errDBUnavailable
	}
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, errUnauthenticated
	}
	if req.Body == nil || len(req.Body.Items) == 0 {
		return api.UpdateDiaryEntry400JSONResponse(errBody("INVALID_REQUEST", "items 不可為空", "items")), nil
	}
	in := diary.UpdateEntryInput{
		UserID:  user.ID,
		EntryID: req.Id.String(),
		EatenAt: req.Body.EatenAt,
		Note:    req.Body.Note,
		Items:   make([]diary.CreateItemInput, 0, len(req.Body.Items)),
	}
	if req.Body.MealType != nil {
		in.MealType = diary.MealType(*req.Body.MealType)
	}
	for i, it := range req.Body.Items {
		ci := diary.CreateItemInput{
			DisplayName:    it.DisplayName,
			ConfirmedGrams: it.ConfirmedGrams,
		}
		if it.PredictedGrams != nil {
			ci.PredictedGrams = *it.PredictedGrams
		}
		if (it.ItemKind == nil) != (it.ItemId == nil) {
			return api.UpdateDiaryEntry400JSONResponse(
				errBody("INVALID_REQUEST", "item_kind 與 item_id 須同時提供或同時省略", fmt.Sprintf("items[%d]", i)),
			), nil
		}
		if it.ItemKind != nil && it.ItemId != nil {
			ci.ItemRef = &product.ItemRef{
				Kind: product.ItemKind(*it.ItemKind),
				ID:   it.ItemId.String(),
			}
		}
		in.Items = append(in.Items, ci)
	}

	entry, err := h.diary.UpdateEntry(ctx, in)
	var ve *diary.ValidationError
	switch {
	case err == nil:
		out, err := toAPIDiaryEntry(entry)
		if err != nil {
			return nil, err
		}
		return api.UpdateDiaryEntry200JSONResponse(out), nil
	case errors.Is(err, diary.ErrNotFound):
		return api.UpdateDiaryEntry404JSONResponse(errBody("ENTRY_NOT_FOUND", "找不到指定的飲食紀錄", "id")), nil
	case errors.As(err, &ve):
		return api.UpdateDiaryEntry400JSONResponse(errBody("INVALID_REQUEST", ve.Message, ve.Field)), nil
	case errors.Is(err, diary.ErrItemNotFound):
		return api.UpdateDiaryEntry400JSONResponse(errBody("ITEM_NOT_FOUND", err.Error(), "items")), nil
	default:
		return nil, err
	}
}

// DeleteDiaryEntry 刪除目前登入者的指定飲食紀錄。
func (h *handler) DeleteDiaryEntry(ctx context.Context, req api.DeleteDiaryEntryRequestObject) (api.DeleteDiaryEntryResponseObject, error) {
	if h.diary == nil {
		return nil, errDBUnavailable
	}
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, errUnauthenticated
	}
	err := h.diary.DeleteEntry(ctx, user.ID, req.Id.String())
	var ve *diary.ValidationError
	switch {
	case err == nil:
		return api.DeleteDiaryEntry204Response{}, nil
	case errors.Is(err, diary.ErrNotFound):
		return api.DeleteDiaryEntry404JSONResponse(errBody("ENTRY_NOT_FOUND", "找不到指定的飲食紀錄", "id")), nil
	case errors.As(err, &ve):
		return api.DeleteDiaryEntry400JSONResponse(errBody("INVALID_REQUEST", ve.Message, ve.Field)), nil
	default:
		return nil, err
	}
}

func (h *handler) GetProductByBarcode(ctx context.Context, req api.GetProductByBarcodeRequestObject) (api.GetProductByBarcodeResponseObject, error) {
	if h.barcode == nil {
		return nil, errDBUnavailable
	}
	p, err := h.barcode.Lookup(ctx, req.Code)
	var notFound *barcode.NotFoundError
	switch {
	case err == nil:
		out, err := toAPIProduct(p)
		if err != nil {
			return nil, err
		}
		return api.GetProductByBarcode200JSONResponse(out), nil
	case errors.Is(err, barcode.ErrInvalidGTIN):
		return api.GetProductByBarcode400JSONResponse(errBody("INVALID_BARCODE", err.Error(), "code")), nil
	case errors.Is(err, barcode.ErrStoreCode):
		return api.GetProductByBarcode400JSONResponse(errBody("BARCODE_STORE_CODE", err.Error(), "code")), nil
	case errors.As(err, &notFound):
		field := "gtin"
		return api.GetProductByBarcode404JSONResponse{
			Code: "PRODUCT_NOT_FOUND", Message: "資料庫沒有這個條碼的產品", Field: &field, Gtin: notFound.GTIN,
		}, nil
	default:
		return nil, err
	}
}

func toAPIAuthUser(u auth.User) (api.AuthUser, error) {
	var id openapi_types.UUID
	if err := id.UnmarshalText([]byte(u.ID)); err != nil {
		return api.AuthUser{}, fmt.Errorf("appapi: 使用者 ID %q 不是 UUID: %w", u.ID, err)
	}
	return api.AuthUser{
		Id:          id,
		Username:    u.Username,
		DisplayName: u.DisplayName,
	}, nil
}

// toAPIProduct 把領域型別轉成 API 型別；數值本來就是十進位字串，原樣搬過去。
func toAPIProduct(p product.Product) (api.Product, error) {
	out := api.Product{
		Barcode:            p.Barcode,
		Brand:              optional(p.Brand),
		ContentUnit:        api.ProductContentUnit(p.ContentUnit),
		Gtin:               p.GTIN,
		Name:               p.Name,
		NetContent:         optional(p.NetContent),
		ServingSize:        optional(p.ServingSize),
		ServingsPerPackage: optional(p.ServingsPerPackage),
		Nutrition:          make([]api.NutritionFacts, 0, len(p.Nutrition)),
	}
	if err := out.Id.UnmarshalText([]byte(p.ID)); err != nil {
		return api.Product{}, fmt.Errorf("appapi: 產品 ID %q 不是 UUID: %w", p.ID, err)
	}
	for _, n := range p.Nutrition {
		out.Nutrition = append(out.Nutrition, api.NutritionFacts{
			Basis:         api.NutritionFactsBasis(n.Basis),
			EnergyKcal:    n.EnergyKcal,
			ProteinG:      n.ProteinG,
			FatG:          n.FatG,
			SaturatedFatG: n.SaturatedFatG,
			TransFatG:     n.TransFatG,
			CarbohydrateG: n.CarbohydrateG,
			SugarG:        n.SugarG,
			SodiumMg:      n.SodiumMg,
		})
	}
	return out, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func parseUUIDPtr(s string) (*openapi_types.UUID, error) {
	if s == "" {
		return nil, nil
	}
	var u openapi_types.UUID
	if err := u.UnmarshalText([]byte(s)); err != nil {
		return nil, err
	}
	return &u, nil
}

func toAPIJob(j job.Job) (api.Job, error) {
	var id openapi_types.UUID
	if err := id.UnmarshalText([]byte(j.ID)); err != nil {
		return api.Job{}, fmt.Errorf("appapi: 任務 ID %q 不是 UUID: %w", j.ID, err)
	}
	out := api.Job{
		Id:        id,
		Kind:      j.Kind,
		Status:    api.JobStatus(j.Status),
		Error:     optional(j.Error),
		CreatedAt: j.CreatedAt,
		UpdatedAt: j.UpdatedAt,
	}
	if len(j.Result) > 0 {
		var res map[string]any
		if err := json.Unmarshal(j.Result, &res); err != nil {
			return api.Job{}, fmt.Errorf("appapi: 解析任務結果 JSON 失敗: %w", err)
		}
		out.Result = &res
	}
	return out, nil
}

func toAPICatalogSearchItem(it product.Item) (api.CatalogSearchItem, error) {
	var id openapi_types.UUID
	if err := id.UnmarshalText([]byte(it.Ref.ID)); err != nil {
		return api.CatalogSearchItem{}, fmt.Errorf("appapi: 品項 ID %q 不是 UUID: %w", it.Ref.ID, err)
	}
	out := api.CatalogSearchItem{
		Kind:        api.CatalogSearchItemKind(it.Ref.Kind),
		Id:          id,
		Name:        it.Name,
		Brand:       optional(it.Brand),
		Category:    optional(it.Category),
		Unit:        api.CatalogSearchItemUnit(it.Unit),
		ServingSize: optional(it.ServingSize),
		EnergyKcal:  optional(it.Per100.EnergyKcal),
		ProteinG:    optional(it.Per100.ProteinG),
	}
	if it.Per100Source != "" {
		src := api.CatalogSearchItemPer100Source(it.Per100Source)
		out.Per100Source = &src
	}
	return out, nil
}

const sseKeepaliveInterval = 15 * time.Second

type jobSSEResponse struct {
	ctx     context.Context
	initial job.Job
	updates <-chan job.Job
	unsub   func()
}

func (r jobSSEResponse) VisitStreamJobEventsResponse(w http.ResponseWriter) error {
	defer r.unsub()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	writeEvent := func(j job.Job) error {
		apiJob, err := toAPIJob(j)
		if err != nil {
			return err
		}
		b, err := json.Marshal(apiJob)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: job\ndata: %s\n\n", b); err != nil {
			return err
		}
		_ = rc.Flush()
		return nil
	}

	if err := writeEvent(r.initial); err != nil {
		return err
	}
	if r.initial.Status.IsTerminal() {
		return nil
	}

	ticker := time.NewTicker(sseKeepaliveInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			return nil
		case j, ok := <-r.updates:
			if !ok {
				return nil
			}
			if err := writeEvent(j); err != nil {
				return err
			}
			if j.Status.IsTerminal() {
				return nil
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return err
			}
			_ = rc.Flush()
		}
	}
}

func toAPIDiaryEntry(e diary.Entry) (api.DiaryEntry, error) {
	var id openapi_types.UUID
	if err := id.UnmarshalText([]byte(e.ID)); err != nil {
		return api.DiaryEntry{}, fmt.Errorf("appapi: 紀錄 ID %q 不是 UUID: %w", e.ID, err)
	}
	jobID, err := parseUUIDPtr(e.JobID)
	if err != nil {
		return api.DiaryEntry{}, fmt.Errorf("appapi: job_id %q 不是 UUID: %w", e.JobID, err)
	}
	items := make([]api.DiaryEntryItem, 0, len(e.Items))
	for _, it := range e.Items {
		var itemRowID openapi_types.UUID
		if err := itemRowID.UnmarshalText([]byte(it.ID)); err != nil {
			return api.DiaryEntry{}, fmt.Errorf("appapi: 項目 ID %q 不是 UUID: %w", it.ID, err)
		}
		ai := api.DiaryEntryItem{
			Id:             itemRowID,
			DisplayName:    it.DisplayName,
			PredictedGrams: optional(it.PredictedGrams),
			ConfirmedGrams: it.ConfirmedGrams,
			EnergyKcal:     optional(it.EnergyKcal),
			ProteinG:       optional(it.ProteinG),
			FatG:           optional(it.FatG),
			SaturatedFatG:  optional(it.SaturatedFatG),
			TransFatG:      optional(it.TransFatG),
			CarbohydrateG:  optional(it.CarbohydrateG),
			SugarG:         optional(it.SugarG),
			SodiumMg:       optional(it.SodiumMg),
		}
		if it.ItemRef != nil {
			k := api.DiaryEntryItemItemKind(it.ItemRef.Kind)
			ai.ItemKind = &k
			refID, err := parseUUIDPtr(it.ItemRef.ID)
			if err != nil {
				return api.DiaryEntry{}, fmt.Errorf("appapi: 品項 ID %q 不是 UUID: %w", it.ItemRef.ID, err)
			}
			ai.ItemId = refID
		}
		items = append(items, ai)
	}
	return api.DiaryEntry{
		Id:        id,
		EatenAt:   e.EatenAt,
		MealType:  api.DiaryEntryMealType(e.MealType),
		Note:      optional(e.Note),
		JobId:     jobID,
		Items:     items,
		CreatedAt: e.CreatedAt,
	}, nil
}

func errBody(code, message, field string) api.Error {
	e := api.Error{Code: code, Message: message}
	if field != "" {
		e.Field = &field
	}
	return e
}

// Error 是由 ResponseErrorHandlerFunc 輸出的錯誤；Status 只決定 HTTP 狀態碼，不出現在本文。
type Error struct {
	Status  int
	Code    string
	Message string
	Field   string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

const (
	codeDBUnavailable  = "DB_UNAVAILABLE"
	codeNotImplemented = "NOT_IMPLEMENTED"
)

var (
	errDBUnavailable   = &Error{http.StatusServiceUnavailable, codeDBUnavailable, "伺服器沒有設定資料庫（DATABASE_URL）", ""}
	errNotImplemented  = &Error{http.StatusNotImplemented, codeNotImplemented, "尚未實作", ""}
	errUnauthenticated = &Error{http.StatusUnauthorized, "UNAUTHENTICATED", "尚未登入或登入已過期", ""}
)

// limitBody 以 http.MaxBytesReader 限制請求本文大小；食物辨識端點放寬至 MaxRecognitionBodyBytes。
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			limit := int64(MaxBodyBytes)
			if r.URL.Path == "/recognition/food" {
				limit = MaxRecognitionBodyBytes
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

// requestError 把讀取請求本文的錯誤轉成 *Error：超過本文上限為 413 REQUEST_TOO_LARGE，其餘為 400 INVALID_REQUEST。
func requestError(err error) *Error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &Error{http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE",
			fmt.Sprintf("請求本文超過 %d 位元組", tooLarge.Limit), ""}
	}
	return &Error{http.StatusBadRequest, "INVALID_REQUEST", err.Error(), ""}
}

// toError：已是 *Error 原樣採用；其他（資料庫錯誤等）一律 500，不把內部訊息回給用戶端。
func toError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{http.StatusInternalServerError, "INTERNAL", "伺服器內部錯誤", ""}
}

func writeError(w http.ResponseWriter, e *Error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(errBody(e.Code, e.Message, e.Field))
}
