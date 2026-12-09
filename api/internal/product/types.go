package product

import "errors"

// ErrNotFound 表示資料庫中沒有這個 GTIN 的產品。
var ErrNotFound = errors.New("product: 找不到產品")

// Basis 是營養標示的基準；per_100 的單位見 Product.ContentUnit（每 100 公克或每 100 毫升）。
type Basis string

const (
	BasisPerServing Basis = "per_serving"
	BasisPer100     Basis = "per_100"
)

// Nutrition 是一筆目前有效（未被取代）的營養標示。
//
// 數值一律是十進位字串（例如 "2.1"），由資料庫的 NUMERIC 直接轉成文字，不經浮點數（根目錄 CLAUDE.md 規則 1）。
type Nutrition struct {
	Basis         Basis
	EnergyKcal    string
	ProteinG      string
	FatG          string
	SaturatedFatG string
	TransFatG     string
	CarbohydrateG string
	SugarG        string
	SodiumMg      string
}

// Product 是條碼查詢回傳的產品基本資料與目前有效的營養標示。
//
// NetContent、ServingSize、ServingsPerPackage 為十進位字串，空字串表示未填。
type Product struct {
	ID                 string
	GTIN               string // 補 0 到 14 碼
	Barcode            string // 標示上的原樣
	Name               string
	Brand              string
	NetContent         string
	ContentUnit        string // g 或 ml
	ServingSize        string
	ServingsPerPackage string
	Nutrition          []Nutrition // 每種基準最多一筆，依 per_serving、per_100 排序
}
