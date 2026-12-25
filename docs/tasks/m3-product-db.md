# 任務書：模組三「產品資料庫」實作

> 狀態：Phase 0（#152）、Phase 1（#149、#150）、Phase 2（#153）、Phase 3（#157）、Phase 4（#154）、Phase 5（#155、#156）全部完成；第 10 節與 12.5 節已決議
> 對應：`docs/module-map.md` 模組三那行、ADR 0001（Go 唯一寫入者、Python 只讀 view）、`docs/tasks/workbench-react.md` 2.6 節（冷啟動資料表）
> 使用方式：每次只交給 AI 工具一個 Phase；Phase 較大時拆成數個小 PR（依賴前一個的疊在它的分支上）。
> **規劃書 6.1、9.2 不在 repo 中**：本任務書的資料表與冷啟動時一樣先依草稿設計；請提供這兩節，或確認「先依本草稿、差異之後以新的 migration 補上」。

---

## 0. 給 AI 工具的開場指示（每個 Phase 都先貼這段）

1. 先讀 `CLAUDE.md`、`ai/CLAUDE.md`、`api/CLAUDE.md`、`db/CLAUDE.md`、`docs/module-map.md`，以及本 Phase 涉及資料夾的 `CLAUDE.md`；若與本任務書衝突，停下來回報，不要自行取捨。
2. 動手前先列出「要新增或修改的檔案」與「預計的函式簽名」，等我確認後再寫程式。
3. 只做本 Phase 列出的內容；範圍外的需求寫進 PR 描述的「後續事項」。
4. `openapi/`、`proto/`、`db/migrations/` 不得自行修改（規則 3、8）；需要時只在 PR 描述寫出建議內容，由 Rick 決定。
5. 完成後執行 `make test`、`make lint`，全部通過才算完成。

---

## 1. 範圍

**白話說明**：模組三是「有真值的食物清單」。模組四要從這份清單找候選食物、把 LLM 說的數字換成資料庫的數字；模組五要用它算一餐、一天吃了多少。
清單有兩個來源：**包裝產品**（冷啟動上傳、人工確認，已經有了）與**沒有包裝的食物**（食藥署「食品營養成分資料庫」，還沒有）。

### 已經有的（模組二與冷啟動完成的部分）

- 資料表 `products`、`nutrition_facts`、`product_images`（`000002_coldstart`），由冷啟動上傳寫入。
- Go `product.Service.ByGTIN`：以條碼查產品與目前有效的營養標示（APP 的 `GET /products/by-barcode/{code}`）。

### 要做

- **食藥署食品營養成分資料**：資料表、Go 匯入指令。
- **品名別名**：一個產品或食物可以有多個名稱（俗名、簡稱），供模組四以名稱找候選、日後發票品項對應。
- **給 Python 的資料契約**：`ai_*` view、唯讀角色；Python 端的 `FoodCatalog` 介面、記憶體假實作與讀 view 的正式實作。
- **給 Go 其他領域的入口**：`product` 套件以「品項」（產品或食物）查營養值，供 `diary`、`nutrition`、`profile` 使用。
- **開發工作台「產品資料庫」頁面**（應做）：檢視清單、別名與 Python 讀到的內容。

### 不做（本模組範圍外）

- RAG 的比對與排序方法（模組四）：模組三只提供資料與讀取方式。
- 飲食紀錄、個人資料的資料表（`diary`、`profile`，模組四、五各自的任務書）：本任務書只決定它們如何指到一個品項（第 2.2 節）。
- 電子發票解析（模組二 Phase 3，暫緩）與發票品項對應產品：發票解析完成後另開 Phase（第 9 節）。
- 價格、Open Food Facts、向量檢索：第 9 節。
- Flutter APP：`app/` 尚未建立。

---

## 2. 共通設計約定

### 2.1 資料怎麼流動

```
冷啟動上傳（組員確認） ──▶ products / nutrition_facts ─┐
食藥署資料（Go 匯入指令）──▶ foods ─────────────────────┼─▶ ai_food_items_v1 ──唯讀──▶ Python adapters/db ──▶ FoodCatalog（模組四、五）
別名（匯入、工作台）    ──▶ food_aliases ───────────────┘    ai_food_aliases_v1
                                    │
                                    └──▶ Go product.Service（diary、nutrition、profile 經介面呼叫）
```

- **寫入只由 Go**（規則 2）：匯入指令、冷啟動、工作台的別名編輯都在 Go。
- **Python 只讀 `ai_*` view**（`db/CLAUDE.md`）：view 是 Go 與 Python 的資料契約，欄位變更就開新版（`_v2`），舊版保留到 Python 改完為止，並在 PR 中通知 ai 負責人。
- **view 不外露帳號資料**：不含 `created_by`、`confirmed_by` 等使用者欄位。

