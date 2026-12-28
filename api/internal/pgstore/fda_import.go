package pgstore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/your-org/diet-app/api/internal/product"
	"github.com/your-org/diet-app/api/internal/product/fda"
)

var _ fda.Store = (*DB)(nil)

// ImportFDAFoods 以單一交易匯入指定版本（須為 YYYY-MM-DD）的食藥署食物與俗名別名（模組三 Phase 3）。
//
// 版本保護：若 version 早於資料庫現有任何有效食藥署食物的版本，整批拒絕並回傳錯誤（防止誤匯舊檔覆蓋新版）。
// 同一 (source_code, version) 已存在且有效時略過（重跑冪等）；
// 已有舊版有效列時先為舊列填入 superseded_at，再新增新版列並把舊列別名（含手動別名與 created_by）複製到新列；
// opts.RetireMissing 為 true 時，未出現在本次新檔中的舊版有效列一併標記失效。
func (db *DB) ImportFDAFoods(ctx context.Context, version string, foods []fda.Food, opts fda.ImportOptions) (fda.ImportReport, error) {
	version, err := fda.ValidateVersion(version)
	if err != nil {
		return fda.ImportReport{}, err
	}
	seen := make(map[string]struct{}, len(foods))
	codes := make([]string, 0, len(foods))
	for _, f := range foods {
		if strings.TrimSpace(f.SourceCode) == "" {
			return fda.ImportReport{}, errors.New("pgstore: 食物缺少整合編號（source_code）")
		}
		if strings.TrimSpace(f.Name) == "" {
			return fda.ImportReport{}, fmt.Errorf("pgstore: 食物 %s 缺少名稱", f.SourceCode)
		}
		if _, dup := seen[f.SourceCode]; dup {
			return fda.ImportReport{}, fmt.Errorf("pgstore: 匯入清單中有重複的整合編號 %s", f.SourceCode)
		}
		seen[f.SourceCode] = struct{}{}
		codes = append(codes, f.SourceCode)
	}
	if len(foods) == 0 {
		if opts.RetireMissing {
			return fda.ImportReport{}, errors.New("pgstore: 匯入清單為空，拒絕套用下架未出現品項（--retire-missing）")
		}
		return fda.ImportReport{}, nil
	}

	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return fda.ImportReport{}, fmt.Errorf("pgstore: 開始食藥署匯入交易: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 全表版本防倒退檢查：不允許匯入比現有有效版本更舊的檔案（避免誤匯舊檔蓋掉新版）
	var maxActiveVersion string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(source_version), '')
		FROM foods
		WHERE source = $1 AND superseded_at IS NULL`,
		fda.SourceFDATW,
	).Scan(&maxActiveVersion); err != nil {
		return fda.ImportReport{}, fmt.Errorf("pgstore: 查詢目前食藥署版本: %w", err)
	}
	if maxActiveVersion != "" && version < maxActiveVersion {
		return fda.ImportReport{}, fmt.Errorf("pgstore: 資料庫現有有效版本為 %s，不可匯入較舊的版本 %s", maxActiveVersion, version)
	}

	var report fda.ImportReport
	for _, f := range foods {
		// 1. 檢查同一版本是否已匯入
		var existingID string
		var superseded bool
		err := tx.QueryRow(ctx, `
			SELECT id::text, superseded_at IS NOT NULL
			FROM foods
			WHERE source = $1 AND source_code = $2 AND source_version = $3`,
			fda.SourceFDATW, f.SourceCode, version,
		).Scan(&existingID, &superseded)
		if err == nil {
			if superseded {
				return fda.ImportReport{}, fmt.Errorf("pgstore: 食物 %s 的版本 %s 已被更新版本取代，不可重複匯入舊版", f.SourceCode, version)
			}
			report.Skipped++
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fda.ImportReport{}, fmt.Errorf("pgstore: 查詢既有版本 %s: %w", f.SourceCode, err)
		}

		// 2. 檢查是否有舊版有效列並以 FOR UPDATE 鎖定，避免匯入瞬間與 AddAlias（FOR SHARE）競態漏複製別名
		var oldID, oldVersion string
		err = tx.QueryRow(ctx, `
			SELECT id::text, source_version
			FROM foods
			WHERE source = $1 AND source_code = $2 AND superseded_at IS NULL
			FOR UPDATE`,
			fda.SourceFDATW, f.SourceCode,
		).Scan(&oldID, &oldVersion)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fda.ImportReport{}, fmt.Errorf("pgstore: 查詢有效版本 %s: %w", f.SourceCode, err)
		}
		if oldID != "" {
			if version < oldVersion {
				return fda.ImportReport{}, fmt.Errorf("pgstore: 食物 %s 現有有效版本為 %s，不可匯入較舊的版本 %s", f.SourceCode, oldVersion, version)
			}
			if _, err := tx.Exec(ctx, `UPDATE foods SET superseded_at = now() WHERE id = $1`, oldID); err != nil {
				return fda.ImportReport{}, fmt.Errorf("pgstore: 標記舊版食物 %s 失效: %w", f.SourceCode, err)
			}
			report.Superseded++
		} else {
			report.Inserted++
		}

		// 3. 寫入新版食物列（空字串一律轉為 SQL NULL，不補 0）
		var newID string
		err = tx.QueryRow(ctx, `
			INSERT INTO foods (
				source, source_code, source_version, name, name_en, category, data_category, description,
				refuse_rate, energy_kcal, protein_g, fat_g, saturated_fat_g,
				trans_fat_g, carbohydrate_g, sugar_g, sodium_mg
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7, $8,
				$9::text::numeric, $10::text::numeric, $11::text::numeric, $12::text::numeric, $13::text::numeric,
				$14::text::numeric, $15::text::numeric, $16::text::numeric, $17::text::numeric
			) RETURNING id::text`,
			fda.SourceFDATW, f.SourceCode, version, f.Name,
			optStr(f.NameEn), optStr(f.Category), optStr(string(f.DataCategory)), optStr(f.Description),
			optStr(f.RefuseRate),
			optStr(f.Per100.EnergyKcal), optStr(f.Per100.ProteinG), optStr(f.Per100.FatG), optStr(f.Per100.SaturatedFatG),
			optStr(f.Per100.TransFatG), optStr(f.Per100.CarbohydrateG), optStr(f.Per100.SugarG), optStr(f.Per100.SodiumMg),
		).Scan(&newID)
		if err != nil {
			return fda.ImportReport{}, fmt.Errorf("pgstore: 寫入食物 %s: %w", f.SourceCode, err)
		}

		// 4. 寫入本版俗名別名（source = 'fda_common_name'）
		for _, raw := range f.CommonNames {
			alias := strings.TrimSpace(raw)
			norm := product.NormalizeAlias(alias)
			if alias == "" || norm == "" {
				continue
			}
			tag, err := tx.Exec(ctx, `
				INSERT INTO food_aliases (food_id, alias, normalized, source)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT (COALESCE(product_id, food_id), normalized) DO NOTHING`,
				newID, alias, norm, fda.AliasSourceFDACommonName,
			)
			if err != nil {
				return fda.ImportReport{}, fmt.Errorf("pgstore: 寫入食物 %s 別名 %q: %w", f.SourceCode, alias, err)
			}
			report.AliasesAdded += int(tag.RowsAffected())
		}

		// 5. 若有被取代的舊列，把舊列的別名（包含組員手動新增的 manual 別名與 created_by）複製到新列；
		// 加上 COALESCE(product_id, food_id) = $2 命中既有的 food_aliases_item_idx，避免迴圈內全表掃描。
		if oldID != "" {
			tag, err := tx.Exec(ctx, `
				INSERT INTO food_aliases (food_id, alias, normalized, source, created_by)
				SELECT $1, alias, normalized, source, created_by
				FROM food_aliases
				WHERE COALESCE(product_id, food_id) = $2 AND food_id = $2
				ON CONFLICT (COALESCE(product_id, food_id), normalized) DO NOTHING`,
				newID, oldID,
			)
			if err != nil {
				return fda.ImportReport{}, fmt.Errorf("pgstore: 複製食物 %s 舊版別名: %w", f.SourceCode, err)
			}
			report.AliasesAdded += int(tag.RowsAffected())
		}
	}

	// 6. 選用下架模式：把未出現在新版完整檔案中的較舊食藥署食物標記失效
	if opts.RetireMissing {
		tag, err := tx.Exec(ctx, `
			UPDATE foods
			SET superseded_at = now()
			WHERE source = $1
			  AND superseded_at IS NULL
			  AND source_version < $2
			  AND NOT (source_code = ANY($3::text[]))`,
			fda.SourceFDATW, version, codes,
		)
		if err != nil {
			return fda.ImportReport{}, fmt.Errorf("pgstore: 下架新版未出現的舊食物: %w", err)
		}
		report.Retired = int(tag.RowsAffected())
	}

	if err := tx.Commit(ctx); err != nil {
		return fda.ImportReport{}, fmt.Errorf("pgstore: 送出食藥署匯入交易: %w", err)
	}
	return report, nil
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
