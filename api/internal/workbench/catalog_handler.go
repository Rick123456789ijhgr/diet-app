package workbench

import (
	"context"
	"errors"
	"net/http"

	"google.golang.org/grpc/codes"

	api "github.com/your-org/diet-app/api/gen/openapi/workbenchapi"
	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
	"github.com/your-org/diet-app/api/internal/platform/aiclient"
	"github.com/your-org/diet-app/api/internal/product"
)

// 產品資料庫檢視與手動別名（模組三 Phase 5）：只做登入檢查與型別轉換，
// 查詢與寫入邏輯在 product.ItemService，Python 對照經 Service.CatalogItemFromPython 呼叫 gRPC。

var errCatalogDBUnavailable = &Error{
	Status:  http.StatusServiceUnavailable,
	Code:    "DB_UNAVAILABLE",
	Message: "產品資料庫需要設定資料庫連線（DATABASE_URL）",
}

// CatalogItemFromPython 呼叫 Python 的 WorkbenchService.GetCatalogItem，取得 Python 唯讀帳號讀到的品項。
func (s *Service) CatalogItemFromPython(ctx context.Context, kind, id string) (api.PythonCatalogItemResponse, error) {
	resp, err := s.ai.GetCatalogItem(ctx, &dietaiv1.GetCatalogItemRequest{Kind: kind, Id: id})
	if err != nil {
		var aiErr *aiclient.Error
		if errors.As(err, &aiErr) && aiErr.Code == codes.Unimplemented {
			return api.PythonCatalogItemResponse{}, &Error{
				Status:  http.StatusBadGateway,
				Code:    "AI_NOT_DEV_MODE",
				Message: "Python 未以開發模式啟動（WORKBENCH_DEV_TOOLS=1）",
			}
		}
		return api.PythonCatalogItemResponse{}, err
	}
	out := api.PythonCatalogItemResponse{Found: resp.GetFound()}
	if resp.GetFound() && resp.GetItem() != nil {
		item := protoCatalogItem(resp.GetItem())
		out.Item = &item
	}
	return out, nil
}

func (h *handler) SearchCatalogItems(ctx context.Context, req api.SearchCatalogItemsRequestObject) (api.SearchCatalogItemsResponseObject, error) {
	if _, err := currentUser(ctx); err != nil {
		return nil, err
	}
	if h.catalog == nil {
		return nil, errCatalogDBUnavailable
	}
	filter := product.SearchFilter{
		Query: deref(req.Params.Q),
		Limit: deref(req.Params.Limit),
	}
	if req.Params.Kind != nil {
		filter.Kind = product.ItemKind(*req.Params.Kind)
	}
	res, err := h.catalog.Search(ctx, filter)
	if err != nil {
		return nil, err
	}
	items := make([]api.CatalogItem, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, apiCatalogItem(it))
	}
	return api.SearchCatalogItems200JSONResponse{Items: items, Total: res.Total}, nil
}

func (h *handler) GetCatalogItem(ctx context.Context, req api.GetCatalogItemRequestObject) (api.GetCatalogItemResponseObject, error) {
	if _, err := currentUser(ctx); err != nil {
		return nil, err
	}
	if h.catalog == nil {
		return nil, errCatalogDBUnavailable
	}
	it, err := h.catalog.Item(ctx, product.ItemRef{Kind: product.ItemKind(req.Kind), ID: req.ItemId})
	if err != nil {
		return nil, err
	}
	return api.GetCatalogItem200JSONResponse(apiCatalogItem(it)), nil
}

func (h *handler) AddCatalogAlias(ctx context.Context, req api.AddCatalogAliasRequestObject) (api.AddCatalogAliasResponseObject, error) {
	u, err := currentUser(ctx)
	if err != nil {
		return nil, err
	}
	if h.catalog == nil {
		return nil, errCatalogDBUnavailable
	}
	ref := product.ItemRef{Kind: product.ItemKind(req.Kind), ID: req.ItemId}
	if err := h.catalog.AddAlias(ctx, ref, req.Body.Alias, u.ID); err != nil {
		return nil, err
	}
	it, err := h.catalog.Item(ctx, ref)
	if err != nil {
		return nil, err
	}
	return api.AddCatalogAlias201JSONResponse(apiCatalogItem(it)), nil
}