### 2.2 品項的識別方式

- 一個「品項」是 `(item_kind, item_id)`：`item_kind` 為 `product`（包裝產品，`products.id`）或 `food`（食藥署食物，`foods.id`）。
- 模組四、五的資料表要指到品項時，用**兩個可為空的外鍵加 `CHECK` 恰好一個**（`product_id`、`food_id`），不用單一多型欄位，資料庫才能檢查外鍵。
- 飲食紀錄應同時保存當下算出的營養值（快照），資料庫日後更新不改變過去的紀錄（由模組四、五的任務書決定，這裡只提醒）。

### 2.3 數字規則

- 營養數值只來自資料庫（規則 1）：產品來自人工確認的標示，食物來自食藥署資料原值。
- **缺值是 `NULL`，不是 0**：食藥署資料有些營養素沒有分析值，照實存成 `NULL`；計算時如何呈現「不完整」由模組五決定。
- 數值在 Go 以十進位字串傳遞（沿用 `product.Nutrition`），在 Python 以 `Decimal`；不經浮點數轉換後再存回。
- 只有「每份」標示的產品，每 100 公克（毫升）由 view 以 SQL 換算（`每份值 × 100 ÷ 每份量`，不捨入），並以 `per_100_source` 標明是換算值（第 10 節 M3-D4）。
- 毫升的產品不換算成公克（密度未知）；`unit` 照實給 `g` 或 `ml`，份量單位的處理由模組四決定。

### 2.4 測試資料原則

- 不把食藥署原始檔放進 git（第 10 節 M3-D1）；測試用手寫的小型 CSV（幾列，欄位名稱與正式檔相同）。
- Go 資料庫測試沿用 `pgstore` 的方式（CI 有 Postgres，`TEST_DATABASE_URL`；本機沒有時略過）。
- Python 單元測試用記憶體假實作，不連資料庫；讀 view 的正式實作另有需要 Postgres 的整合測試（標記後在 CI 執行）。
- 別名正規化在 Go 寫入、Python 查詢兩邊都會做，兩邊共用同一份測試向量（JSON），確保結果一致。

---

## 3. Phase 0：規格（由 Rick 主導，AI 只起草）

本 Phase 不寫程式。下列內容是建議，由 Rick 決定採用與否並親自寫入 `db/migrations/`。

### 3.1 migration 草稿：`000003_food_catalog`

```sql
-- 食藥署食品營養成分資料：每 100 公克可食部分。
-- 只新增不修改：匯入新版資料時新增列，舊列填 superseded_at（比照 nutrition_facts）。
CREATE TABLE foods (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source          TEXT        NOT NULL CHECK (source IN ('fda_tw')),
    source_code     TEXT        NOT NULL,              -- 原資料的整合編號
    source_version  TEXT        NOT NULL,              -- 資料版本（例如發布年月），匯入時指定
    name            TEXT        NOT NULL,              -- 樣品名稱
    category        TEXT,                              -- 食品分類
    description     TEXT,                              -- 內容物描述
    energy_kcal     NUMERIC(10,2) CHECK (energy_kcal >= 0),       -- NULL＝原資料沒有分析值，不是 0
    protein_g       NUMERIC(10,2) CHECK (protein_g >= 0),
    fat_g           NUMERIC(10,2) CHECK (fat_g >= 0),
    saturated_fat_g NUMERIC(10,2) CHECK (saturated_fat_g >= 0),
    trans_fat_g     NUMERIC(10,2) CHECK (trans_fat_g >= 0),
    carbohydrate_g  NUMERIC(10,2) CHECK (carbohydrate_g >= 0),
    sugar_g         NUMERIC(10,2) CHECK (sugar_g >= 0),
    sodium_mg       NUMERIC(10,2) CHECK (sodium_mg >= 0),
    imported_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    superseded_at   TIMESTAMPTZ,
    UNIQUE (source, source_code, source_version)
);
CREATE UNIQUE INDEX foods_current_idx ON foods (source, source_code) WHERE superseded_at IS NULL;

-- 品名別名：指到產品或食物其中之一。
CREATE TABLE food_aliases (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id  UUID        REFERENCES products(id),
    food_id     UUID        REFERENCES foods(id),
    alias       TEXT        NOT NULL,                  -- 原樣
    normalized  TEXT        NOT NULL,                  -- 第 10 節 M3-D6 的規則，由 Go 計算
    source      TEXT        NOT NULL CHECK (source IN ('fda_common_name', 'manual')),
    created_by  UUID        REFERENCES users(id),      -- 匯入的為 NULL
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((product_id IS NULL) <> (food_id IS NULL))
);
CREATE UNIQUE INDEX food_aliases_item_idx
    ON food_aliases (COALESCE(product_id, food_id), normalized);
CREATE INDEX food_aliases_normalized_idx ON food_aliases (normalized);
```

