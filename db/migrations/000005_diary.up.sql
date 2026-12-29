-- 模組四：任務擁有者、飲食紀錄（meal_entries、meal_entry_items）與供 Python 唯讀查詢份量偏差的 view。
-- Go 是資料庫唯一寫入者（根目錄 CLAUDE.md 規則 2）；營養數值一律由 Go 依資料庫每 100 含量與
-- 使用者確認克數計算寫入（規則 1），缺值存 NULL，不是 0。
-- 依模組三任務書第 2.2 節，飲食紀錄項目以雙可空外鍵（product_id、food_id）指向品項，
-- 由資料庫保證外鍵參照完整性；未對齊自訂品項時兩者皆為 NULL。

ALTER TABLE jobs
    ADD COLUMN user_id UUID REFERENCES users(id);
CREATE INDEX jobs_user_created_idx ON jobs (user_id, created_at DESC);
CREATE INDEX jobs_status_created_idx ON jobs (status, created_at DESC);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);

CREATE TABLE meal_entries (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id              UUID        NOT NULL REFERENCES users(id),
    eaten_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    meal_type            TEXT        NOT NULL DEFAULT 'unspecified'
                         CHECK (meal_type IN ('breakfast', 'lunch', 'dinner', 'snack', 'unspecified')),
    note                 TEXT,
    job_id               UUID        REFERENCES jobs(id),
    raw_recognition_json JSONB,      -- 保存模組四原始辨識與對齊輸出，供稽核與研究分析
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX meal_entries_eaten_at_idx ON meal_entries (eaten_at DESC);
CREATE INDEX meal_entries_user_eaten_idx ON meal_entries (user_id, eaten_at DESC);
CREATE INDEX meal_entries_job_idx ON meal_entries (job_id) WHERE job_id IS NOT NULL;

-- 一餐中的各道食物項目；同時保存 VLM 估計克數（predicted_grams）與使用者確認克數（confirmed_grams），
-- 供 ai_portion_observations_v1 提供給模組四統計校正器使用。
CREATE TABLE meal_entry_items (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    entry_id         UUID        NOT NULL REFERENCES meal_entries(id) ON DELETE CASCADE,
    sort_order       INT         NOT NULL DEFAULT 0 CHECK (sort_order >= 0),
    product_id       UUID        REFERENCES products(id),
    food_id          UUID        REFERENCES foods(id),
    display_name     TEXT        NOT NULL CHECK (display_name <> ''),
    predicted_grams  NUMERIC     CHECK (predicted_grams > 0),
    confirmed_grams  NUMERIC     NOT NULL CHECK (confirmed_grams > 0),
    energy_kcal      NUMERIC     CHECK (energy_kcal >= 0),
    protein_g        NUMERIC     CHECK (protein_g >= 0),
    fat_g            NUMERIC     CHECK (fat_g >= 0),
    saturated_fat_g  NUMERIC     CHECK (saturated_fat_g >= 0),
    trans_fat_g      NUMERIC     CHECK (trans_fat_g >= 0),
    carbohydrate_g   NUMERIC     CHECK (carbohydrate_g >= 0),
    sugar_g          NUMERIC     CHECK (sugar_g >= 0),
    sodium_mg        NUMERIC     CHECK (sodium_mg >= 0),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (NOT (product_id IS NOT NULL AND food_id IS NOT NULL))
);
CREATE INDEX meal_entry_items_entry_idx ON meal_entry_items (entry_id, sort_order, id);
CREATE INDEX meal_entry_items_product_idx ON meal_entry_items (product_id) WHERE product_id IS NOT NULL;
CREATE INDEX meal_entry_items_food_idx ON meal_entry_items (food_id) WHERE food_id IS NOT NULL;
CREATE INDEX meal_entry_items_portion_obs_idx ON meal_entry_items (created_at DESC)
    WHERE predicted_grams IS NOT NULL AND predicted_grams > 0 AND confirmed_grams > 0;

-- 供 Python 唯讀帳號（ai_reader）讀取歷史份量修正觀測值，用於模組四統計校正（PortionCalibrator）。
CREATE VIEW ai_portion_observations_v1 AS
SELECT CASE
           WHEN i.product_id IS NOT NULL THEN 'product'
           WHEN i.food_id IS NOT NULL THEN 'food'
           ELSE NULL
       END AS item_kind,
       COALESCE(i.product_id, i.food_id) AS item_id,
       f.category,
       i.predicted_grams,
       i.confirmed_grams AS actual_grams,
       i.created_at
FROM meal_entry_items i
LEFT JOIN foods f ON f.id = i.food_id
WHERE i.predicted_grams IS NOT NULL
  AND i.predicted_grams > 0
  AND i.confirmed_grams > 0;

GRANT SELECT ON ai_portion_observations_v1 TO ai_reader;
