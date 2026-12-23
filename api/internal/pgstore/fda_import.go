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

// ImportFDAFoods 以單一交易匯入指定版本的食藥署食物與俗名別名（模組三 Phase 3）。
//
// 同一 (source_code, version) 已存在且有效時略過（重跑冪等）；
// 已有舊版有效列時先為舊列填入 superseded_at，再新增新版列並把舊列別名（含手動別名與 created_by）複製到新列。
func (db *DB) ImportFDAFoods(ctx context.Context, version string, foods []fda.Food) (fda.ImportReport, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		return fda.ImportReport{}, errors.New("pgstore: 匯入版本不可為空")
	}
	seen := make(map[string]struct{}, len(foods))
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
	}
	if len(foods) == 0 {
		return fda.ImportReport{}, nil
	}

	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return fda.ImportReport{}, fmt.Errorf("pgstore: 開始食藥署匯入交易: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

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

		// 2. 檢查是否有舊版有效列；若有則先標記 superseded_at（遵守 foods_current_idx 唯一限制）
		var oldID string
		err = tx.QueryRow(ctx, `
			SELECT id::text
			FROM foods
			WHERE source = $1 AND source_code = $2 AND superseded_at IS NULL`,
			fda.SourceFDATW, f.SourceCode,
		).Scan(&oldID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fda.ImportReport{}, fmt.Errorf("pgstore: 查詢有效版本 %s: %w", f.SourceCode, err)
		}
		if oldID != "" {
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
				source, source_code, source_version, name, name_en, category, description,
				refuse_rate, energy_kcal, protein_g, fat_g, saturated_fat_g,
				trans_fat_g, carbohydrate_g, sugar_g, sodium_mg
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7,
				$8::text::numeric, $9::text::numeric, $10::text::numeric, $11::text::numeric, $12::text::numeric,
				$13::text::numeric, $14::text::numeric, $15::text::numeric, $16::text::numeric
			) RETURNING id::text`,
			fda.SourceFDATW, f.SourceCode, version, f.Name,
			optStr(f.NameEn), optStr(f.Category), optStr(f.Description),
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

		// 5. 若有被取代的舊列，把舊列的別名（包含組員手動新增的 manual 別名與 created_by）複製到新列
		if oldID != "" {
			tag, err := tx.Exec(ctx, `
				INSERT INTO food_aliases (food_id, alias, normalized, source, created_by)
				SELECT $1, alias, normalized, source, created_by
				FROM food_aliases
				WHERE food_id = $2
				ON CONFLICT (COALESCE(product_id, food_id), normalized) DO NOTHING`,
				newID, oldID,
			)
			if err != nil {
				return fda.ImportReport{}, fmt.Errorf("pgstore: 複製食物 %s 舊版別名: %w", f.SourceCode, err)
			}
			report.AliasesAdded += int(tag.RowsAffected())
		}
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