### 3.2 view 草稿（Python 的資料契約）

| view | 一列是 | 欄位 |
| --- | --- | --- |
| `ai_food_items_v1` | 一個目前有效的品項 | `item_kind`、`item_id`、`name`、`brand`（食物為 NULL）、`category`（產品為 NULL）、`gtin`（食物為 NULL）、`unit`（`g`／`ml`；食物一律 `g`）、`serving_size`、八項營養素（每 100 公克／毫升，可為 NULL）、`per_100_source`（`label`／`derived_from_serving`／`fda_tw`／NULL＝產品沒有可用的標示） |
| `ai_food_aliases_v1` | 一個別名 | `item_kind`、`item_id`、`alias`、`normalized`、`source` |

- 產品的八項營養素：有 `per_100` 標示時用它；只有 `per_serving` 且有 `serving_size` 時以 SQL 換算；都沒有時為 NULL。只取 `superseded_at IS NULL` 的標示。
- 食物只取 `superseded_at IS NULL` 的列。
- 產品的品名、品牌不另存成別名：view 的 `name`、`brand` 已經提供，Python 自行納入比對。

### 3.3 唯讀角色

```sql
-- 群組角色：不能登入，只有 ai_* view 的讀取權限。登入帳號與密碼不寫在 migration 裡。
CREATE ROLE ai_reader NOLOGIN;
GRANT USAGE ON SCHEMA public TO ai_reader;
GRANT SELECT ON ai_food_items_v1, ai_food_aliases_v1 TO ai_reader;
```

- 登入帳號 `diet_ai_readonly`（`.env.example` 的 `AI_DB_USER`）由部署腳本建立並 `GRANT ai_reader`，密碼取自環境變數。`deploy/docker-compose.yml` 第 54 行「角色與 view 尚未由 migration 建立」的註解在此時更新。
- view 以擁有者的權限讀取底層資料表，`ai_reader` 不需要也不應該有資料表的權限。
- down migration：撤銷授權、刪除 view、資料表，最後刪除 `ai_reader`（角色是整個 Postgres 共用的，刪除前要先撤銷所有授權）。

### 3.4 OpenAPI、proto

本模組的 Phase 1–4 **不需要**改 `openapi/openapi.yaml` 或 `proto/`。Phase 5（工作台頁面）的 `workbench.yaml` 變更比照模組二 Phase 5，由 Rick 同意後才改。

---

## 4. Phase 1：資料契約的程式介面與假實作（Python＋Go，必做，**不需要 migration，可立刻開工**）

**目的**：讓模組四、五的組員**現在**就能照介面寫程式，用假資料測試；Phase 2 之後換成正式實作，呼叫端不用改。

**Python（`ai/src/dietai/`）：**

- `domain/food.py`：
  - `FoodItem`（Pydantic，frozen）：`kind`（`product`／`food`）、`id`、`name`、`brand`、`category`、`gtin`、`unit`、`serving_size`、`per_100`（八項，`Decimal | None`）、`per_100_source`、`aliases`（`tuple[str, ...]`）。欄位與第 3.2 節 view 一一對應。
  - `FoodCatalog`（`typing.Protocol`）：`items() -> Sequence[FoodItem]`（全部目前有效的品項）、`get(kind, id) -> FoodItem | None`。
  - `normalize_alias(text) -> str`：第 10 節 M3-D6 的正規化規則。
- `adapters/db/memory.py`：`InMemoryCatalog`，可由 JSON 檔載入；附一份**手寫的示範資料**（約 20 筆，含產品、食物、缺值、`ml` 產品、只有每份標示的產品），供模組四、五的測試與開發使用。
- `adapters/__init__.py` 轉出 `FoodCatalog`（比照 `OcrEngine`）。

**Go（`api/internal/product/`）：**

- `ItemRef{Kind, ID}`、`Item`（同上欄位，數值為十進位字串）。
- `Service.Item(ctx, ref) (Item, error)`：供 `diary`、`nutrition`、`profile` 取得一個品項的每 100 營養值；找不到回傳 `ErrNotFound`。
- `Repository` 介面加上對應方法；本 Phase 只有測試用的假實作，正式實作在 Phase 2。

**共用：** 別名正規化的測試向量（JSON，放在兩邊都能讀的位置，不放 `db/`），Go 與 Python 的測試都讀它。

**驗收：** 假實作通過介面測試；示範資料涵蓋上述各種情況；Go 與 Python 對同一份測試向量的正規化結果相同。

---

## 5. Phase 2：資料表與 Go 正式實作（Go，必做）

**前提：** Phase 0 的 migration 已由 Rick 合併、`make gen` 完成。

