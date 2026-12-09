package pgstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/your-org/diet-app/api/internal/auth"
	"github.com/your-org/diet-app/api/internal/coldstart"
	"github.com/your-org/diet-app/api/internal/coldstart/coldstarttest"
	"github.com/your-org/diet-app/api/internal/product"
)

// TestProductRepository 以冷啟動流程建立產品並修正一次營養數值，再以條碼查詢讀回：
// 只回傳目前有效的版本，數值為資料庫 NUMERIC 的文字形式。
func TestProductRepository(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	user, err := auth.NewService(db).CreateUser(ctx, "ben", "阿班", "long-enough-pw")
	if err != nil {
		t.Fatal(err)
	}
	svc := coldstart.NewService(db, coldstarttest.NewMemObjects(), coldstarttest.FakePreprocessor{}, nil)
	confirm := func(draft coldstart.Draft, req coldstart.ConfirmRequest) coldstart.Product {
		t.Helper()
		sub, err := svc.Create(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range coldstart.Kinds {
			if _, err := svc.UploadImage(ctx, sub.ID, k, pngBytes(t, 40, 30)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.SaveDraft(ctx, sub.ID, draft, ""); err != nil {
			t.Fatal(err)
		}
		_, p, err := svc.Confirm(ctx, user.ID, sub.ID, req, "")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	created := confirm(fullDraft("036000291452"), coldstart.ConfirmRequest{Mode: coldstart.ModeCreate})
	revised := fullDraft("036000291452")
	revised.Nutrition.Per100.SodiumMg, revised.Nutrition.PerServing.SodiumMg = f(520), f(156)
	confirm(revised, coldstart.ConfirmRequest{Mode: coldstart.ModeReviseNutrition, ProductID: created.ID})

	repo := db.Products()
	got, err := repo.ProductByGTIN(ctx, "00036000291452")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.Barcode != "036000291452" || got.Brand != "測試" || got.ContentUnit != "g" ||
		got.NetContent != "60.00" || got.ServingSize != "30.00" || got.ServingsPerPackage != "2.00" {
		t.Errorf("產品 = %+v", got)
	}
	if len(got.Nutrition) != 2 {
		t.Fatalf("應只有兩筆有效的營養標示（每種基準一筆），得到 %+v", got.Nutrition)
	}
	for _, n := range got.Nutrition {
		want := map[product.Basis]string{product.BasisPer100: "520.00", product.BasisPerServing: "156.00"}[n.Basis]
		if n.SodiumMg != want {
			t.Errorf("%s 的鈉 = %q，want %q（已被取代的版本不應回傳）", n.Basis, n.SodiumMg, want)
		}
	}
	if got.Nutrition[0].Basis == product.BasisPerServing && got.Nutrition[0].ProteinG != "2.10" {
		t.Errorf("每份蛋白質 = %q", got.Nutrition[0].ProteinG)
	}

	// 經 product.Service：數值整理成最短形式
	viaService, err := product.NewService(repo).ByGTIN(ctx, "00036000291452")
	if err != nil {
		t.Fatal(err)
	}
	if viaService.ServingSize != "30" || viaService.Nutrition[0].Basis != product.BasisPerServing ||
		viaService.Nutrition[0].ProteinG != "2.1" {
		t.Errorf("經 Service = %+v", viaService)
	}

	if _, err := repo.ProductByGTIN(ctx, "04710088410108"); !errors.Is(err, product.ErrNotFound) {
		t.Errorf("不存在的 GTIN：%v", err)
	}
}
