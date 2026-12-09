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

	api "github.com/your-org/diet-app/api/gen/openapi/appapi"
	"github.com/your-org/diet-app/api/internal/barcode"
	"github.com/your-org/diet-app/api/internal/platform/requestid"
	"github.com/your-org/diet-app/api/internal/product"
)

// BarcodeLookup 是條碼查詢的 service 介面；正式實作為 *barcode.Service。
type BarcodeLookup interface {
	Lookup(ctx context.Context, code string) (product.Product, error)
}

// Options 是 APP API 依賴的各領域 service；nil 表示沒有設定資料庫，相關端點回 503 DB_UNAVAILABLE。
type Options struct {
	Barcode BarcodeLookup
	Logger  *slog.Logger
}

// Register 把 APP API 的路由註冊到 mux（含 GET /healthz）。
func Register(mux *http.ServeMux, opts Options) {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	h := &handler{barcode: opts.Barcode}
	strict := api.NewStrictHandlerWithOptions(h, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, &Error{http.StatusBadRequest, "INVALID_REQUEST", err.Error(), ""})
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			e := toError(err)
			if e.Status >= http.StatusInternalServerError && e.Code != codeDBUnavailable && e.Code != codeNotImplemented {
				logger.ErrorContext(r.Context(), "appapi",
					"request_id", requestid.From(r.Context()), "path", r.URL.Path, "err", err)
			}
			writeError(w, e)
		},
	})
	api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		BaseRouter: mux,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, &Error{http.StatusBadRequest, "INVALID_REQUEST", err.Error(), ""})
		},
	})
}

type handler struct {
	barcode BarcodeLookup
}

var _ api.StrictServerInterface = (*handler)(nil)

func (h *handler) GetHealth(context.Context, api.GetHealthRequestObject) (api.GetHealthResponseObject, error) {
	return api.GetHealth200TextResponse("ok"), nil
}

// ParseInvoice 屬於模組二 Phase 3，尚未實作。
func (h *handler) ParseInvoice(context.Context, api.ParseInvoiceRequestObject) (api.ParseInvoiceResponseObject, error) {
	return nil, errNotImplemented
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
	errDBUnavailable  = &Error{http.StatusServiceUnavailable, codeDBUnavailable, "伺服器沒有設定資料庫（DATABASE_URL）", ""}
	errNotImplemented = &Error{http.StatusNotImplemented, codeNotImplemented, "尚未實作", ""}
)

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