- `pgstore` 實作 `product.Repository` 的 `Item`：產品沿用 `ByGTIN` 的查詢方式，食物查 `foods`；每 100 換算與 view 的規則一致（測試中比對 Go 結果與 view 的結果）。
- 別名寫入：`product.Service.AddAlias(ctx, ref, alias, by)`，以 `normalize_alias` 的 Go 版計算 `normalized`；同一品項重複時回傳有代碼的錯誤（`ALIAS_EXISTS`）。
- `deploy/` 的唯讀帳號建立腳本（第 3.3 節）。

**驗收：** 只有每份標示的產品換算正確；`ml` 產品不換算成公克；被取代的標示、被取代的食物不出現；`diet_ai_readonly` 讀得到 view、讀不到 `products`、`users`（以 Postgres 測試驗證權限）。

---

## 6. Phase 3：食藥署資料匯入（Go，必做）

**檔案：** `api/cmd/fdaimport/`（只負責解析參數與組裝）、`api/internal/product/fda/`（解析，純函式）。

```bash
go run ./cmd/fdaimport --file <下載的檔案> --version <資料版本>
```

- 先把資料來源、版本、下載網址、授權條款與欄位對照寫進 `fda/doc.go`；**欄位名稱以實際檔案為準**，匯入前逐欄確認（尤其熱量有無多種計算方式、糖與反式脂肪的欄位名稱）。
- 解析與寫入分開：`fda.Parse(r io.Reader) ([]Food, []Warning, error)` 不碰資料庫，以表格驅動測試。
- 空白、`-`、「未檢出」等非數值照第 10 節 M3-D3 的規則轉成 `NULL` 或 0，**每一種寫法都列在 `doc.go`**，未列出的寫法回傳警告並存成 `NULL`，不猜。
- 俗名欄位拆成多個別名（`source = 'fda_common_name'`）。
- 同一版本重跑不重複寫入；匯入新版本時，舊版的列填 `superseded_at`，別名複製到新列。
- 記錄匯入檔的 SHA-256 與筆數，輸出摘要（新增、取代、警告數）。

**驗收：** 小型測試 CSV 涵蓋各種缺值寫法、多個俗名、重跑、版本更新；匯入後 `ai_food_items_v1` 查得到，`NULL` 沒有被當成 0。

---

## 7. Phase 4：Python 讀取 view 的正式實作（Python，必做）

**前提：** Phase 2 已合併（view 與唯讀角色存在）。

- `adapters/db/catalog.py`：`PostgresCatalog`（psycopg，已在 `ai/pyproject.toml` 的 `server` extra），只查 `ai_food_items_v1`、`ai_food_aliases_v1`，組成 `FoodItem`。
- 連線字串取自 `DATABASE_URL`（docker-compose 已設定為唯讀帳號）。
- 何時重新讀取（啟動時整批載入、定期更新）由模組四決定；本 Phase 只提供一次讀取全部的方法。
- 整合測試：建立 view 後比對 `PostgresCatalog` 與 `InMemoryCatalog` 對同一份資料的結果；需要 Postgres，以 marker 標記並在 CI 執行。

**驗收：** 以唯讀帳號連線可讀；數值為 `Decimal`、`NULL` 為 `None`；欄位與 Phase 1 的 `FoodItem` 完全一致。

---

## 8. Phase 5：工作台「產品資料庫」頁面（應做）

- 依名稱或別名搜尋品項，顯示來源、每 100 營養值、缺值、`per_100_source`、別名。
- 新增別名（`manual`，需登入，比照冷啟動）。
- 顯示「Python 讀到的內容」：經 gRPC 由 Python 回傳 `FoodCatalog.get` 的結果，確認兩邊一致。
- `workbench.yaml`／`workbench.proto` 的變更比照 Phase 0，由 Rick 同意後才改。

---

## 9. 後續事項（本任務書不做，各自另開）

- **發票品項對應產品**：模組二 Phase 3（電子發票解析）完成後。需要發票儲存的資料表與品名比對規則；別名表在這裡會用到。
- **價格**：由發票取得，需要新的資料表。
- **Open Food Facts（暫不使用，2026-12-24 決議）**：若未來啟用，需要 `products.source` 新增來源與 migration；數值只當候選，不寫入 `nutrition_facts`（模組二任務書 9.1 節）。
- **向量檢索**：`000001` 已啟用 `vector`。第一版的品項數量可在記憶體中以文字比對；比對效果不夠時再開 migration 加向量欄位（向量由 Python 以現成模型計算、經 gRPC 回傳，由 Go 寫入；規則 2、5）。
- **使用者修正回流成別名**：APP 上線、`diary` 完成後，使用者把 LLM 的辨識結果改成某個品項時，是否自動加入別名（需要審核機制）。
- **營養計算的數值型別與「修正熱量」提醒**：`internal/nutrition` 目前用 `float64`，`product` 用十進位字串；兩者的轉換點與捨入規則由模組五決定。此外，食藥署食物的 `energy_kcal` 採用 **「修正熱量」**（已扣除膳食纖維並以較低係數計算），高纖食物的熱量會略低於傳統 `蛋白質×4＋脂肪×9＋碳水×4` 公式；模組五計算熱量時應直接採用資料庫的 `energy_kcal`，不要以 4/9/4 反推覆蓋或將差距視為錯誤。