func (h *handler) DeleteCatalogAlias(ctx context.Context, req api.DeleteCatalogAliasRequestObject) (api.DeleteCatalogAliasResponseObject, error) {
	if _, err := currentUser(ctx); err != nil {
		return nil, err
	}
	if h.catalog == nil {
		return nil, errCatalogDBUnavailable
	}
	ref := product.ItemRef{Kind: product.ItemKind(req.Kind), ID: req.ItemId}
	if err := h.catalog.DeleteAlias(ctx, ref, req.Params.Alias); err != nil {
		return nil, err
	}
	it, err := h.catalog.Item(ctx, ref)
	if err != nil {
		return nil, err
	}
	return api.DeleteCatalogAlias200JSONResponse(apiCatalogItem(it)), nil
}

func (h *handler) GetCatalogItemFromPython(ctx context.Context, req api.GetCatalogItemFromPythonRequestObject) (api.GetCatalogItemFromPythonResponseObject, error) {
	if _, err := currentUser(ctx); err != nil {
		return nil, err
	}
	if !h.devTools {
		return nil, errDevToolsOff
	}
	out, err := h.svc.CatalogItemFromPython(ctx, string(req.Kind), req.ItemId)
	if err != nil {
		return nil, err
	}
	return api.GetCatalogItemFromPython200JSONResponse(out), nil
}

func apiCatalogItem(it product.Item) api.CatalogItem {
	manual := nonNil(it.ManualAliases)
	out := api.CatalogItem{
		Kind:        api.CatalogItemKind(it.Ref.Kind),
		Id:          it.Ref.ID,
		Name:        it.Name,
		NameEn:      optString(it.NameEn),
		Brand:       optString(it.Brand),
		Category:    optString(it.Category),
		Gtin:        optString(it.GTIN),
		Unit:        api.ContentUnit(it.Unit),
		ServingSize: optString(it.ServingSize),
		RefuseRate:  optString(it.RefuseRate),
		Per100: api.CatalogPer100{
			EnergyKcal:    optString(it.Per100.EnergyKcal),
			ProteinG:      optString(it.Per100.ProteinG),
			FatG:          optString(it.Per100.FatG),
			SaturatedFatG: optString(it.Per100.SaturatedFatG),
			TransFatG:     optString(it.Per100.TransFatG),
			CarbohydrateG: optString(it.Per100.CarbohydrateG),
			SugarG:        optString(it.Per100.SugarG),
			SodiumMg:      optString(it.Per100.SodiumMg),
		},
		Aliases:       nonNil(it.Aliases),
		ManualAliases: &manual,
	}
	if it.DataCategory != "" {
		dc := api.CatalogFoodDataCategory(it.DataCategory)
		out.DataCategory = &dc
	}
	if it.Per100Source != "" {
		src := api.CatalogPer100Source(it.Per100Source)
		out.Per100Source = &src
	}
	return out
}

func protoCatalogItem(p *dietaiv1.CatalogItem) api.CatalogItem {
	n := p.GetPer_100()
	out := api.CatalogItem{
		Kind:        api.CatalogItemKind(p.GetKind()),
		Id:          p.GetId(),
		Name:        p.GetName(),
		NameEn:      clonePtr(p.NameEn),
		Brand:       clonePtr(p.Brand),
		Category:    clonePtr(p.Category),
		Gtin:        clonePtr(p.Gtin),
		Unit:        api.ContentUnit(p.GetUnit()),
		ServingSize: clonePtr(p.ServingSize),
		RefuseRate:  clonePtr(p.RefuseRate),
		Per100: api.CatalogPer100{
			EnergyKcal:    clonePtr(n.EnergyKcal),
			ProteinG:      clonePtr(n.ProteinG),
			FatG:          clonePtr(n.FatG),
			SaturatedFatG: clonePtr(n.SaturatedFatG),
			TransFatG:     clonePtr(n.TransFatG),
			CarbohydrateG: clonePtr(n.CarbohydrateG),
			SugarG:        clonePtr(n.SugarG),
			SodiumMg:      clonePtr(n.SodiumMg),
		},
		Aliases: nonNil(p.GetAliases()),
	}
	if p.DataCategory != nil {
		dc := api.CatalogFoodDataCategory(*p.DataCategory)
		out.DataCategory = &dc
	}
	if p.Per_100Source != nil {
		src := api.CatalogPer100Source(*p.Per_100Source)
		out.Per100Source = &src
	}
	return out
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func clonePtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}
