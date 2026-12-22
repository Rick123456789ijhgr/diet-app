-- 模組三：食藥署食物、品名別名，以及給 Python 唯讀讀取的 ai_* view 與群組角色。
-- 規格見 docs/tasks/m3-product-db.md 第 3 節（第 10 節 2026-12-22 決議）；相對草稿的調整見該任務書 12.4 節。
-- 營養數值只來自人工確認的標示或食藥署原值（根目錄 CLAUDE.md 規則 1）；缺值存 NULL，不是 0。

-- 食藥署「食品營養成分資料庫」：每 100 公克可食部分。
-- 只新增不修改：匯入新版資料時新增列，舊列填 superseded_at（比照 nutrition_facts）。
-- 數值不限小數位數（NUMERIC），保存原值與 mg→g 等單位換算的結果，不在寫入時捨入。
CREATE TABLE foods (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source          TEXT        NOT NULL CHECK (source IN ('fda_tw')),
    source_code     TEXT        NOT NULL CHECK (source_code <> ''),  -- 原資料的整合編號
    source_version  TEXT        NOT NULL CHECK (source_version <> ''), -- 匯入時指定（例如原檔的更新日期）
    name            TEXT        NOT NULL CHECK (name <> ''),         -- 樣品名稱
    name_en         TEXT,                                            -- 樣品英文名稱
    category        TEXT,                                            -- 食品分類
    description     TEXT,                                            -- 內容物描述
    refuse_rate     NUMERIC     CHECK (refuse_rate >= 0 AND refuse_rate <= 100),  -- 廢棄率（%）
    energy_kcal     NUMERIC     CHECK (energy_kcal >= 0),
    protein_g       NUMERIC     CHECK (protein_g >= 0),
    fat_g           NUMERIC     CHECK (fat_g >= 0),
    saturated_fat_g NUMERIC     CHECK (saturated_fat_g >= 0),
    trans_fat_g     NUMERIC     CHECK (trans_fat_g >= 0),
    carbohydrate_g  NUMERIC     CHECK (carbohydrate_g >= 0),
    sugar_g         NUMERIC     CHECK (sugar_g >= 0),
    sodium_mg       NUMERIC     CHECK (sodium_mg >= 0),
    imported_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    superseded_at   TIMESTAMPTZ,                                     -- 被新版取代的時間；NULL 為有效版本
    UNIQUE (source, source_code, source_version)
);
CREATE UNIQUE INDEX foods_current_idx ON foods (source, source_code) WHERE superseded_at IS NULL;

-- 品名別名：指到產品或食物其中之一。normalized 由 Go 的 product.NormalizeAlias 計算。
CREATE TABLE food_aliases (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id  UUID        REFERENCES products(id),
    food_id     UUID        REFERENCES foods(id),
    alias       TEXT        NOT NULL CHECK (alias <> ''),
    normalized  TEXT        NOT NULL CHECK (normalized <> ''),
    source      TEXT        NOT NULL CHECK (source IN ('fda_common_name', 'manual')),
    created_by  UUID        REFERENCES users(id),               -- 匯入的為 NULL
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((product_id IS NULL) <> (food_id IS NULL))
);
CREATE UNIQUE INDEX food_aliases_item_idx ON food_aliases (COALESCE(product_id, food_id), normalized);
CREATE INDEX food_aliases_normalized_idx ON food_aliases (normalized);

-- Go 與 Python 的資料契約（db/CLAUDE.md）：欄位變更就開新版（_v2），並通知 ai 負責人。
-- 欄位對應 Python 的 dietai.domain.food.FoodItem 與 Go 的 product.Item。
-- 產品的每 100 值：有 per_100 標示時用它；否則由 per_serving × 100 ÷ serving_size 換算（不另外捨入）；
-- 都沒有時八項為 NULL、per_100_source 為 NULL。只取目前有效（superseded_at IS NULL）的標示與食物。
CREATE VIEW ai_food_items_v1 AS
SELECT 'product'::text   AS item_kind,
       p.id              AS item_id,
       p.name,
       p.brand,
       NULL::text        AS category,
       p.gtin,
       p.content_unit    AS unit,
       p.serving_size::numeric AS serving_size,
       v.energy_kcal, v.protein_g, v.fat_g, v.saturated_fat_g,
       v.trans_fat_g, v.carbohydrate_g, v.sugar_g, v.sodium_mg,
       v.per_100_source
FROM products p
LEFT JOIN LATERAL (
    SELECT * FROM (
        SELECT 0 AS priority, 'label'::text AS per_100_source,
               n.energy_kcal::numeric     AS energy_kcal,     n.protein_g::numeric      AS protein_g,
               n.fat_g::numeric           AS fat_g,           n.saturated_fat_g::numeric AS saturated_fat_g,
               n.trans_fat_g::numeric     AS trans_fat_g,     n.carbohydrate_g::numeric AS carbohydrate_g,
               n.sugar_g::numeric         AS sugar_g,         n.sodium_mg::numeric      AS sodium_mg
        FROM nutrition_facts n
        WHERE n.product_id = p.id AND n.basis = 'per_100' AND n.superseded_at IS NULL
        UNION ALL
        SELECT 1, 'derived_from_serving',
               n.energy_kcal * 100 / p.serving_size, n.protein_g * 100 / p.serving_size,
               n.fat_g * 100 / p.serving_size, n.saturated_fat_g * 100 / p.serving_size,
               n.trans_fat_g * 100 / p.serving_size, n.carbohydrate_g * 100 / p.serving_size,
               n.sugar_g * 100 / p.serving_size, n.sodium_mg * 100 / p.serving_size
        FROM nutrition_facts n
        WHERE n.product_id = p.id AND n.basis = 'per_serving' AND n.superseded_at IS NULL
          AND p.serving_size IS NOT NULL
    ) candidates
    ORDER BY priority
    LIMIT 1
) v ON true
UNION ALL
SELECT 'food'::text, f.id, f.name, NULL::text, f.category, NULL::text, 'g'::text, NULL::numeric,
       f.energy_kcal, f.protein_g, f.fat_g, f.saturated_fat_g,
       f.trans_fat_g, f.carbohydrate_g, f.sugar_g, f.sodium_mg,
       'fda_tw'::text
FROM foods f
WHERE f.superseded_at IS NULL;

-- 被取代的食物的別名不列出（匯入新版時，別名複製到新列）。
CREATE VIEW ai_food_aliases_v1 AS
SELECT CASE WHEN a.product_id IS NOT NULL THEN 'product' ELSE 'food' END::text AS item_kind,
       COALESCE(a.product_id, a.food_id) AS item_id,
       a.alias,
       a.normalized,
       a.source
FROM food_aliases a
LEFT JOIN foods f ON f.id = a.food_id
WHERE a.food_id IS NULL OR f.superseded_at IS NULL;

-- 群組角色：不能登入，只能讀 ai_* view。view 以擁有者的權限讀取底層資料表，ai_reader 不需要資料表的權限。
-- 角色是整個 PostgreSQL 共用的（其他資料庫可能已建立），所以只在不存在時建立。
-- 登入帳號（.env 的 AI_DB_USER）與密碼不寫在 migration 裡，由部署腳本建立後 GRANT ai_reader（任務書 Phase 2）。
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ai_reader') THEN
        CREATE ROLE ai_reader NOLOGIN;
    END IF;
EXCEPTION
    -- 另一個資料庫同時建立時
    WHEN duplicate_object OR unique_violation THEN NULL;
END
$$;
GRANT USAGE ON SCHEMA public TO ai_reader;
GRANT SELECT ON ai_food_items_v1, ai_food_aliases_v1 TO ai_reader;