---

## 10. 待決定事項（2026-12-22 已決議：全部依「建議」欄，Hsu0930）

「其他選項」欄保留作為紀錄，不採用。M3-D1 只決定了處理方式；採用哪一版資料、從哪裡下載尚未確定（第 12.2 節）。

| # | 問題 | 建議 | 其他選項 |
| --- | --- | --- | --- |
| M3-D1 | 食藥署資料的版本、來源、要不要放進 git | 原始檔不進 git；匯入指令讀本機檔，資料庫記錄版本，匯入摘要記錄 SHA-256；下載網址與版本寫在 `fda/doc.go` | 原始檔放進 git（可重現，但檔案大、授權須確認） |
| M3-D2 | 沒有包裝的食物與產品放同一張表嗎 | 分開兩張表（欄位、缺值、來源都不同），由 view 合併；其他資料表以兩個可為空的外鍵指到品項（第 2.2 節） | 合併成一張 `food_items` 主表，`products`、`foods` 掛在下面（要改 `products`） |
| M3-D3 | 食藥署的缺值與「未檢出」 | 沒有分析值存 `NULL`；「未檢出」等明確表示含量極低的寫法存 0；每一種寫法列表由人確認 | 一律存 `NULL` |
| M3-D4 | 只有每份標示的產品的每 100 值 | view 以 SQL 換算、不捨入，附 `per_100_source`；捨入只在顯示時做 | view 只給原始標示，由使用端換算（Go、Python 各寫一次，容易不一致） |
| M3-D5 | 唯讀帳號怎麼建立 | migration 建 `ai_reader`（不能登入）並授權；登入帳號與密碼由部署腳本建立 | migration 直接建登入帳號（密碼會進 git，不建議） |
| M3-D6 | 別名正規化規則 | Unicode NFKC（全形轉半形）、英文轉小寫、去除所有空白；不做簡繁轉換、不刪標點以外的字 | 另外去除標點；簡繁轉換（需要新套件與對照表） |
| M3-D7 | 規劃書 6.1、9.2 | 先依本草稿實作，差異之後以新的 migration 補上（冷啟動時的做法） | 提供這兩節後再開工 |

---

## 11. 模組四、五現在就能開始的部分

不必等模組三：

- **模組四**：VLM 的結構化輸出（Pydantic 模型、提示、快取鍵）、`adapters/llm`、自我一致性。候選檢索與數值替換在 Phase 1 合併後即可用 `InMemoryCatalog` 開發。
- **模組五**：BMR、TDEE、DRIs 的計算與需求比對（Go `profile`、Python `analytics`）、缺口偵測與建議規則；營養計算可先用 `InMemoryCatalog` 或 Go 的假 `Repository`（注意食藥署食物的 `energy_kcal` 採「修正熱量」，高纖食物會略低於 4/9/4 推算值，屬正常現象）。
- **兩者都需要**：各自的資料表（飲食紀錄、個人資料）要另寫任務書與 migration，指到品項的方式照第 2.2 節。

---

## 12. 開工後的決議紀錄

開工後遇到的衝突或未定義處，依 Phase 記在本節之下（比照模組二任務書第 10 節）。

### 12.1 Phase 1（2026-12-22，Hsu0930 同意；#149、#150）

- 拆成兩個 PR：Python 的資料契約與假實作（#149）→ Go 的品項查詢與假實作（#150，疊在 #149 上）。
- Go 新增獨立的 `ItemRepository` 介面與 `ItemService`，沒有加到既有的 `product.Repository`：加進去的話 `pgstore` 必須立刻實作，但 `foods` 資料表要到 Phase 2 才有。Phase 2 由 `pgstore` 實作 `ItemRepository`。
- Go 的缺值以空字串表示（沿用 `Product.NetContent` 的慣例），Python 以 `None` 表示。
- 別名正規化（M3-D6）的細節：只把 A–Z 轉小寫；刪除的空白明列為 Unicode Zs 加上 `\t \n \v \f \r` U+0085 U+2028 U+2029。不用各語言內建的「空白」與「小寫」，因為 Python 與 Go 的定義不同。
- 跨服務共用的測試向量放在根目錄 `testdata/`（不放 `db/`，因為該資料夾只能由人修改）。
- 示範資料只有一份（`ai/src/dietai/adapters/db/sample_catalog.json`，20 筆虛構資料）；Go 的 `LoadMemoryItems` 讀同一份，測試確認兩邊驗證規則一致。

