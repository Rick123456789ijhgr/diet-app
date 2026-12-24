-- 還原 ai_food_items_v1 為 000003 的 17 欄並移除 foods.data_category。
-- PostgreSQL 的 CREATE OR REPLACE VIEW 不能刪除欄位，因此先 DROP 再重建並重新授權給 ai_reader。
DROP VIEW ai_food_items_v1;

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

GRANT SELECT ON ai_food_items_v1 TO ai_reader;

ALTER TABLE foods DROP COLUMN data_category;
