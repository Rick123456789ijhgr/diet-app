package fda

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/your-org/diet-app/api/internal/product"
)

// ValidateVersion 驗證食藥署資料版本是否為嚴格的 YYYY-MM-DD 合法日期（例如 2026-10-05）。
// 固定格式讓資料庫與匯入程式可直接以字典序比較版本新舊，防止誤匯舊版覆蓋新版。
func ValidateVersion(version string) (string, error) {
	v := strings.TrimSpace(version)
	if len(v) != 10 {
		return "", fmt.Errorf("fda: 資料版本 %q 格式須為 YYYY-MM-DD（例如 2026-10-05）", version)
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil || t.Format("2006-01-02") != v {
		return "", fmt.Errorf("fda: 資料版本 %q 不是合法的 YYYY-MM-DD 日期", version)
	}
	return v, nil
}

// ImportOptions 控制食藥署資料匯入行為。
type ImportOptions struct {
	// RetireMissing 為 true 時，將資料庫中未出現在本次新檔內的舊版有效食藥署食物標記失效（superseded_at）。
	// 匯入完整的食藥署新版檔案時建議開啟；只匯入部分測試資料時維持 false。
	RetireMissing bool
}

// Store 負責把解析後的食藥署食物與俗名別名寫入資料庫；正式實作在 internal/pgstore。
type Store interface {
	// ImportFDAFoods 以單一交易寫入指定版本（須通過 ValidateVersion）的食藥署食物：
	//   - 若 version 早於資料庫現有的有效版本，拒絕匯入並回傳錯誤。
	//   - 同 source_code ＋ 同 version 已存在且有效：略過（冪等重跑，不重複寫入）。
	//   - 同 source_code 已有舊版有效列：舊列填 superseded_at，新增新版列，並將舊列別名複製到新列。
	//   - 首次出現的 source_code：直接新增列與俗名別名（source = 'fda_common_name'）。
	//   - opts.RetireMissing 為 true 時，未出現在本次檔案內的較舊有效列一併標記 superseded_at。
	ImportFDAFoods(ctx context.Context, version string, foods []Food, opts ImportOptions) (ImportReport, error)
}

// ImportReport 是寫入資料庫後的統計摘要。
type ImportReport struct {
	Inserted     int // 首次新增的食物數
	Superseded   int // 取代舊版的食物數
	Skipped      int // 同版本已存在而略過的食物數
	Retired      int // 因未出現在新版檔案而被標記下架的舊版食物數
	AliasesAdded int // 本次實際寫入 food_aliases 的筆數（含複製自舊版的別名）
}

// FileResult 是讀取並解析本機檔案（支援 .csv 與 .zip）的結果。
type FileResult struct {
	SHA256   string // 原始檔案（未解壓縮前）的 SHA-256 十六進位小寫
	Entry    string // 若輸入是 .zip，記錄內部讀取的 CSV 檔名；直接讀 .csv 時為空
	Foods    []Food
	Warnings []Warning
}

// ParseStats 彙整解析後的食物資料類別分布與八大營養素缺值筆數，供 --dry-run 與匯入摘要驗證檔案品質。
type ParseStats struct {
	Total               int
	SampleBasic         int
	SampleAverage       int
	MissingEnergy       int
	MissingProtein      int
	MissingFat          int
	MissingSaturatedFat int
	MissingTransFat     int
	MissingCarbohydrate int
	MissingSugar        int
	MissingSodium       int
}

// Summarize 統計解析出的食物筆數、資料類別分布與各項營養素的缺值筆數。
func Summarize(foods []Food) ParseStats {
	s := ParseStats{Total: len(foods)}
	for _, f := range foods {
		switch f.DataCategory {
		case product.DataCategorySampleBasic:
			s.SampleBasic++
		case product.DataCategorySampleAverage:
			s.SampleAverage++
		}
		if f.Per100.EnergyKcal == "" {
			s.MissingEnergy++
		}
		if f.Per100.ProteinG == "" {
			s.MissingProtein++
		}
		if f.Per100.FatG == "" {
			s.MissingFat++
		}
		if f.Per100.SaturatedFatG == "" {
			s.MissingSaturatedFat++
		}
		if f.Per100.TransFatG == "" {
			s.MissingTransFat++
		}
		if f.Per100.CarbohydrateG == "" {
			s.MissingCarbohydrate++
		}
		if f.Per100.SugarG == "" {
			s.MissingSugar++
		}
		if f.Per100.SodiumMg == "" {
			s.MissingSodium++
		}
	}
	return s
}

// ParseFile 計算本機檔案的 SHA-256 並以 Parse 解析內容；支援直接傳入 .csv 或食藥署下載的 .zip。
func ParseFile(path string) (FileResult, error) {
	sum, err := hashFile(path)
	if err != nil {
		return FileResult{}, err
	}
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		return parseZipFile(path, sum)
	}
	f, err := os.Open(path)
	if err != nil {
		return FileResult{}, fmt.Errorf("fda: 開啟檔案 %s: %w", path, err)
	}
	defer f.Close()
	foods, warnings, err := Parse(f)
	if err != nil {
		return FileResult{}, err
	}
	return FileResult{SHA256: sum, Foods: foods, Warnings: warnings}, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("fda: 開啟檔案 %s: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("fda: 計算 SHA-256: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func parseZipFile(path, sum string) (FileResult, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return FileResult{}, fmt.Errorf("fda: 開啟 ZIP 檔 %s: %w", path, err)
	}
	defer zr.Close()

	var csvFiles []*zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(f.Name), ".csv") {
			csvFiles = append(csvFiles, f)
		}
	}
	if len(csvFiles) == 0 {
		return FileResult{}, errors.New("fda: ZIP 檔內找不到任何 .csv 檔案")
	}
	if len(csvFiles) > 1 {
		names := make([]string, len(csvFiles))
		for i, f := range csvFiles {
			names[i] = f.Name
		}
		return FileResult{}, fmt.Errorf("fda: ZIP 檔內有多個 .csv（%s），請先解壓後指定單一檔案", strings.Join(names, "、"))
	}

	rc, err := csvFiles[0].Open()
	if err != nil {
		return FileResult{}, fmt.Errorf("fda: 讀取 ZIP 內的 %s: %w", csvFiles[0].Name, err)
	}
	defer rc.Close()

	// 限制單一解壓 CSV 的大小上限（256 MiB），防範異常壓縮炸彈耗盡記憶體
	const maxZipCSVBytes = 256 << 20
	if csvFiles[0].UncompressedSize64 > maxZipCSVBytes {
		return FileResult{}, fmt.Errorf("fda: ZIP 內的 %s 超過大小上限（%d 位元組）", csvFiles[0].Name, maxZipCSVBytes)
	}
	limited := &io.LimitedReader{R: rc, N: maxZipCSVBytes + 1}
	foods, warnings, err := Parse(limited)
	if err != nil {
		return FileResult{}, err
	}
	if limited.N == 0 {
		return FileResult{}, fmt.Errorf("fda: ZIP 內的 %s 超過大小上限（%d 位元組）", csvFiles[0].Name, maxZipCSVBytes)
	}
	return FileResult{
		SHA256:   sum,
		Entry:    csvFiles[0].Name,
		Foods:    foods,
		Warnings: warnings,
	}, nil
}