### 12.2 暫緩事項（2026-12-22，Hsu0930）

- **電子發票**：模組二 Phase 3 與本任務書第 9 節的「發票品項對應產品」、「價格」維持暫停。
- **Open Food Facts**：暫不使用（2026-12-24 決議，模組二與模組三任務書同步標註）。
- **食藥署資料**：已於 2026-12-24 決議並完成 Phase 3（#157，見 12.5、12.9 節）。

### 12.3 Phase 0 的 migration 怎麼建（2026-12-22，Hsu0930：採 A，由 AI 起草、Rick 審核）

食藥署資料未確定，但 `foods` 的欄位（編號、版本、品名、分類、八項營養素）與採用哪一版無關；各版欄位名稱的差異由匯入指令處理。

| 做法 | 內容 | 之後 |
| --- | --- | --- |
| **A（建議）** 照第 3 節完整建立 | `000003` 一次建立 `foods`、`food_aliases`、兩個 view、`ai_reader`；`foods` 先是空的 | Phase 2、4 可馬上做，Python 讀到的是冷啟動的真實產品；資料確定後只做 Phase 3 |
| B 先不建 `foods` | `000003` 只建別名（只能指到產品）、view（只有產品）、`ai_reader`；`000004` 再加 `foods` 並改 view | 兩支 migration，第二支要改 `food_aliases` 的限制與 view |

migration 須由人主導（`db/CLAUDE.md`）：由 Hsu0930 指示 AI 起草 `000003_food_catalog`，Rick 審核後合併（比照第二輪審查的 B3、C5）。

### 12.4 migration `000003` 相對第 3 節草稿的調整（待 Rick 審核）

依 12.5 節實際資料的內容調整：

- **`foods` 的營養素改為不限小數位數的 `NUMERIC`**（草稿為 `NUMERIC(10,2)`）：食藥署的反式脂肪單位是 mg，換算成 g 需要 3 位以上小數，`NUMERIC(10,2)` 會把 15 mg 存成 0.02 g。
- **`foods` 新增 `name_en`（樣品英文名稱）、`refuse_rate`（廢棄率，%）**，兩者皆可為空：原資料有這兩欄。英文名稱可供模組四比對 VLM 的英文輸出；廢棄率可把「一根香蕉（含皮）」換算成可食重量。`ai_food_items_v1` **暫不加入**，契約維持第 3.2 節；模組四需要時在 view 最後加欄位（`CREATE OR REPLACE VIEW` 允許）或開 `_v2`。
- 文字欄位加上「不可為空字串」的 `CHECK`。
- **`ai_reader` 只在不存在時建立**：角色是整個 PostgreSQL 共用的，同一台伺服器的其他資料庫（例如 pgstore 測試為每個測試建立的資料庫）可能已建立。down 刪除角色時，若其他資料庫仍有授權則保留。
- 每份換算每 100 用 PostgreSQL 的 `NUMERIC` 除法：結果至少保留 16 位有效數字，循環小數（例如 ÷ 3）會在該處截斷；其餘不另外捨入。
- 測試：`api/internal/pgstore/food_catalog_test.go` 驗證 view 的換算與來源、缺值為 NULL、被取代的標示與食物不列出、別名限制、`ai_reader` 只能讀 view，以及 down 後可再套用 up（CI 的 Postgres 執行）。

### 12.5 食藥署資料（2026-12-22 查得，待確認採用）

| 項目 | 內容 |
| --- | --- |
| 資料集 | 政府資料開放平臺 [食品營養成分資料集（8543）](https://data.gov.tw/dataset/8543)，衛生福利部食品藥物管理署提供，每 3 個月更新 |
| 下載 | `https://data.fda.gov.tw/data/opendata/export/20/csv`（另有 `/json`、`/xml`）；下載得到 ZIP（3.1 MB），內含 `20_2.csv`（66 MB，UTF-8 含 BOM） |
| 授權 | 政府資料開放授權條款第 1 版 |
| 版本 | 原資料沒有版本號；2026-12-22 下載的檔案日期為 2026-10-05，ZIP 的 SHA-256 為 `9aeb0cdbefad3f82be9b4089f044c8d0bc087a6b7453ba96832d126ff6ea3aa1`。建議以檔案日期作為 `source_version` |
| 格式 | 長表：一列是「一個食物 × 一個分析項」，共 230,152 列、2,213 個食物、18 個食品分類、104 個分析項。欄位：食品分類、資料類別、整合編號、樣品名稱、俗名、樣品英文名稱、內容物描述、廢棄率、分析項分類、分析項、含量單位、每100克含量、樣本數、標準差、每單位含量、每單位重、每單位重含量 |

**八項營養素的對應**（每 100 公克）：

| 欄位 | 分析項 | 原單位 | 缺值的食物數 |
| --- | --- | --- | --- |
| `energy_kcal` | 熱量 **或** 修正熱量（待決定） | kcal | 0 |
| `protein_g` | 粗蛋白 | g | 30 |
| `fat_g` | 粗脂肪 | g | 50 |
| `saturated_fat_g` | 飽和脂肪 | g | 457 |
| `trans_fat_g` | 反式脂肪 | **mg（匯入時 ÷ 1000）** | 1,775 |
| `carbohydrate_g` | 總碳水化合物 | g | 0 |
| `sugar_g` | 糖質總量 | g | 1,001 |
| `sodium_mg` | 鈉 | mg | 51 |

- **缺值只有一種寫法：空白**（數值前後有空格，要先去除）。沒有「未檢出」等寫法，M3-D3 的處理很單純：空白存 `NULL`。
- 有俗名的食物 1,323 個（以「,」分隔），有英文名稱的 1,772 個，有廢棄率的 1,058 個。

**Phase 3 開工前決議（2026-12-24，Hsu0930）：**

1. **熱量欄位**：採用 **「修正熱量」**（扣除膳食纖維後以較低係數計算，更貼近人體實際吸收）。
2. **「樣品平均值」**：**一起匯入**（與「樣品基本資料」一併納入 `foods`，作為照片無法分辨細分品種時的通用代表）。
3. **資料來源**：確認採用食藥署 8543 資料集（參考版 2026-10-05），原始檔不進 git（M3-D1）。

### 12.6 Phase 2（2026-12-23）

- 別名寫入 `AddAlias` 放在 `product.ItemService` 與 `product.ItemRepository`（與 `Item` 同一個介面，避免多餘的建構子參數）；`MemoryItems` 同步實作供單元測試。
- 錯誤代碼採 `product.CodedError`（`ErrAliasExists`＝`ALIAS_EXISTS`、`ErrInvalidAlias`＝`INVALID_ALIAS`），可同時以 `errors.Is` 與 `errors.As` 處理。
- `pgstore` 的 `DB.Items()` 實作 `ItemRepository`：產品的每 100 換算在 SQL 以 `NUMERIC` 計算（與 `ai_food_items_v1` 規則一致），別名查詢以 `COALESCE(product_id, food_id)` 命中 `food_aliases_item_idx`，並於整合測試中逐欄與兩個 `ai_*` view 比對。
- 唯讀登入帳號由 `deploy/init-ai-reader.sh` 呼叫 `deploy/init-ai-reader.sql` 建立（接進 `deploy/docker-compose.yml` 的 `init-ai-reader` 服務與 `make db-up`）；`pgstore` 測試直接執行同一份 SQL 並實際以唯讀帳號連線驗證權限。

### 12.7 Phase 4（2026-12-23）

- `ai/pyproject.toml` 新增鎖定版本的 `db = ["psycopg[binary]==3.3.10"]` extra（`server` 改引用 `dietai[grpc,db]`），未安裝 `psycopg` 時仍可匯入 `InMemoryCatalog`。
- `PostgresCatalog`（`ai/src/dietai/adapters/db/catalog.py`）連線一律設為 `read_only = True` 與 `REPEATABLE READ`，確保品項與別名讀自同一快照；SQL `NUMERIC` 除法尾端多餘的 `0` 經 `clean_decimal` 整理（不產生科學記號，遇到 `float`／`NaN`／`Infinity` 拒絕）。
- CI 的 `ai` job 新增 `pgvector/pgvector:pg16` 服務容器與 `TEST_DATABASE_URL`（並在 `db/**`、`deploy/init-ai-reader.sql` 變更時觸發），整合測試將 `InMemoryCatalog.sample()` 的 20 筆資料（含每份原始值與被取代的舊資料）寫入真實資料表後，以 `deploy/init-ai-reader.sql` 建立的唯讀帳號驗證與 `InMemoryCatalog` 結果一致。

### 12.8 Phase 5（2026-12-23；規格 #155、實作 #156）

- 規格獨立為 PR #155（`proto/dietai/v1/workbench.proto` 新增 `WorkbenchService.GetCatalogItem`，`openapi/workbench.yaml` 新增 4 條須登入的 `/workbench/v1/catalog/*` 路由），數值一律以十進位字串傳遞、缺值省略。
- Python 端由 `catalog_from_env` 依 `DATABASE_URL` 建立 `PostgresCatalog`（未設定或無 `psycopg` 時不阻擋服務啟動，只有 `GetCatalogItem` 回 `DB_UNAVAILABLE`）；`workbench/scripts/dev.mjs` 只把唯讀帳號 `AI_DB_USER` 推導給 Python，不回退到寫入帳號 `POSTGRES_USER`。
- Go 端 `product.ItemService.Search`／`pgstore` 依品名、品牌、分類、條碼與正規化別名搜尋（逃脫 LIKE 萬用字元），`workbench` 轉接 4 條路由與 Python 對照；前端於「模組三 → 食物清單」（`/m3/catalog`）提供搜尋、詳情、新增別名與 Go／Python 並排比對。

### 12.9 Phase 3（2026-12-24；#157）

- `api/internal/product/fda/` 提供純解析 `Parse(io.Reader)` 與檔案入口 `ParseFile`（支援 `.csv` 與食藥署下載的 `.zip`，並計算原始檔 SHA-256）；資料來源、授權、欄位與非數值寫法規則記錄於 `fda/doc.go`。
- 依 12.5 節決議採「修正熱量」、保留「樣品平均值」；「反式脂肪」由 `mg` 以純字串十進位換算成 `g`（`÷ 1000`，不經 `float64`、不捨入）；明確缺值存 `NULL`、「未檢出／微量」存 `0`、未列寫法記錄 `Warning` 並存 `NULL`。
- `pgstore.DB.ImportFDAFoods` 以單一交易寫入 `foods` 與 `food_aliases`（`source = 'fda_common_name'`）：同版重跑冪等略過、新版先將舊列填 `superseded_at` 再把舊列別名（含 `manual` 別名與 `created_by`）複製到新列、拒絕重複匯入已被取代的舊版，並於 CI 的 Postgres 16 驗證。
- `api/cmd/fdaimport` 提供 `--file`、`--version` 與 `--dry-run`，輸出檔案 SHA-256 與匯入摘要。

### 12.10 設計審查補強 1–6（2026-12-24，Rick 同意）

- **版本格式與防倒退（第 1、2 點）**：`fda.ValidateVersion` 強制 `--version` 為合法 `YYYY-MM-DD` 日期；`pgstore.DB.ImportFDAFoods` 於交易開頭檢查現有有效食藥署最高版本，拒絕任何較舊版本寫入。
- **資料類別與開放欄位（第 3、6 點）**：新增 migration `000004_food_catalog_fields`，為 `foods` 新增 `data_category`（`sample_basic`／`sample_average`），並以 `CREATE OR REPLACE VIEW` 在 `ai_food_items_v1` 尾端開放 `name_en`、`refuse_rate`、`data_category`；Go `product.Item`、Python `FoodItem`／`PostgresCatalog`、gRPC `CatalogItem` 與工作台頁面同步支援並核對一致性。
- **新版下架未出現食物（第 4 點）**：`fda.ImportOptions.RetireMissing` 與 `cmd/fdaimport --retire-missing` 可將未出現在完整新版檔案中的較舊有效食物標記 `superseded_at`（空清單拒絕啟用）。
- **手動別名刪除（第 5 點）**：`openapi/workbench.yaml` 新增 `DELETE /workbench/v1/catalog/items/{kind}/{item_id}/aliases?alias=...` 並在 `CatalogItem` 提供 `manual_aliases`；僅允許刪除 `source = 'manual'` 的手動別名，食藥署匯入俗名回 `409 ALIAS_NOT_MANUAL`，工作台僅於手動別名顯示刪除按鈕。
- **後續小補強（2026-12-25）**：`fdaimport` 摘要補印資料類別分布與八大營養素缺值筆數（供 `--dry-run` 驗證真實 66 MB 檔案與修正熱量缺值）；`pgstore` 搜尋品名／英文名／品牌／分類補上 NFKC 去空白小寫比對；`ImportFDAFoods`（`FOR UPDATE`）與 `AddAlias`（`FOR SHARE`）補上資料列鎖定防止併發漏複製；第 9、11 節補記「修正熱量與 4/9/4 差距」提醒給模組五。

---

## 13. 完成定義（每個 Phase 都適用）

- [ ] 新增的公開函式都有型別標註與 docstring。
- [ ] 單元測試涵蓋正常、缺漏與失敗情況；不依賴網路或真實的食藥署檔案；需要 Postgres 的測試在 CI 執行。
- [ ] lint、型別檢查、測試全部通過；CI 綠燈。
- [ ] 新依賴鎖定版本。
- [ ] `docs/module-map.md` 模組三那行更新為實際的套件與函式。
- [ ] view 欄位有變更時，PR 描述註明並通知 ai 負責人（`db/CLAUDE.md`）。
- [ ] PR 描述列出：完成項目、後續事項，以及需要 Rick 決定的規格變更。
