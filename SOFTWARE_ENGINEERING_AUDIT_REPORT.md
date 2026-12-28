# 飲食紀錄系統（diet-app）軟體工程品質與 Clean Code 全面稽核報告

- **稽核階段**：Phase 1（Audit Only — 唯讀檢查與分析，未修改任何專案原始碼、規格、資料庫結構、套件或 Git 歷史）
- **稽核基準提交**：`cc29c0d`（`main` 分支，合併 PR #164 後之乾淨工作樹）
- **稽核日期**：2026-12-28
- **稽核角色**：Senior Software Engineer / Software Architect / Clean Code Reviewer / Software QA Engineer / Application Security Reviewer
- **稽核方法**：靜態程式碼全量審閱（`api/`、`ai/`、`workbench/`、`app/`、`db/`、`openapi/`、`proto/`、`research/`、`deploy/`、`scripts/`、`docs/`）＋ 實際執行各服務測試、型別檢查、Lint、格式化與套件安全掃描取得實測證據。

---

## 1. Executive Summary（執行摘要）

### 專案整體品質評估

`diet-app` 是一個工程紀律顯著高於一般專題或早期產品水準的多服務 Monorepo 專案。團隊已建立明確的跨服務契約（OpenAPI 3.1 ＋ Protobuf/gRPC）、八條「不可違反的規則」、ADR 架構決策紀錄，並完成過兩輪系統化的內部 Code Review（第一輪 M1、第二輪 M2，PR #112–#147）。核心領域的關注點分離、確定性營養數值計算（避免浮點數與 LLM 幻覺數值寫入）、資料庫唯讀隔離（`ai_reader` ＋ `ai_*` views）與研究測試集鎖定（Rule 7）皆有紮實實作與自動化測試護欄。

然而，在以**現代軟體工程團隊與長期產品化標準**全面檢視後，專案目前存在 **0 項 Critical、13 項 High、16 項 Medium、10 項 Low、4 項 Info** 問題，主要集中在四個領域：

1. **安全性與縱深防禦缺口**：Go 認證模組存在全域登入鎖定 DoS 風險；Workbench JSON 1 MB 上限可透過 `Content-Type: multipart/` 繞過至 32 MB；冷啟動前處理將原始內部錯誤寫入 DB 並回傳（違反 `api/CLAUDE.md`）；`dev.mjs` 在特定環境下會把寫入權限 `DATABASE_URL` 洩漏給 Python（違反規則 2）；Python `undo_renames` 未限制路徑邊界；Flutter Release 建置暴露明文 HTTP 端點切換與 debug 簽署。
2. **系統可靠性與併發缺陷**：Python `progress_events` 清理失敗時會永久死鎖；`PaddleEngine` 暫存日誌無限累積且非 JSON 輸出會造成協定失步；Flutter `ColdStartPage`／`BarcodeScannerPage`／`BarcodeLookupNotifier` 存在未捕獲例外凍結畫面、`clamp()` 負上限閃退與競態覆寫；React Workbench `parseDoc` 原型鍵查找會造成 `localStorage` 永久當機迴圈且全站缺少 `ErrorBoundary`。
3. **跨環境測試相容性與依賴漏洞**：Workbench 前端測試在 Node.js 24 下因 `jsdom`/`undici` `AbortSignal` 不相容導致 **125 / 267 項測試失敗**，且未設定 `engines.node`；`npm audit` 檢出 **19 項已知漏洞**（含生產依賴 `react-router` High 1 項，以及 `vite`/`cross-spawn`/`tinypool` 等開發依賴 Critical 4 項）；Python 缺乏 lockfile 且 `ai/Dockerfile` 漏裝 OCR 依賴導致預設 `ParseLabel` 在容器內必定失效。
4. **資料庫效能與程式碼維護債**：`ImportFDAFoods` 迴圈內存在無索引全表掃描（O(N×M)）；`itemRepo.Search` 因 `COUNT(*) OVER()` 在 `LIMIT` 前評估關聯子查詢；`LockedOcr(CachedOcr)` 裝飾器順序倒置阻斷快取命中併發；多個前端與 Python 模組超過 600–1,400 行。

### 整體分數

- **綜合評分：78.3 / 100（尚可偏良好）**
- 評分依據：12 個稽核面向之等權平均（940 / 12），詳細分數與依據見 [第 5 節 Score Summary](#5-score-summary評分總表)。

### 主要優點

1. **極強的架構契約與規則護欄**：OpenAPI／Protobuf 規格先行，CI 內建 `buf breaking`、Redocly lint 與 `make gen` 防手改產生碼漂移；八條核心工程規則在程式碼與測試中均有具體落實。
2. **純淨的核心領域層**：Go 的 `nutrition`（100% 測試覆蓋率）、`barcode`（97.7%）、`product`（92.6%）、`coldstart`（89.0%）與 Python 的 `domain`/`preprocess`/`label_parsing` 均嚴格維持依賴朝內，AST 掃描確認零反向依賴。
3. **高水準的基礎安全設計**：Argon2id（64 MiB）＋ 定時防列舉（`dummyHash`）＋ SHA-256 Session Token ＋ HttpOnly Cookie ＋ DNS Rebinding Host 白名單 ＋ Cross-Site Origin/Sec-Fetch-Site 防護 ＋ 影像解碼炸彈（100 MP）標頭檢查。
4. **高密度靜態分析與文件紀律**：`go vet`、`gofmt`、`ruff`、`mypy --strict`、`eslint`、`prettier`、`tsc --noEmit`、`flutter analyze`、`dart format`（`pub get` 後）與 `buf lint` 全部零錯誤通過；ADR 0001–0005 與兩輪 Code Review 紀錄清楚可追溯。

### 主要問題（摘要）

- Go 認證全域鎖定 DoS（H-01）、Workbench JSON 32 MB 繞過（H-02）、冷啟動內部錯誤外洩（H-03）。
- `dev.mjs` 洩漏寫入型 `DATABASE_URL` 至 Python（H-04）、Python `undo_renames` 跨目錄改名（H-05）。
- Python `best_flow._judge` 多條碼誤判為正確（H-06）、`background.py` 死鎖（H-07）、`PaddleEngine` 日誌洩漏與協定失步（H-08）。
- React Workbench `parseDoc` 原型查詢永久當機＋無 `ErrorBoundary`（H-09）、Node 24 測試全面失敗與 `npm audit` 19 項漏洞（H-10）。
- Flutter `ColdStartPage`／`BarcodeLookupNotifier` 凍結與競態（H-11）、`BarcodeScannerPage` `clamp()` 閃退（H-12）、Release 明文 HTTP 與 debug 簽署（H-13）。

### 是否適合持續開發與維護？

**是（有條件適合）。** 本專案已具備非常好的架構骨架、契約治理與開發文化，完全適合繼續開發核心功能（模組四、模組五與 Flutter App）。但建議在擴張功能或對外試營運前，先執行 [第 8 節 Phase 1](#phase-1critical--high-問題優先修正) 修復上述 13 項 High 問題與依賴漏洞，以避免技術債與資安／穩定性風險隨功能增加而放大。

---

## 2. Project Overview（專案概覽）

### 實際使用技術棧（經原始碼與組態檔驗證）

| 服務 / 模組 | 路徑 | 語言與執行環境 | 核心框架與關鍵依賴 | 實際成熟度 |
| --- | --- | --- | --- | --- |
| **Go 主伺服器** | `api/` | Go 1.26 (`go.mod`)，本機實測 Go 1.27.0 | `net/http` (`ServeMux`)、`oapi-codegen/runtime`、`pgx/v5`、`minio-go/v7`、`grpc`/`protobuf`、`x/crypto` (Argon2id)、`log/slog` | 高（認證、冷啟動、條碼、食藥署匯入、品項查詢、工作台 BFF 已實作；`diary`/`invoice`/`job`/`profile` 仍為空骨架） |
| **Python AI 外掛服務** | `ai/` | Python >=3.11（實測 3.12.10） | `pydantic`、`numpy`、`opencv-python-headless`、`zxing-cpp`、`pyzbar`、`pytesseract`、`paddleocr`（獨立 `.venv-paddle` 子行程）、`grpcio`、`psycopg` | 高（模組一前處理、模組二標示讀取、模組三唯讀目錄、評測框架與工作台 RPC 已實作；`recognition`/`analytics` 為空骨架） |
| **開發工作台前端** | `workbench/` | TypeScript 5.9、Node.js 22 (CI) | React 19.3、Vite 7.3.7、React Router 7.18.4、TanStack Query 5.104.2、Radix UI 1.8.1、Tailwind CSS 4.3.3、`openapi-fetch`、Vitest + MSW + Playwright | 高（單張檢視、多張掃描/批次、E1/自適應/找最佳流程、冷啟動審核、產品資料庫、架構圖編輯器、批次命名） |
| **Flutter 行動端** | `app/` | Dart ^3.11（lock 為 >=3.13 / Flutter 3.50.3） | `flutter_riverpod` 3.3.2、`http` 1.7.0、`mobile_scanner` 7.5.1、`material_ui` 1.14.0（`any`） | 初期 MVP（條碼查詢與相機掃描已串接真實 API；冷啟動/飲食紀錄/總覽/個人設定為 UI 骨架＋假資料；僅含 Android 專案，尚無 iOS） |
| **資料庫與物件儲存** | `db/`、`deploy/` | PostgreSQL 16 (`pgvector/pgvector:pg16`)、RustFS 1.0.0（S3 相容，取代 MinIO） | `golang-migrate`（4 組 up/down migration）、`ai_reader` 唯讀角色＋`ai_*` views | 穩定（`jobs`、`users`、`sessions`、`products`、`nutrition_facts`、`product_submissions`、`product_images`、`foods`、`food_aliases`） |
| **研究實驗** | `research/` | Python（唯讀匯入 `dietai`） | E1 條碼消融、E2 營養標示 OCR、E3 發票 QR 腳本與設定檔（原始影像由 DVC 管理，不入 Git） | 良好（嚴格共用 `ai/` 套件，零邏輯複製） |
| **API 契約與產生碼** | `openapi/`、`proto/` | OpenAPI 3.1.0、Protobuf 3 (`buf` 1.73.0) | `openapi.yaml` (APP)、`workbench.yaml` (工作台)、`preprocess.proto`、`label.proto`、`workbench.proto`、`health.proto` | 嚴謹（CI 強制檢查產生碼一致性） |

### 專案結構總覽（Git 追蹤共 593 檔）

- `ai/`（155 檔）：`src/dietai/{domain,preprocess,label_parsing,recognition,analytics,adapters,server,devtools,evaluation,synthetic,v1}` ＋ `tests/`
- `workbench/`（146 檔）：`src/{api,components,hooks,lib,pages,test}`、`e2e/`、`scripts/`
- `api/`（111 檔）：`cmd/{server,wbuser,fdaimport}`、`internal/{appapi,auth,barcode,coldstart,nutrition,pgstore,platform,product,webui,workbench,diary,invoice,job,profile}`、`gen/`
- `research/`（69 檔）：`experiments/{e1_barcode,e2_label,e3_invoice_qr}/`
- `app/`（54 檔）：`lib/{core,features/{scan,diary,insights,profile}}`、`test/`、`android/`
- `docs/`（18 檔）、`db/`（9 檔）、`proto/`（6 檔）、`deploy/`（3 檔）、`.github/`（3 檔）、`openapi/`（2 檔）、`scripts/`（2 檔）、`testdata/`（2 檔）

---

## 3. Architecture Review（架構審查）

### 目前實際架構與資料流

本專案採用**契約驅動的 Monorepo 三服務架構**（ADR 0001、ADR 0003）：
- **前端雙軌**：Flutter APP 透過 `/products/...`、`/healthz`（`openapi/openapi.yaml`）存取 Go；React 開發工作台透過 `/workbench/v1/*`（`openapi/workbench.yaml`，於編譯後由 Go `embed` 靜態提供）存取 Go，絕不直連 Python。
- **Go 單一寫入中心**：負責所有 HTTP API、認證／Session、冷啟動流程、條碼正規化、食藥署匯入與資料庫寫入；所有影像處理與 OCR 一律經由 `internal/platform/aiclient` 以 gRPC 委派 Python。
- **Python 計算與唯讀服務**：提供 `PreprocessService`、`LabelService`（正式）與 `WorkbenchService`（僅在 `WORKBENCH_DEV_TOOLS=1` 註冊）；對資料庫僅能以 `ai_reader` 群組角色讀取 `ai_food_items_v1`／`ai_food_aliases_v1` view。

```mermaid
flowchart LR
    APP["Flutter APP (app/)"] -->|"REST (openapi.yaml)"| GO["Go 主伺服器 (api/)"]
    WB["React 工作台 (workbench/)"] -->|"REST + SSE (workbench.yaml)"| GO
    GO -->|"gRPC (Preprocess / Label / Workbench)"| AI["Python AI 服務 (ai/)"]
    GO -->|"Read / Write (pgx)"| PG[("PostgreSQL 16 + pgvector")]
    GO -->|"Put / Get 照片"| S3[("RustFS / MinIO S3")]
    AI -->|"Read-Only (ai_reader -> ai_* views)"| PG
    AI -->|"Subprocess stdio JSON"| PADDLE["PaddleOCR (.venv-paddle)"]
    RES["研究腳本 (research/)"] -->|"Python import"| AI
```

### 模組責任與依賴關係分析

- **Go 內部依賴方向（良好）**：`internal/nutrition`、`barcode`、`product`、`auth`、`coldstart` 均不依賴 `pgstore`、`net/http` 或 `grpc`；資料存取透過 Repository 介面反轉注入（DIP）。唯一例外是 `internal/workbench/preprocessor.go` 作為正式冷啟動流程的 gRPC 轉接器卻放在 `workbench` 套件中，造成 `cmd/server` 將正式流程綁定於工作台套件。
- **Python 內部依賴方向（優秀）**：自動化 AST 掃描確認 `domain/`、`preprocess/`、`label_parsing/`、`recognition/`、`analytics/` 零匯入 `adapters/`、`server/`、`devtools/`、`grpc` 或 `psycopg`；`research/` 亦零直接匯入 OpenCV／OCR／解碼器套件。
- **Flutter 內部依賴方向（待修正）**：Feature-first 目錄規劃清晰，但 `diary`/`insights`/`profile`/`coldstart` 的 `presentation/` 頁面直接 `import '../data/fake_*_repository.dart'`，且 `ProfilePage` 跨 feature 匯入 `scan_providers.dart`，尚未貫徹 DIP。
- **循環依賴檢查**：經靜態檢視，Go（編譯器強制禁止）、Python、TypeScript 與 Dart 各服務內部均**未發現循環依賴**。

### 架構優點

1. **清晰的單一資料所有權**：Go 獨佔資料庫寫入權，並於 PostgreSQL 層以 `ai_reader` 角色強制隔離 Python 權限，從根本避免雙寫不一致。
2. **無過度抽象**：不使用無謂的 DI 框架、ORM 或多餘的中介層；Go 使用精簡的介面＋手寫 `pgx`，Python 使用 frozen dataclass＋`Protocol`，React 使用 TanStack Query＋原生 SVG 圖表。
3. **跨語言規格一致**：透過 `testdata/food_alias_normalize.json` 讓 Go 與 Python 共用相同的別名正規化測試案例，降低跨語言規則漂移風險。

### 架構缺陷

1. **開發工具與正式路徑的邊界偶有滲漏**：`dev.mjs` 可能將寫入權限 `DATABASE_URL` 傳給 Python（違反規則 2）；`api/internal/workbench/preprocessor.go` 將開發期錯誤格式化邏輯帶入正式冷啟動路徑；Python `server/__main__.py` 未阻止非 loopback 位址啟用 `WORKBENCH_DEV_TOOLS=1`。
2. **`FreeJson` 契約黑洞**：工作台 API 中有 7 個檔案、14 處因規格採用 `FreeJson` 而以 `as unknown as` 雙重強制轉型，削弱了規格先行帶來的端到端型別安全。
3. **跨環境執行期邊界未鎖定**：前端未鎖定 Node 版本（Node 24 測試大面積失敗），Python 缺 lockfile，Docker 映像與本機開發環境的 OCR 依賴嚴重脫節。

---

## 4. Detailed Audit Results（12 面向詳細稽核結果）

### 1. 專案結構與架構設計（Project Structure & Architecture）— **86 / 100（部分符合）**

- **優點**：Monorepo 目錄依業務領域切分清晰；Go 與 Python 均落實依賴朝內原則，無循環依賴；規格（`openapi/`、`proto/`、`db/`）獨立於服務之外便於跨團隊審查。
- **缺點與依據**：
  - Flutter `presentation/` 直接匯入 `data/fake_*_repository.dart`（`coldstart_page.dart:4`、`diary_page.dart:4`、`insights_page.dart:4`、`profile_page.dart:6`），且 `ProfilePage` 跨模組匯入 `scan_providers.dart:5`。
  - Go 正式冷啟動所需的 `Preprocessor` 位於 `api/internal/workbench/preprocessor.go`，混置於工作台套件中。
  - 尚存在未實作之佔位目錄（Go `diary`/`invoice`/`job`/`profile`、Python `recognition`/`analytics`）與未註冊的 `proto/dietai/v1/health.proto`（`InfoService`）。
  - 根目錄 `Makefile` 的 `make test` 與 `make lint` 未納入 `app/`，與 `CLAUDE.md`「全部測試／全部 lint」不一致。

### 2. Clean Code 與程式碼品質 — **80 / 100（部分符合）**

- **優點**：Go、Python、TypeScript、Dart 的靜態檢查與格式化均維持零警告（`go vet`、`gofmt`、`ruff`、`mypy --strict`、`eslint`、`prettier`、`tsc`、`flutter analyze`、`dart format`）；核心函式命名直觀，註解多解釋「為何如此設計（Why）」而非重複程式行為。
- **缺點與依據**：
  - **過長檔案與函式**：`ai/src/dietai/preprocess/config.py`（1,431 行）、`workbench/src/pages/multi/SweepMode.tsx`（1,130 行）、`ai/src/dietai/evaluation/barcode.py`（926 行）、`workbench/src/pages/arch/Inspector.tsx`（771 行）、`ResultStep.tsx`（745 行）、`E1Results.tsx`（712 行）、`app/lib/features/scan/presentation/scan_page.dart`（608 行）、`coldstart_page.dart`（584 行）；Python 有 13 支函式超過 80 行（最長 `preprocess_label` 133 行）。
  - **重複程式碼（DRY）**：Python `_ms_since` 重複 4 次、`_by_level` 重複 3 次、`_natural_key` 重複 2 次；Go `decimalGreaterThan100`/`greaterThan100`、`deref`、`uuidPattern`（大小寫不一致）多處重複；Workbench `pct()` 重複 7 次、`LadderConfig` 欄位切分重複 3 次；Flutter 示範橫幅重複 3 次、8 項營養素定義重複 2 次。
  - **死碼／未使用物件**：Flutter `ColdStartPage` 宣告並釋放 `_servingsPerPackageController` 與 `_netContentController`（`coldstart_page.dart:23-24,58-59,178-179`），卻未綁定任何輸入框，永遠送出空字串；Go `catalog_handler.go:51,74,88,105` 的 `h.catalog == nil` 分支在正式組裝下為不可達程式碼；Python `devtools/{label_eval,ladder_eval,quality_alarm}.py` 使用中文字典鍵再由 `sweep.py` 轉英文，偏離 `CLAUDE.md` 識別字規範。

### 3. SOLID 與物件導向設計 — **83 / 100（部分符合）**

- **SRP**：大多數 Go 領域與 Python 模組職責單一；但 `SweepMode.tsx`（1,130 行、13 個 `useState` 混雜三種掃描模式與 UI）、`ColdStartPage`（584 行同時處理表單狀態、驗證、預填邏輯與 UI）與 `preprocess/config.py` 違反 SRP。
- **OCP**：Python 條碼階梯（`LadderConfig.rungs`）、設定 schema 自動產生表單（`param()` → `ParamForm`）與 Flutter `sealed class BarcodeLookupResult` 皆展現良好開放封閉設計。
- **LSP**：`InMemoryCatalog` 與 `PostgresCatalog`、`MemoryItems` 與 `pgstore.itemRepo` 行為一致；惟 `TesseractEngine.__init__` 突變全域 `pytesseract.pytesseract.tesseract_cmd`，破壞實例獨立性。
- **ISP**：Go 介面精簡（如 `barcode.ProductFinder` 單一方法、`auth.Store` 6 個方法），無肥胖介面。
- **DIP**：Go 與 Python 核心層嚴格遵守 DIP；但 Flutter 頁面直接依賴具體 `Fake*Repository` 檔，且 Python `LockedOcr(CachedOcr(raw, cache))` 裝飾器組裝順序顛倒，破壞並發設計原意。

### 4. 資料庫設計與資料管理 — **82 / 100（部分符合）**

- **已符合項目**：
  - 4 組 `golang-migrate`（`000001`–`000004`）均含完整 `.up.sql`/`.down.sql`，欄位命名採一致 `snake_case`，PK/FK、`CHECK` 約束與 partial unique index（`WHERE superseded_at IS NULL`）設計嚴謹。
  - 採用不可變歷史版本（`nutrition_facts`、`foods` 以 `superseded_at` 取代覆寫），並由 `ai_food_items_v1`/`ai_food_aliases_v1` ＋ `ai_reader` 角色在資料庫層強制唯讀契約。
  - 冷啟動與食藥署匯入在 Go 端具交易鎖定（`FOR UPDATE`、`FOR SHARE`、savepoint 衝突處理）與實測併發整合測試。
- **部分符合 / 不符合項目**：
  - **效能缺陷**：`pgstore/fda_import.go:162-168` 複製別名時未加 `COALESCE(product_id, food_id) = $2`，導致迴圈內對 `food_aliases` 做 O(N×M) 全表掃描；`pgstore/items.go:163-218` 在 `COUNT(*) OVER()` 視窗函式下對所有符合列執行兩次關聯子查詢後才 `LIMIT`，且 `ILIKE '%...%'` 與執行期 `regexp_replace` 無法利用 B-tree 索引。
  - **併發缺口**：`pgstore/items.go:310-342` `DeleteAlias` 未在交易中對 `foods` 上 `FOR SHARE` 鎖，與 `ImportFDAFoods` 同時執行時會刪到舊版列而新版仍保留別名。
  - **缺失 FK 索引**：`sessions(user_id)`、`food_aliases(food_id)`、`food_aliases(product_id)`、`product_submissions(product_id)`、`product_submissions(created_by)` 均無索引。
  - **備份與復原（無法確認）**：程式碼與 `deploy/` 中無資料庫定期備份（`pg_dump`/WAL 歸檔）、S3 物件備份或還原演練腳本／文件，標記為**無法確認（線上運維階段尚未建立）**。
  - **規則漂移**：`000003` 註解要求 view 變更開 `_v2`，`000004` 改以 `CREATE OR REPLACE VIEW` 於 `ai_food_items_v1` 尾端追加欄位（相容但與註解矛盾）。

### 5. API 與前後端溝通 — **81 / 100（部分符合）**

- **已符合項目**：REST 端點命名語意一致（`/products/by-barcode/{code}`、`/workbench/v1/...`）；HTTP Method 與 Status Code（200/201/400/401/403/404/409/412/413/422/428/429/500/501/503）語意準確；統一錯誤格式 `{"code","message","field"}`；gRPC 透過 `google.rpc.ErrorInfo` 傳遞 `reason`/`field`；CI 檢查 OpenAPI（Redocly）、Proto（`buf breaking`）與 `make gen` 一致性。
- **部分符合 / 不符合項目**：
  - `DATABASE_URL` 未設定時，`Logout`、`/coldstart/*` 與 `/catalog/*` 先呼叫 `currentUser(ctx)` 回傳 `401` 而非規格要求的 `503 DB_UNAVAILABLE`（`auth_handler.go:64`、`catalog_handler.go:48`、`coldstart_handler.go:48`）；`openapi/workbench.yaml` 的 `/auth/logout` 也漏列 `503`。
  - `appapi` 5xx 錯誤未依 `api/CLAUDE.md` 附上 `request_id`（`appapi/handler.go:195-201`）；缺少 `/readyz` 就緒探針。
  - `oapi-codegen` 不自動驗證 OpenAPI 的 `minimum`/`maximum`/`enum`，部分 Go handler 直接將未驗證參數轉發 Python 或靜默 clamp `limit`。
  - Workbench 前端有 14 處 `FreeJson` 回應採 `as unknown as` 雙重強制轉型且無執行期驗證。
  - Flutter `ColdStartPage` 表單驗證規則（允許 `serving_size=0`、無上界、無 GTIN 格式檢查、未要求雙基準與三張照）與 Go `coldstart/validate.go` 不一致；`parseProductJson` 允許空字串與非法 `content_unit`；`app/CLAUDE.md` 要求發票 QR 保留 raw bytes，與 `openapi/openapi.yaml` 目前 `string` 欄位待對齊。

### 6. 錯誤處理與系統可靠性 — **71 / 100（部分符合）**

- **已確認缺陷**：
  - Python `devtools/background.py:42-56`：`discard()` 若拋出例外將跳過 `events.put`，造成消費者執行緒永久死鎖。
  - Python `adapters/ocr/paddle.py:138`：`json.loads(line)` 失敗未呼叫 `_discard()`，導致子行程標準輸出永久錯位；`_log` 暫存檔無限成長且 `_tail()` 一次讀全檔入記憶體。
  - Flutter `ColdStartPage`（`coldstart_page.dart:89-103,166-198`）兩處 `await` 無 `try/catch/finally`，例外發生時載入按鈕永久凍結。
  - Flutter `BarcodeScannerPage`（`barcode_scanner_page.dart:95-99,82,89,112`）在窄視窗下 `clamp(0.0, 負值)` 必然拋出 `ArgumentError` 閃退；相機控制 `Future` 直接綁定 `VoidCallback` 造成未捕獲非同步例外。
  - Flutter `BarcodeLookupNotifier`（`scan_providers.dart:28-46`）缺乏請求序號防護、`ref.mounted` 檢查與 `try/catch`，快速連續查詢或清除會產生競態覆寫與 Riverpod 3 disposal 錯誤。
  - React Workbench `lib/arch/model.ts:581,585` 原型屬性查找使異常 JSON 寫入 `localStorage` 後陷入永久當機迴圈；全站缺少 React `ErrorBoundary` 與 Router `errorElement`；`flowPresets.loadStored()` 未驗證 `edits` 內容。
  - Go `coldstart/service.go:170-232`：同檔併發上傳時，若一筆成功、另一筆進交易失敗，`defer deleteObject` 會誤刪資料庫已指向的正式 MinIO 影像，且 `deleteObject` 無 timeout。
  - Go `httpmw/httpmw.go:56-84`：`Recover` 記錄 panic 時未印出 stack trace，且於回應已開始寫入（如 SSE）後仍呼叫 `WriteHeader(500)` 污染串流；`statusRecorder` 會覆蓋首次狀態碼。
  - Python `adapters/ocr/cache.py:64`：快取 JSON 損毀未捕獲例外，導致該影像永久回傳 `INTERNAL`；`evaluation/best_flow.py:194-202` 寫入固定 `.csv.tmp` 且無鎖，併發更新真值會互蓋或於 Windows 噴錯。
  - Go `workbench/stream.go:296-312`：SSE 中途錯誤未寫入錯誤日誌且未防範 `data` 內含換行字元。

### 7. 安全性（Security）— **72 / 100（部分符合）**

#### 已確認安全漏洞 / 高風險缺陷

1. **Go 認證全域鎖定 DoS（已確認）**（`api/internal/auth/auth.go:99-116,198-218`）：未登入攻擊者以 4 個並行請求佔滿 `hashSlots` 後，快速送出 50,000 個不同合法格式假帳號並立即斷線（取消等待仍計入失敗），可在數秒內塞滿 `maxTrackedUsernames`，鎖死所有未在 map 內的合法組員長達 15 分鐘，且無 IP 層限流。
2. **Go Workbench JSON 1 MB 上限可繞過至 32 MB（已確認）**（`api/internal/workbench/handler.go:142-178`）：`limitBody` 僅憑 `Content-Type: multipart/` 放寬上限至 32 MB，而 `oapi-codegen` 解碼 JSON 時不檢查 `Content-Type`，未登入者可對 `POST /workbench/v1/auth/login` 送出 `Content-Type: multipart/form-data` 搭配 32 MB JSON 本文繞過限制。
3. **正式冷啟動路徑外洩內部錯誤原文並寫入 DB（已確認）**（`api/internal/workbench/preprocessor.go:58,70,81,93`）：將 gRPC/網路/Python 原始錯誤串接進 `out.Error`、存入 `product_submissions.preprocess` 並以 HTTP 200 回傳，完全繞過 `publicError()`，違反 `api/CLAUDE.md`。
4. **`dev.mjs` 洩漏寫入權限 `DATABASE_URL` 至 Python（已確認）**（`workbench/scripts/dev.mjs:156,204`、`devEnv.mjs:33-46`）：父 Shell 若已設定寫入型 `DATABASE_URL` 而未設 `AI_DATABASE_URL`/`AI_DB_USER`，`{ ...process.env, ...p.env }` 會直接繼承寫入連線給 Python，違反規則 2。
5. **Python `undo_renames` 任意路徑改名與開發模式無 loopback 防護（已確認）**（`ai/src/dietai/devtools/rename_log.py:55-68`、`server/__main__.py:144-149`）：竄改目標目錄內 `_rename_log.csv` 可在還原時搬移主機任意檔案（僅檢查非 `splits/test`，未檢查是否位於目標資料夾內）；且 `server/__main__.py` 未禁止 `AI_GRPC_LISTEN=0.0.0.0` 時開啟無驗證的 `WORKBENCH_DEV_TOOLS=1`。
6. **Python `synthetic/variants.py` `item.split` 路徑穿越（已確認）**（`ai/src/dietai/synthetic/variants.py:224-232`）：manifest `split` 欄位未消毒，`../../` 可將輸出 PNG 寫出 `out_dir/splits/` 之外。
7. **Flutter Release 暴露執行期 HTTP 端點切換與 debug 簽署（已確認）**（`app/lib/core/api/api_config.dart:5-26`、`profile_page.dart:132-182`、`android/app/build.gradle.kts:34-38`）：Release 建置仍允許使用者切換任意 `http://` 端點且預設值為明文 `http://10.0.2.2:8080`，Android debug manifest 全域開啟 `usesCleartextTraffic="true"`，Release buildType 使用 debug keystore。
8. **第三方前端套件已知漏洞（已確認）**：`npm audit` 檢出 19 項漏洞（詳見第 12 面向）。

#### 潛在風險與安全強化項目

- **缺少 HTTP 安全標頭**：Go 所有端點（含直接回傳使用者上傳照片的 `GET .../images/{kind}` 與 `GetArtifact`）均未設定 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy` 與 `CSP`。
- **容器與部署強化**：`api/Dockerfile` 與 `ai/Dockerfile` 皆以 `root` 執行；`deploy/init-ai-reader.sql:15` 的 `ALTER ROLE` 未重申 `NOSUPERUSER NOCREATEDB NOCREATEROLE`；`init-ai-reader.sh:21` 以命令列參數傳遞密碼（執行當下可見於行程表）；Go ↔ Python gRPC 目前固定使用 `insecure.NewCredentials()`（未提供跨主機部署時的 TLS 選項）。
- **`crossSite` 忽略 Scheme 且無條件信任 `X-Forwarded-Host`**（`api/internal/workbench/crosssite.go:29-37`）。
- **個人資料保護評估（部分無法確認）**：目前資料庫尚未建置正式飲食紀錄、使用者體重／健康目標與第三方個資表；組員帳號密碼雜湊（Argon2id）與 Session 雜湊（SHA-256）已符合基本安全要求，但正式上線前的傳輸加密（TLS/HSTS）、資料保留與刪除政策尚未定案（無法確認）。
- **已驗證無異常項目**：零 SQL Injection（全參數化查詢＋`escapeLike`＋`%I`/`%L`）；零 XSS（React 零 `dangerouslySetInnerHTML`/`innerHTML`/`eval`）；零 Python 不安全反序列化（無 `pickle`/`yaml.load`/`shell=True`）；Git 歷史掃描零外洩 API 金鑰或私鑰。

### 8. 測試與品質保證（Testing & QA）— **76 / 100（部分符合）**

#### 實際執行測試與靜態分析結果（本次稽核實測）

| 服務 | 實測指令 | 實測結果 | 實測覆蓋率 / 說明 |
| --- | --- | --- | --- |
| **Go (`api/`)** | `go vet ./...` / `gofmt -l .` | **PASS**（exit 0） | 0 錯誤，全部檔案已格式化 |
| **Go (`api/`)** | `go test -cover ./...` | **PASS**（exit 0） | 核心領域實測：`nutrition` **100.0%**、`barcode` **97.7%**、`appapi` **93.2%**、`httpmw` **93.1%**、`product` **92.6%**、`coldstart` **89.0%**、`auth` **86.8%**、`workbench` **85.8%**、`fda` **84.3%**、`aiclient` **78.3%**、`cmd/fdaimport` **77.0%**、`webui` **71.4%**、`cmd/server` **3.9%**、`cmd/wbuser` **0.0%**（無測試）；`pgstore` 與 `objstore` 在本機無 `TEST_DATABASE_URL`/`TEST_MINIO_ENDPOINT` 下略過（0.0%，CI 有起 Postgres＋RustFS 執行） |
| **Python (`ai/` + `research/`)** | `ruff check` / `ruff format --check` / `mypy` | **PASS**（exit 0） | 156 檔格式無誤、`mypy --strict` 92 檔零錯誤 |
| **Python (`ai/`)** | `pytest -m "not slow" -q` | **PASS**（exit 0） | 實測共收集 638 支測試函式（含 9 支 `slow`、1 支 `postgres` 整合測試於無 DB 時 skip；因環境未安裝 `pytest-cov`，**Python 覆蓋率：無法確認**） |
| **Workbench (`workbench/`)** | `npm run lint` / `npm run typecheck` | **PASS**（exit 0） | ESLint、Prettier、TypeScript 全數通過 |
| **Workbench (`workbench/`)** | `npm test`（本機 Node `v24.20.0`） | **FAIL**（exit 1） | **11/20 測試檔失敗、125/267 測試失敗、123 項 Unhandled Rejection**（根因：Node 24 `undici` 與 `jsdom@26.1.0` `AbortSignal` 跨 realm 不相容）；另 `components.test.tsx` 產生 10+ 則 React `act(...)` 警告；未設定覆蓋率報告（**Workbench 覆蓋率：無法確認**） |
| **Flutter (`app/`)** | `flutter analyze` / `dart format` / `flutter test` | **PASS**（exit 0） | `flutter analyze` 0 問題；`pub get` 後 `dart format` 28 檔 0 變更；**19/19 測試全數通過**（未跑 `--coverage` 以免產生未追蹤檔，**Flutter 覆蓋率：無法確認**） |
| **Proto (`proto/`)** | `buf lint proto` | **PASS**（exit 0） | 0 錯誤 |

- **主要 QA 缺口**：
  - 本機 Node 24 下工作台測試完全無法執行，且 `package.json` 缺少 `engines.node`。
  - 缺少各服務的最低覆蓋率門檻與自動化覆蓋率報表（Python 未裝 `pytest-cov`，Workbench 未設定 `v8` coverage）。
  - `workbench/CLAUDE.md` 規定每頁須有 Playwright E2E 冒煙測試，但 `/m3/catalog` 與 `/m1/results/adaptive` 均缺 E2E 測試；本機亦未實際執行 `test:e2e`（需同時啟動真實後端服務，**E2E 實測結果：無法確認**）。
  - Go `cmd/wbuser` 無單元測試；Migration `000001` 與 `000002` 的 `.down.sql` 未納入測試；Flutter `BarcodeScannerPage`、`BarcodeLookupNotifier` 與 `ApiClient` 錯誤邊界皆缺測試。

### 9. Git 與版本控制 — **78 / 100（部分符合）**

- **已符合項目**：共 426 次提交，全面遵循 Conventional Commits（含繁體中文說明與 scope）；`.gitignore` 涵蓋 `.env`、`*.pem`、`.venv`、`research/data/`、合成資料與快取；經 `git log --all` 與 `git grep` 掃描，歷史紀錄中**未發現 `.env`、私鑰或硬編碼 API 金鑰外洩**。
- **不符合 / 改善項目**：
  - **意外提交測試產物**：`ai/_photos_a.png/clean_0.png`（27,179 bytes）於 commit `1df46d10` 意外納入 Git 追蹤，專案中無任何引用。
  - **本機分支囤積**：共 49 個本機分支，其中 **47 個已合併進 `main` 卻未清理**，另有 1 個未合併舊分支 `docs/m2-task-draft`。
  - **`.github/CODEOWNERS` 未啟用**：仍使用 `@member-a`～`@member-d` 佔位帳號，無法真正觸發跨服務審查指派。

### 10. 效能與資源管理 — **75 / 100（部分符合）**

*(註：本次 Phase 1 未進行線上負載壓測，下列均標註為「靜態分析確認之結構性瓶頸／風險」，實際延遲與吞吐數據屬「無法確認」。)*

- **已於程式碼確認之結構性效能／資源問題（靜態分析）**：
  1. **快取併發阻塞**：`ai/src/dietai/server/__main__.py:97` 將 `LockedOcr` 包在 `CachedOcr` 之外，導致已快取影像仍須排隊等待正在執行的 30 秒 PaddleOCR 推論，直接抵銷 `OCR_EXECUTOR(max_workers=2)` 的設計目的。
  2. **DB 查詢效能瓶頸**：`ImportFDAFoods` 迴圈對 `food_aliases` 執行無索引全表掃描（O(N×M)）；`itemRepo.Search` 在 `LIMIT` 前計算所有符合列的兩次關聯子查詢且 `ILIKE '%...%'` 無 trigram 索引。
  3. **DB 連線池與逾時缺口**：Python `PostgresCatalog` 每次查詢皆新建 `psycopg.connect(dsn)`，無連線池、無 `connect_timeout` 與 `statement_timeout`；Go `pgxpool.New` 未顯式設定連線池上限與閒置生命週期；`pgstore/auth.go:53-57` 每次登入都觸發 `DELETE FROM sessions WHERE expires_at <= now()`。
  4. **記憶體與磁碟無上限風險**：`PaddleEngine._log` 暫存檔永不截斷且 `_tail()` 整檔讀入記憶體；`FileCache` 無容量上限或 LRU 淘汰；`objstore.MinIO.Get`（`io.ReadAll`）與 `fda.parseZipFile` 無位元組讀取上限；`LadderConfig.locate_gap`/`FoodConfig`/`synthetic/scenes.py` 缺少上界檢查；`rpc.stream` 使用無界 `asyncio.Queue` 與無上限執行緒；`TestSplitHashes.check()` 每次上傳持鎖全量 `os.walk`。
  5. **前端冗餘請求與重繪**：`AppShell.tsx:127` 每 15 秒重複拉取完整 `config-schemas` 作為健康檢查；`ArchEditorPage.tsx:442` 隱藏的 `<StaticDiagram>` 在每次拖曳影格都會重新運算 `layoutEdges()`；`ResultsPage` 內隱藏的 `KeepAlive` 分頁未以 `active` 節流查詢；`BestFlow` `useUploads()` 的 `Map` 永不清理解除項目；`useStream` 未清除 `setTimeout`；Flutter `IndexedStack` 會於啟動時一次建構四個分頁（日後接真實 API 時將同時觸發 4 個請求）。

### 11. 文件與開發規範 — **88 / 100（部分符合）**

- **優點**：文件品質為本專案一大亮點。根目錄 `CLAUDE.md`、6 份子服務 `CLAUDE.md`、`ONBOARDING.md`、`docs/README.md`、`docs/module-map.md`、`docs/adr/0001`–`0005`、任務書與兩輪 Code Review 紀錄均極為詳盡且高度貼近實際實作；`.env.example` 與 PR Template 完整。
- **缺點與文件漂移**：
  - `api/CLAUDE.md:25` 與 `Makefile:95` 仍提及 `sqlc`，實際程式碼完全採手寫 `pgx`。
  - `db/migrations/000003` 註解「欄位變更就開新版 `_v2`」與 `000004` 就地 `CREATE OR REPLACE VIEW` 不一致。
  - 缺少正式環境部署架構、HTTPS／反向代理組態、備份還原與監控告警（Observability）操作文件（ADR 0003 已註記待補，目前仍缺）。
  - `app/README.md` 仍為 `flutter create` 預設範本；`workbench/src/pages/HomePage.tsx:77` 仍寫死 `"模組一"`。
  - `ONBOARDING.md` 與 `README.md` 提到 `make test`/`make lint` 為全部測試與檢查，未說明目前未涵蓋 `app/`。

### 12. 套件與依賴管理 — **68 / 100（部分符合）**

- **Go (`api/go.mod`) — 優良**：僅 9 個直接依賴，全數實際使用，零重複／冗餘，具備 `go.sum` 完整鎖定；唯一瑕疵是模組名稱仍為佔位符 `github.com/your-org/diet-app/api`（`go.mod:1`），且本機未安裝 `govulncheck`（Go CVE 掃描結果：**無法確認**）。
- **Workbench (`workbench/package.json` & `package-lock.json`) — 不足**：
  - 優點：所有版本號採精確鎖定（無 `^`/`~`），零未使用執行期套件。
  - **嚴重缺口**：`npm audit` 實測檢出 **19 項已知漏洞（4 Critical、4 High、11 Moderate）**：
    - 生產依賴（`npm audit --omit=dev`）：`react-router@7.18.4` — **High**（GHSA-2rq8-3rm6-2w8f、GHSA-qhgm-jj2j-75wj，需升至 `7.18.8`）。
    - 開發依賴：**Critical** 包含 `vite@7.3.7`（GHSA-p4f5-76q4-ffq7，需升至 `7.3.8`）、`cross-spawn` 7.0.0–7.1.0（Windows 命令注入）、`tinypool` <=2.1.1（`vitest@3.2.7` 相依）；**High** 包含 `parse5`（`jsdom` 相依）、`ws`；**Moderate** 包含 `@vitest/mocker`、`minimatch`、`semver`。
  - 缺少 `"engines": { "node": "22.x" }` 導致 Node 24 環境測試全毀。
- **Python (`ai/pyproject.toml`) — 不足**：
  - **無 lockfile**（無 `uv.lock`/`poetry.lock`/`requirements.lock`），`numpy`/`pydantic`/`litellm`/`pandas`/`scipy`/`pulp`/`grpcio`/`protobuf`/`pgvector`/`minio` 均未鎖死精確版本。
  - `ai/Dockerfile:8` 僅安裝 `.[vision,llm,analytics,server]`，缺少 `ocr`（`pytesseract`）、`tesseract-ocr`、`libzbar0` 與 `.venv-paddle`，容器內預設 `ParseLabel` 必失敗。
  - 本機環境未安裝 `pip-audit`（Python CVE 掃描結果：**無法確認**）。
- **Flutter (`app/pubspec.yaml` & `pubspec.lock`) — 不足**：
  - `pubspec.yaml:40` 使用 `material_ui: any`（未鎖版本範圍）。
  - `pubspec.yaml:22` `sdk: ^3.11.0` 與 `pubspec.lock:606-607`（`dart: >=3.13.0`、`flutter: >=3.47.0`）不一致，且 CI 未鎖定 Flutter 版本。
  - `cupertino_icons: ^1.0.8` 未於任何程式使用。
- **容器映像 (`deploy/docker-compose.yml`)**：`migrate/migrate` 未鎖版本 tag（隱含 `:latest`）。

---

## 5. Score Summary（評分總表）

| # | 稽核面向 | 分數 (0–100) | 符合狀態 | 核心評分依據 |
| --- | --- | :---: | :---: | --- |
| 1 | 專案結構與架構設計 | **86** | 部分符合 | Monorepo 分層與 Go/Python 依賴朝內極佳，無循環依賴；扣分在 Flutter 跨層依賴、Go `Preprocessor` 歸屬與 `Makefile` 未含 `app/` |
| 2 | Clean Code 與程式碼品質 | **80** | 部分符合 | 全體靜態分析零警告；扣分在 600–1,431 行大型檔案、多處局部 DRY 重複與 Flutter 未使用 Controller |
| 3 | SOLID 與物件導向設計 | **83** | 部分符合 | Go 介面與 Python `Protocol`/frozen dataclass 設計優良；扣分在 `SweepMode`/`ColdStartPage` SRP 過重、Flutter DIP 違規與裝飾器順序錯誤 |
| 4 | 資料庫設計與資料管理 | **82** | 部分符合 | Schema 嚴謹、版本化與 `ai_reader` 隔離完善；扣分在 O(N×M) 掃描、關聯子查詢先於 `LIMIT`、`DeleteAlias` 競態、缺 FK 索引與備份策略無法確認 |
| 5 | API 與前後端溝通 | **81** | 部分符合 | OpenAPI/Proto 契約與 CI 防漂移紮實；扣分在 503 誤回 401、14 處 `FreeJson` 強轉、`appapi` 缺 `request_id` 與 Flutter 驗證規則不一致 |
| 6 | 錯誤處理與系統可靠性 | **71** | 部分符合 | 存在 `background.py` 死鎖、`PaddleEngine` 失步、Flutter 凍結／閃退／競態、React 無 `ErrorBoundary` 與 `parseDoc` 永久當機等已確認缺陷 |
| 7 | 安全性（Security） | **72** | 部分符合 | 基礎加密與防呆優秀；但存在 Auth 全域鎖定 DoS、JSON 32 MB 繞過、冷啟動錯誤洩漏、`dev.mjs` DB 帳密洩漏、`undo_renames` 跨目錄改名、缺安全標頭與 Flutter Release 風險 |
| 8 | 測試與品質保證（Testing & QA） | **76** | 部分符合 | Go 核心覆蓋率 71%–100%、Python 638 測試全過、Flutter 19 測試全過；扣分在 Workbench 於 Node 24 下 125/267 失敗、缺覆蓋率報告與部分 E2E/邊界測試 |
| 9 | Git 與版本控制 | **78** | 部分符合 | Commit 紀律優良且無外洩密鑰；扣分在誤提交 `ai/_photos_a.png/clean_0.png`、47 條未清舊分支與 `CODEOWNERS` 佔位帳號 |
| 10 | 效能與資源管理 | **75** | 部分符合 | 前端設計輕量；但靜態分析確認 `LockedOcr` 阻塞快取、DB 掃描、無連線池、日誌／快取／ZIP／上傳快取無上限與冗餘輪詢 |
| 11 | 文件與開發規範 | **88** | 部分符合 | `CLAUDE.md`、ADR、任務書、兩輪審查紀錄極為完整；扣分在 `sqlc` 文件殘留、缺正式部署／備份文件與 `app/README.md` 範本未改 |
| 12 | 套件與依賴管理 | **68** | 部分符合 | Go 依賴極乾淨；但 `npm audit` 19 項漏洞（4 Critical、4 High）、Python 無 lockfile、`ai/Dockerfile` 缺 OCR 依賴、Flutter `material_ui: any` |
| — | **整體綜合評分（等權平均）** | **78.3** | **部分符合** | **工程根基穩固，修復 Phase 1 高風險問題與依賴漏洞後即可邁入 88+ 水準** |

> [!NOTE]
> **標記為「無法確認」之項目清單**（依稽核原則不判定為符合）：
> 1. Python、Workbench、Flutter 之實際測試覆蓋率數值（本機未安裝 `pytest-cov`、前端未啟用 coverage、Flutter 未輸出 `lcov`）。
> 2. Go 與 Python 第三方套件已知 CVE 清單（本機未安裝 `govulncheck` 與 `pip-audit`）。
> 3. Workbench Playwright E2E 冒煙測試與 `pgstore`/`objstore` 真實資料庫整合測試之本機執行結果（未啟動本地 Docker Postgres/RustFS 與完整服務鏈）。
> 4. 線上資料庫／物件儲存備份還原策略、實際壓測效能基準、以及未來個資表之法遵設計。

---

## 6. Issues & Findings（問題與發現清單）

> 依嚴重程度排序：**Critical（0 項） → High（13 項） → Medium（16 項） → Low（10 項） → Info（4 項）**。

### High（高嚴重程度 — 13 項）

---

#### [H-01] Go 認證模組全域登入鎖定 DoS 風險（`maxTrackedUsernames` 耗盡＋取消計次＋無 IP 限流）
- **嚴重程度**：High（已確認漏洞）
- **所屬稽核面向**：7. 安全性（Security）
- **涉及檔案與程式碼位置**：[`api/internal/auth/auth.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/auth/auth.go#L99-L116)、[`api/internal/auth/auth.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/auth/auth.go#L198-L218)
  ```go
  attempt, ok := s.beginAttempt(username)
  ...
  match, err := s.verify(ctx, password, hash)
  if err != nil {
      // 等待雜湊名額時被取消：仍算一次嘗試，否則可用「送出即取消」繞過計數
      return User{}, "", err
  }
  ```
- **實際問題說明**：`Login` 先呼叫 `beginAttempt` 寫入 `s.failures`，即使請求在等待 `hashSlots`（上限 4）期間被客戶端中斷也不會撤回紀錄；而當 `len(s.failures) >= 50000`（`maxTrackedUsernames`）且清理過期後仍滿時，`beginAttempt` 直接拒絕所有尚未追蹤的新帳號。同時系統沒有任何 per-IP 限流機制。
- **為什麼這是一個問題**：未經認證的攻擊者只需佔住 4 個 `hashSlots`，再以極短 timeout 連續送出 50,000 個符合 `^[a-z0-9_.-]{3,32}$` 的虛構帳號，無須等待 Argon2id 計算即可在數秒內填滿 `s.failures`。
- **可能造成的影響**：所有正常組員帳號（只要未在 `s.failures` 中）將被全面鎖定回傳 `429 TOO_MANY_ATTEMPTS` 長達 15 分鐘，造成登入服務阻斷（Availability DoS）。
- **建議改善方式**：在 HTTP 邊界加入 per-IP Token Bucket 限流（或於反向代理配置）；對不存在帳號與已知帳號分開追蹤，或改用有界 LRU 淘汰策略而非全域 fail-closed。
- **修正優先順序**：P1（Phase 1）

---

#### [H-02] Go Workbench JSON 端點 1 MB 本文上限可透過偽造 `Content-Type: multipart/` 繞過至 32 MB
- **嚴重程度**：High（已確認漏洞）
- **所屬稽核面向**：7. 安全性（Security）／ 5. API 與前後端溝通
- **涉及檔案與程式碼位置**：[`api/internal/workbench/handler.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/workbench/handler.go#L142-L178)
  ```go
  limit := maxJSON
  if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil && strings.HasPrefix(mt, "multipart/") {
      limit = maxMultipartBytes
  }
  r.Body = http.MaxBytesReader(w, r.Body, limit)
  ```
- **實際問題說明**：`limitBody` 只要見到 `Content-Type: multipart/...` 就將上限放寬至 32 MB，但 `oapi-codegen` 產生的 JSON handler 使用 `json.NewDecoder(r.Body)` 時並不會檢查 `Content-Type` 是否為 `application/json`。
- **為什麼這是一個問題**：未認證的端點（如 `POST /workbench/v1/auth/login`）與所有 JSON 端點都可被呼叫端以 `Content-Type: multipart/form-data; boundary=x` 夾帶 32 MB JSON 本文繞過 1 MB 限制。
- **可能造成的影響**：攻擊者可將單次請求的記憶體與 JSON 解析 CPU 消耗放大 32 倍，增加 OOM 與 DoS 風險。
- **建議改善方式**：僅對實際接受檔案上傳的路徑（`POST /workbench/v1/dev/images` 與 `PUT /workbench/v1/coldstart/submissions/{id}/images/{kind}`）允許 `multipart/*` 與 32 MB 上限；其餘含本文路由強制要求 `application/json` 並套用 `maxJSON`（1 MB）。
- **修正優先順序**：P1（Phase 1）

---

#### [H-03] 正式冷啟動路徑 `Preprocessor.Preprocess` 洩漏內部錯誤原文並永久寫入資料庫
- **嚴重程度**：High（已確認缺陷／違反 `api/CLAUDE.md` 規範）
- **所屬稽核面向**：7. 安全性（Security）／ 6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`api/internal/workbench/preprocessor.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/workbench/preprocessor.go#L56-L95)（由 [`api/internal/coldstart/service.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/coldstart/service.go#L185) 呼叫）
  ```go
  q, err := p.ai.CheckQuality(ctx, &dietaiv1.CheckQualityRequest{Image: input()})
  if err != nil {
      out.Error = "品質檢查失敗：" + toError(err).Message
      return out
  }
  ```
- **實際問題說明**：`Preprocessor.Preprocess` 直接將 gRPC 轉換後的原始錯誤訊息（`toError(err).Message`）寫入 `out.Error`，隨後由 `coldstart.Service.UploadImage` 寫入 `product_submissions.preprocess` JSONB 並以 HTTP 200 回傳給前端。
- **為什麼這是一個問題**：`api/CLAUDE.md` 明確規定「要上線的路由（非 `/dev/`）在 5xx 時只回固定訊息與 `request_id`，原文只寫進日誌（`publicError`）」。此處因回傳 HTTP 200 而完全繞過 `publicError()` 防護。
- **可能造成的影響**：內部主機位址、連接埠、gRPC 連線錯誤或 Python 例外細節（如 `dial tcp ...`、檔名路徑）會永久儲存在 PostgreSQL 並直接顯示在瀏覽器端。
- **建議改善方式**：在 `Preprocessor` 中對非業務錯誤（5xx／連線失敗／`INTERNAL`）改以 `slog.ErrorContext` 記錄原文與 `request_id`，僅於 `out.Error` 寫入安全固定提示與 `request_id`（必要時附 `Reason` 代碼）。
- **修正優先順序**：P1（Phase 1）

---

#### [H-04] `workbench/scripts/dev.mjs` 可能將寫入權限 `DATABASE_URL` 洩漏給 Python 服務（違反規則 2）
- **嚴重程度**：High（已確認缺陷／違反根目錄 `CLAUDE.md` 規則 2）
- **所屬稽核面向**：7. 安全性（Security）／ 1. 專案結構與架構設計
- **涉及檔案與程式碼位置**：[`workbench/scripts/devEnv.mjs`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/scripts/devEnv.mjs#L33-L46)、[`workbench/scripts/dev.mjs`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/scripts/dev.mjs#L156-L205)
  ```js
  // devEnv.mjs:33-46 — 未設定 AI_DATABASE_URL / AI_DB_USER 時回傳 {}
  // dev.mjs:204
  const child = spawn(p.cmd, p.args, { cwd: p.cwd, env: { ...process.env, ...p.env } })
  ```
- **實際問題說明**：當開發者 Shell 環境已設定具有讀寫權限的 `DATABASE_URL`，但尚未設定 `AI_DATABASE_URL` 或 `AI_DB_USER` 時，`aiStorageEnv()` 回傳空物件 `{}`，`{ ...process.env, ...p.env }` 因而將父行程的寫入型 `DATABASE_URL` 原封不動傳給 `python -m dietai.server`。
- **為什麼這是一個問題**：直接違反專案根目錄 `CLAUDE.md` 規則 2「Go 是資料庫唯一寫入者：Python 只能透過唯讀帳號讀取 `db/` 中定義的 view」。
- **可能造成的影響**：Python 服務在本地開發時意外獲得 PostgreSQL 寫入權限，可能掩蓋未遵守唯讀契約的程式碼錯誤或造成意外資料異動。
- **建議改善方式**：啟動 Python 子行程時若 `aiStorageEnv()` 未回傳 `DATABASE_URL`，應明確將 `env.DATABASE_URL` 刪除（`delete childEnv.DATABASE_URL`）並補寫單元測試於 `devEnv.test.mjs`。
- **修正優先順序**：P1（Phase 1）

---

#### [H-05] Python `undo_renames` 未限制路徑邊界（任意檔案改名風險）且開發模式未防範非 loopback 綁定
- **嚴重程度**：High（已確認安全風險）
- **所屬稽核面向**：7. 安全性（Security）
- **涉及檔案與程式碼位置**：[`ai/src/dietai/devtools/rename_log.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/devtools/rename_log.py#L55-L68)、[`ai/src/dietai/server/__main__.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/server/__main__.py#L144-L149)
  ```python
  for row in reversed(rows):
      old, new = guard_path(row["old"]), guard_path(row["new"])
      if new.is_file() and not old.exists():
          new.rename(old)
  ```
- **實際問題說明**：(1) `undo_renames` 僅呼叫 `guard_path` 排除 `splits/test`，完全未驗證 CSV 內的 `old` 與 `new` 路徑是否落在該次作業目標資料夾（`log.parent`）之內；(2) `server/__main__.py` 在 `WORKBENCH_DEV_TOOLS=1` 時不檢查 `AI_GRPC_LISTEN` 是否為 loopback（容器預設 `0.0.0.0:50051`），而 `WorkbenchService` 無驗證且可讀寫本機磁碟。
- **為什麼這是一個問題**：若開發者對外部取得的資料夾執行還原且其中含有惡意 `_rename_log.csv`，`UndoImageNames` 會將主機上任意檔案搬移至其他位置；若誤於容器或區網開啟 `WORKBENCH_DEV_TOOLS=1`，無認證客戶端即可列舉、讀寫與改名任意檔案。
- **可能造成的影響**：主機檔案遭非預期搬移／破壞，或誤設環境變數時造成無認證遠端檔案系統存取。
- **建議改善方式**：`undo_renames` 增加 `allowed_root: Path` 參數，強制驗證 `old.resolve().is_relative_to(root)` 與 `new.resolve().is_relative_to(root)`；`server/__main__.py` 在 `dev_tools=True` 且監聽位址非 `127.0.0.1`/`::1`/`localhost` 時拒絕啟動（除非顯式設定覆寫旗標）。
- **修正優先順序**：P1（Phase 1）

---

#### [H-06] Python `evaluation/best_flow.py` `_judge` 將多條碼歧義誤判為 `CORRECT`
- **嚴重程度**：High（已確認邏輯錯誤）
- **所屬稽核面向**：2. Clean Code 與程式碼品質 ／ 8. 測試與品質保證
- **涉及檔案與程式碼位置**：[`ai/src/dietai/evaluation/best_flow.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/evaluation/best_flow.py#L150-L158)
  ```python
  def _judge(texts: Sequence[str], truth: str) -> Outcome:
      """單一方法的判定（同 ``methods.judge_attempt``，由已解出的文字判定）。"""
      ...
      if any(_gtin13(t) == _gtin13(truth) for t in texts):
          return Outcome.CORRECT
      return Outcome.MISREAD
  ```
- **實際問題說明**：`_judge` 使用 `any(...)` 判斷命中，與自身 docstring 所稱「同 `methods.judge_attempt`」以及 [`evaluation/barcode.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/evaluation/barcode.py#L165-L174)（要求 `codes == {_gtin13(truth)}`）完全矛盾。
- **為什麼這是一個問題**：當某種前處理方法在單張圖上同時解出正確條碼與一個錯誤雜訊條碼時，正規評測判定為 `MISREAD`（歧義），但「找最佳流程」卻將其計為 `CORRECT`。
- **可能造成的影響**：隱藏誤讀率，直接扭曲工作台「找最佳流程」的貪婪階梯推薦結果與實驗結論。
- **建議改善方式**：刪除重複實作，直接委派呼叫 `dietai.evaluation.barcode.judge_texts(texts, truth)` 並於 `test_best_flow_eval.py` 補上多條碼歧義案例測試。
- **修正優先順序**：P1（Phase 1）

---

#### [H-07] Python `devtools/background.py` `progress_events` 在 `discard()` 失敗時永久死鎖
- **嚴重程度**：High（已確認併發死鎖缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`ai/src/dietai/devtools/background.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/devtools/background.py#L42-L56)
  ```python
  except _Cancelled:
      discard()
      events.put(("cancelled", None))
  except BaseException as exc:
      discard()
      events.put(("error", exc))
  ```
- **實際問題說明**：背景執行緒在取消或異常時先呼叫 `discard()` 再將終止事件放入 `events` 佇列。若 `discard()` 拋出任何例外（例如 Windows 檔案鎖定導致 `PermissionError`），`events.put(...)` 永遠不會被執行。
- **為什麼這是一個問題**：前景產生器阻塞在 `events.get()`（無逾時），背景執行緒已意外終止，造成永久死鎖。
- **可能造成的影響**：`StartE1Run`、`StartBestFlowRun` 等串流 gRPC 呼叫永久卡死，佔住 Go 與 Python 執行緒資源直到重啟。
- **建議改善方式**：在 `run()` 中以 `try/except Exception` 保護 `discard()`（記錄警告日誌），或透過 `finally` 確保必定送出終止訊號至 `events`。
- **修正優先順序**：P1（Phase 1）

---

#### [H-08] Python `PaddleEngine` 暫存日誌無限成長／OOM 風險與 `json.loads` 協定失步
- **嚴重程度**：High（已確認可靠性與資源洩漏缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性 ／ 10. 效能與資源管理
- **涉及檔案與程式碼位置**：[`ai/src/dietai/adapters/ocr/paddle.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/adapters/ocr/paddle.py#L107-L146)、[`research/experiments/e2_label/run.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/research/experiments/e2_label/run.py#L61-L68)
  ```python
  self._log = tempfile.TemporaryFile()
  ...
  msg: dict[str, Any] = json.loads(line)  # 未處理 JSONDecodeError，未呼叫 _discard()
  ...
  def _tail(self) -> str:
      self._log.seek(0)
      return self._log.read().decode("utf-8", "replace")[-800:]
  ```
- **實際問題說明**：(1) 長駐 `paddle_worker.py` 將所有 stdout/stderr 寫入永不截斷的 `TemporaryFile`，`_tail()` 更一次將整個檔案讀入記憶體僅取最後 800 字元；(2) 若子行程輸出任何非 JSON 字行，`json.loads` 拋出 `JSONDecodeError` 卻未呼叫 `_discard()` 重啟子行程，導致後續請求讀到錯位回應；(3) `Popen` 失敗時 `self._log` 未關閉；(4) `e2_label/run.py` 建立引擎於 `try/finally` 之外，驗證失敗退出時未關閉已啟動子行程。
- **為什麼這是一個問題**：OCR 是長駐服務的關鍵路徑，協定失步會讓後續營養標示讀取拿到**別張圖片的文字**，日誌無限累積則威脅磁碟與記憶體。
- **可能造成的影響**：資料錯配（串資料）、長駐服務磁碟滿載或 OOM、孤兒 PaddleOCR 子行程殘留。
- **建議改善方式**：改用固定大小環狀緩衝區執行緒讀取 `stderr=PIPE`（或 `seek` 尾端＋輪替）；`_receive()` 捕獲 `json.JSONDecodeError` 立即 `_discard()` 並拋 `OcrUnavailableError`；`Popen` 失敗時清理 `_log`；`e2_label/run.py` 將引擎建立納入 `try/finally`。
- **修正優先順序**：P1（Phase 1）

---

#### [H-09] React Workbench `parseDoc` 原型屬性查找造成永久當機迴圈，且全站無 `ErrorBoundary`
- **嚴重程度**：High（已確認缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性 ／ 7. 安全性
- **涉及檔案與程式碼位置**：[`workbench/src/lib/arch/model.ts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/lib/arch/model.ts#L548-L588)、[`workbench/src/App.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/App.tsx#L30-L137)、[`workbench/src/main.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/main.tsx#L14-L22)
  ```ts
  const root = str(raw.root)
  if (!diagrams[root]) throw new Error('找不到最上層的圖（root）')
  ```
- **實際問題說明**：(1) `diagrams[root]` 與 `diagrams[n.child]` 會查找 `Object.prototype`，匯入 `{"version":1,"root":"constructor","diagrams":{}}` 可通過驗證並寫入 `localStorage['wb.arch']`，隨即因 `diagram.nodes` 為 `undefined` 當機，且每次重載都重複通過 `parseDoc` 陷入永久當機迴圈；(2) 全站沒有任何 React `ErrorBoundary` 或 Router `errorElement`，且三段以上未知路徑（如 `/m1/a/b`）會落入 React Router 預設英文 404 畫面。
- **為什麼這是一個問題**：單一損毀的 JSON 或 `FreeJson` 結構異常就能讓整個 SPA 白屏或永久無法開啟架構圖頁面。
- **可能造成的影響**：使用者無法透過 UI 復原工作台（須手動清除 `localStorage`）；執行期錯誤直接顯示未本地化的預設英文錯誤頁。
- **建議改善方式**：`parseDoc` 改用 `Object.hasOwn(diagrams, root)` / `Object.hasOwn(diagrams, n.child)` 並拒絕 `__proto__`/`constructor`/`prototype` 作為圖 ID；於 `App.tsx` 加入中文 `ErrorBoundary` 與 Router `errorElement`（含重試／清除快取選項），並補上 `*` catch-all 路由。
- **修正優先順序**：P1（Phase 1）

---

#### [H-10] React Workbench 測試於 Node.js 24 下全面失敗（125/267）且 `npm audit` 檢出 19 項已知漏洞
- **嚴重程度**：High（已確認測試失效與套件安全漏洞）
- **所屬稽核面向**：8. 測試與品質保證 ／ 12. 套件與依賴管理
- **涉及檔案與程式碼位置**：[`workbench/package.json`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/package.json)、[`workbench/package-lock.json`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/package-lock.json)、[`workbench/src/test/setup.ts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/test/setup.ts)
  ```text
  TypeError: RequestInit: Expected signal ("AbortSignal {}") to be an instance of AbortSignal.
   ❯ new Request node:internal/deps/undici/undici:12063:34
   ❯ createClientSideRequest node_modules/react-router/dist/development/chunk-GR4NQCSD.js:5370:10
  Test Files  11 failed | 9 passed (20)
       Tests  125 failed | 142 passed (267)
  npm audit: 19 vulnerabilities (11 moderate, 4 high, 4 critical)
  ```
- **實際問題說明**：(1) 本機實測（Node `v24.20.0`）執行 `npm test` 有 125/267 項測試失敗，根因為 `jsdom@26.1.0` 與 Node 24 內建 `undici` 的 `AbortSignal` 跨 realm 不相容，而 `package.json` 未宣告 `engines.node` 且 `setup-dev.ps1:154` 會略過安裝 Node 22；(2) `npm audit` 檢出 19 項漏洞，包含生產依賴 `react-router@7.18.4`（High：GHSA-2rq8-3rm6-2w8f、GHSA-qhgm-jj2j-75wj）與開發依賴 `vite@7.3.7`（Critical：GHSA-p4f5-76q4-ffq7）、`cross-spawn`（Critical：Windows 命令注入）、`tinypool`（Critical）。
- **為什麼這是一個問題**：開發者在現行 Node 環境無法驗證前端測試，且專案鎖定了具已知高危／嚴重漏洞的前端與建置套件。
- **可能造成的影響**：本地開發喪失測試護欄；開發機執行 `vite`／測試工具或正式前端面臨已知 CVE 風險。
- **建議改善方式**：於 `package.json` 宣告 `"engines": { "node": ">=22 <23" }`（或升級測試堆疊並於 `setup.ts` 橋接 `AbortSignal` 以相容 Node 24）；開立專門依賴升級 PR，優先升級 `react-router`（`7.18.8+`）、`vite`（`7.3.8+`）、`cross-spawn` 及 `vitest`/`jsdom`/`typescript-eslint`。
- **修正優先順序**：P1（Phase 1）

---

#### [H-11] Flutter `ColdStartPage` 非同步未捕獲例外凍結介面，且 `BarcodeLookupNotifier` 存在競態覆寫與缺少 `ref.mounted` 防護
- **嚴重程度**：High（已確認缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`app/lib/features/scan/presentation/coldstart_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/scan/presentation/coldstart_page.dart#L89-L103)、[`app/lib/features/scan/presentation/coldstart_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/scan/presentation/coldstart_page.dart#L166-L198)、[`app/lib/features/scan/presentation/scan_providers.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/scan/presentation/scan_providers.dart#L28-L46)、[`app/lib/features/scan/presentation/scan_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/scan/presentation/scan_page.dart#L187-L195)
- **實際問題說明**：(1) `ColdStartPage._previewPrefill()` 與 `_submit()` 皆未以 `try/catch/finally` 包裹 `await`，任何網路或 API 例外都會讓 `_isParsing`/`_isSubmitting` 永遠停在 `true`；(2) `BarcodeLookupNotifier.lookup()` 無請求序號控管、無 `if (!ref.mounted) return;`、無 `try/catch`，且 `ScanPage` 的鍵盤 `onSubmitted` 與清除鈕在載入中並未停用。
- **為什麼這是一個問題**：一旦串接真實 HTTP API 或網路不穩時，使用者會遭遇畫面永久鎖死、舊查詢結果覆寫新查詢或已清除狀態，或在切換設定時觸發 Riverpod 3 `UnmountedRefException`。
- **可能造成的影響**：行動端核心掃描與冷啟動流程不可用或顯示錯誤產品營養資訊。
- **建議改善方式**：為 `_previewPrefill`/`_submit` 補上 `try/catch/finally` 與錯誤提示；`BarcodeLookupNotifier` 加入遞增 `_requestId`、檢查 `ref.mounted` 與 `try/catch`，並於 `isLoading` 時停用 `onSubmitted`。
- **修正優先順序**：P1（Phase 1）

---

#### [H-12] Flutter `BarcodeScannerPage` 在狹窄視窗下 `clamp()` 必然閃退，且相機控制 Future 未處理例外
- **嚴重程度**：High（已確認閃退缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`app/lib/features/scan/presentation/barcode_scanner_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/scan/presentation/barcode_scanner_page.dart#L82-L115)
  ```dart
  final width = _scanWindowWidth.clamp(0.0, constraints.maxWidth - 32);
  final height = _scanWindowHeight.clamp(0.0, constraints.maxHeight - 120);
  ...
  onPressed: _controller.toggleTorch,
  onPressed: _controller.switchCamera,
  errorBuilder: (context, error) => _ScannerErrorView(error: error, onRetry: _controller.start),
  ```
- **實際問題說明**：Dart 的 `clamp(lower, upper)` 在 `lower > upper` 時會直接拋出 `ArgumentError`。當裝置處於分割視窗、橫向窄視窗或小螢幕導致 `maxHeight < 120` 或 `maxWidth < 32` 時，頁面直接崩潰。此外，`toggleTorch`/`switchCamera`/`start` 皆回傳 `Future<void>` 且在單鏡頭或無閃光燈裝置上會拋出 `MobileScannerException`，直接傳給 `VoidCallback` 會變成未捕獲非同步錯誤。
- **為什麼這是一個問題**：屬於可重現的執行期崩潰與未處理例外。
- **可能造成的影響**：使用者在多視窗模式或特定硬體裝置上開啟掃碼器即閃退或報錯。
- **建議改善方式**：上界改為 `math.max(0.0, constraints.maxWidth - 32)` 與 `math.max(0.0, constraints.maxHeight - 120)`；將三個控制器操作改為 `async` 包裝函式並加上 `try/catch` 與使用者提示。
- **修正優先順序**：P1（Phase 1）

---

#### [H-13] Flutter Release 建置暴露執行期任意 HTTP 端點切換、明文預設值與 debug key 簽署
- **嚴重程度**：High（已確認安全與發佈風險）
- **所屬稽核面向**：7. 安全性（Security）
- **涉及檔案與程式碼位置**：[`app/lib/core/api/api_config.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/core/api/api_config.dart#L5-L26)、[`app/lib/features/profile/presentation/profile_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/profile/presentation/profile_page.dart#L132-L182)、[`app/android/app/build.gradle.kts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/android/app/build.gradle.kts#L34-L38)、[`app/android/app/src/debug/AndroidManifest.xml`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/android/app/src/debug/AndroidManifest.xml#L8)
- **實際問題說明**：(1) `ProfilePage` 的「開發連線設定」未以 `kDebugMode` 隔離，Release 版同樣開放任意 `http://` 位址覆寫；(2) `defaultApiBaseUrl` 預設為明文 `http://10.0.2.2:8080`；(3) Debug manifest 全域設定 `usesCleartextTraffic="true"`（未限定本機網域）；(4) Android `release` buildType 使用 `signingConfigs.getByName("debug")`。
- **為什麼這是一個問題**：Release 版開放任意明文端點會造成釣魚／中間人流量劫持風險（日後納入帳號與飲食健康個資後危害更高），且 debug 簽署無法上架發佈。
- **可能造成的影響**：發佈版遭導向惡意伺服器竊取個資或憑證，或因 Android 預設阻擋明文 HTTP 而全線無法連線。
- **建議改善方式**：以 `kDebugMode` 隔離端點編輯卡片；Release 模式強制驗證 `https://`；Debug 改用 `network_security_config.xml` 僅放行 `10.0.2.2`/`localhost`；導入外部化 `key.properties` 簽署設定。
- **修正優先順序**：P1（Phase 1）

---

### Medium（中嚴重程度 — 16 項）

---

#### [M-01] Go `coldstart.Service.UploadImage` 併發上傳競態可能誤刪 MinIO 正式影像，且 `deleteObject` 無逾時
- **嚴重程度**：Medium（已確認併發缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性 ／ 4. 資料庫設計與資料管理
- **涉及檔案與程式碼位置**：[`api/internal/coldstart/service.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/coldstart/service.go#L170-L232)
- **實際問題說明**：`ObjectKey` 由確定性 SHA-256 前 16 碼組成；兩個併發上傳同一張圖的請求都在無鎖前置讀取時看到 `!ok`，因此雙方都掛上 `defer s.deleteObject(ctx, img.ObjectKey)`。若請求 1 成功提交而請求 2 交易失敗，請求 2 的 `defer` 會刪掉已被 DB 指向的正式物件；且 `deleteObject` 使用 `context.WithoutCancel(ctx)` 未設 timeout。
- **為什麼這是一個問題**：併發清理會導致資料庫出現斷鏈影像（資料遺失），無 timeout 則在物件儲存卡頓時洩漏 goroutine。
- **可能造成的影響**：冷啟動產品照片遺失（404）與伺服器 goroutine 累積。
- **建議改善方式**：在 `ObjectKey` 加入唯一隨機 nonce/UUID 消除金鑰碰撞，並於 `deleteObject` 加上 `context.WithTimeout(..., 10*time.Second)`。
- **修正優先順序**：P2（Phase 2）

---

#### [M-02] Go `pgstore.itemRepo.DeleteAlias` 非原子 TOCTOU 競態（未與 `ImportFDAFoods` 協調鎖定）
- **嚴重程度**：Medium（已確認併發缺陷）
- **所屬稽核面向**：4. 資料庫設計與資料管理
- **涉及檔案與程式碼位置**：[`api/internal/pgstore/items.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/pgstore/items.go#L310-L342)（對照 `AddAlias` [`items.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/pgstore/items.go#L283)）
- **實際問題說明**：`DeleteAlias` 在交易外執行 3 次獨立查詢且不鎖定 `foods` 列。若執行期間 `ImportFDAFoods` 取代了該食物並將別名複製到新列，`DeleteAlias` 會刪掉舊列並回傳 200，新版食物仍保留該別名；另未檢查 `RowsAffected() == 0`。
- **為什麼這是一個問題**：違反刪除操作之原子性與資料一致性。
- **可能造成的影響**：使用者看到刪除成功，重新查詢後別名依然存在。
- **建議改善方式**：改於單一交易內執行，對 `KindFood` 先鎖定 `SELECT id FROM foods WHERE id = $1 AND superseded_at IS NULL FOR SHARE`，並驗證 `RowsAffected()`。
- **修正優先順序**：P2（Phase 2）

---

#### [M-03] PostgreSQL 查詢效能瓶頸：`ImportFDAFoods` O(N×M) 無索引掃描、`itemRepo.Search` 關聯子查詢先於 `LIMIT`、缺少 FK 索引
- **嚴重程度**：Medium（已確認效能／Schema 缺陷）
- **所屬稽核面向**：4. 資料庫設計與資料管理 ／ 10. 效能與資源管理
- **涉及檔案與程式碼位置**：[`api/internal/pgstore/fda_import.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/pgstore/fda_import.go#L162-L168)、[`api/internal/pgstore/items.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/pgstore/items.go#L163-L218)、[`db/migrations/000002_coldstart.up.sql`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/db/migrations/000002_coldstart.up.sql#L14-L19)、[`db/migrations/000003_food_catalog.up.sql`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/db/migrations/000003_food_catalog.up.sql#L35-L48)
- **實際問題說明**：(1) `fda_import.go:165` `WHERE food_id = $2` 未搭配 `COALESCE(product_id, food_id) = $2`，無法命中表達式索引 `food_aliases_item_idx`，每次升版匯入做 2,100+ 次全表掃描；(2) `items.go:163` 因 `COUNT(*) OVER()` 導致兩次 `ARRAY(SELECT ... FROM food_aliases)` 在 `LIMIT` 前對全部符合列計算；(3) `sessions(user_id)`、`food_aliases(food_id)`、`food_aliases(product_id)`、`product_submissions(product_id, created_by)` 缺少索引。
- **為什麼這是一個問題**：資料量成長後將顯著拉長食藥署匯入持鎖時間與搜尋延遲。
- **可能造成的影響**：匯入時鎖定表時間過長阻塞查詢；搜尋延遲隨目錄擴大線性惡化。
- **建議改善方式**：`fda_import.go` 補上 `COALESCE` 條件；`itemRepo.Search` 改用 CTE 先排序、計總數並 `LIMIT` 後再聚合別名；新增 `000005` migration 補齊 FK 索引（後續可評估 `pg_trgm` GIN 索引）。
- **修正優先順序**：P2（Phase 2）

---

#### [M-04] Go `httpmw.Recover` 缺少 Stack Trace、串流中 panic 污染回應，且 `statusRecorder` 覆寫狀態碼
- **嚴重程度**：Medium（已確認可靠性缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`api/internal/platform/httpmw/httpmw.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/platform/httpmw/httpmw.go#L56-L84)
- **實際問題說明**：`Recover` 僅記錄 `panic` 值而未印出 `debug.Stack()`；且不論標頭是否已送出皆硬寫 500 JSON 本文；`statusRecorder.WriteHeader` 未記錄 `wroteHeader` 而會在重複呼叫時覆蓋 `r.status`。
- **為什麼這是一個問題**：線上發生 nil pointer panic 時缺乏堆疊難以排錯，SSE 串流途中 panic 則會寫出毀損的回應格式與失真的存取日誌。
- **可能造成的影響**：大幅增加線上除錯時間並污染串流回應。
- **建議改善方式**：加上 `string(debug.Stack())`；於 `statusRecorder` 追蹤 `wroteHeader`，僅首次記錄狀態碼，且 `Recover` 僅在尚未送出標頭時寫入 500 JSON。
- **修正優先順序**：P2（Phase 2）

---

#### [M-05] Go 缺少 HTTP 安全標頭，且未設定 `DATABASE_URL` 時部分端點誤回 401 而非 503
- **嚴重程度**：Medium（已確認安全強化缺口與規格不一致）
- **所屬稽核面向**：7. 安全性（Security）／ 5. API 與前後端溝通
- **涉及檔案與程式碼位置**：[`api/internal/platform/httpmw/httpmw.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/platform/httpmw/httpmw.go)、[`api/internal/workbench/coldstart_handler.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/workbench/coldstart_handler.go#L323-L334)、[`api/internal/workbench/auth_handler.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/workbench/auth_handler.go#L63-L73)、[`api/internal/workbench/catalog_handler.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/workbench/catalog_handler.go#L48-L54)
- **實際問題說明**：(1) 所有回應（包含回傳使用者上傳照片的端點）皆缺 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy`；(2) `DATABASE_URL` 未設時，`Logout`、`/coldstart/*`、`/catalog/*` 先驗 `currentUser` 回 401，使 `h.catalog == nil` 成為死碼並違反規格的 503 行為。
- **為什麼這是一個問題**：缺少 `nosniff` 增加瀏覽器 MIME sniffing 風險；錯誤狀態碼誤導前端顯示「請重新登入」而非「資料庫未啟用」。
- **可能造成的影響**：瀏覽器端縱深防禦不足與前端錯誤診斷失準。
- **建議改善方式**：新增安全標頭中介層；於 `currentUser` 或 handler 開頭先檢查資料庫／服務是否為 nil 並回傳 `503 DB_UNAVAILABLE`，同步於 `openapi/workbench.yaml` `/auth/logout` 補列 503。
- **修正優先順序**：P2（Phase 3）

---

#### [M-06] Go `objstore.MinIO.Get` 與 `fda.parseZipFile` 記憶體讀取無上限
- **嚴重程度**：Medium（已確認資源管理風險）
- **所屬稽核面向**：10. 效能與資源管理
- **涉及檔案與程式碼位置**：[`api/internal/platform/objstore/minio.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/platform/objstore/minio.go#L65-L79)、[`api/internal/product/fda/importer.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/product/fda/importer.go#L167-L196)
- **實際問題說明**：`MinIO.Get` 直接 `io.ReadAll(obj)` 無大小上限；`fda.parseZipFile` 直接對 ZIP 項目呼叫 `Parse(rc)` 無 `io.LimitReader`。
- **為什麼這是一個問題**：異常大檔或惡意壓縮炸彈（Zip Bomb）可直接耗盡 Go 行程記憶體。
- **可能造成的影響**：後端服務或匯入工具 OOM 崩潰。
- **建議改善方式**：在 `MinIO.Get` 依 `stat.Size` 與 `io.LimitReader` 限制最大讀取量（對齊 `MaxImageBytes`）；於 `parseZipFile` 加上合理上限（如 256 MB）。
- **修正優先順序**：P2（Phase 3）

---

#### [M-07] 容器化與部署安全／可用性缺陷：`ai/Dockerfile` 缺 OCR 依賴且雙 Dockerfile 以 root 執行
- **嚴重程度**：Medium（已確認部署缺陷）
- **所屬稽核面向**：12. 套件與依賴管理 ／ 7. 安全性
- **涉及檔案與程式碼位置**：[`ai/Dockerfile`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/Dockerfile#L1-L11)、[`api/Dockerfile`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/Dockerfile#L8)、[`deploy/docker-compose.yml`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/deploy/docker-compose.yml#L26)、[`deploy/init-ai-reader.sql`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/deploy/init-ai-reader.sql#L15)
- **實際問題說明**：(1) `ai/Dockerfile` 安裝 `.[vision,llm,analytics,server]`，漏掉 `ocr`、`tesseract-ocr`、`libzbar0` 與 `.venv-paddle`，導致預設 `AI_OCR_ENGINE=paddle:mobile` 在 `make up` 容器中 `ParseLabel` 必定回傳 `OCR_UNAVAILABLE`；(2) `api/Dockerfile` 與 `ai/Dockerfile` 皆以 root 執行且缺 `HEALTHCHECK`；(3) `docker-compose.yml` 的 `migrate/migrate` 未鎖 tag；(4) `init-ai-reader.sql` 更新既有角色時未重申 `NOSUPERUSER NOCREATEDB NOCREATEROLE`。
- **為什麼這是一個問題**：容器部署後核心功能（標示讀取）開箱即壞，且不符合最小權限與可重現建置原則。
- **可能造成的影響**：Docker 部署功能殘缺、映像更新漂移與容器逃逸風險擴大。
- **建議改善方式**：`api/Dockerfile` 改用 `:nonroot`；`ai/Dockerfile` 新增非 root 使用者、補齊系統套件／OCR 選項與 `HEALTHCHECK`；鎖定 `migrate/migrate` 版本號；補齊 `ALTER ROLE` 權限限制。
- **修正優先順序**：P2（Phase 3）

---

#### [M-08] Python `LockedOcr(CachedOcr(...))` 裝飾器順序倒置阻斷快取命中，且 `FileCache` 未處理損毀快取與無容量上限
- **嚴重程度**：Medium（已確認併發與可靠性缺陷）
- **所屬稽核面向**：10. 效能與資源管理 ／ 6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`ai/src/dietai/server/__main__.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/server/__main__.py#L97)、[`ai/src/dietai/server/label.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/server/label.py#L25-L29)、[`ai/src/dietai/adapters/ocr/cache.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/adapters/ocr/cache.py#L59-L68)、[`ai/src/dietai/adapters/cache.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/adapters/cache.py#L11-L38)
- **實際問題說明**：`LockedOcr` 包在 `CachedOcr` 外層，使快取命中的請求被迫等待執行中的 PaddleOCR（最長 30s），違背 `label.py:26` 的雙執行緒設計註解；`OCR_EXECUTOR` 亦未隨伺服器關閉釋放；`CachedOcr` 讀取損毀 JSON 快取時未捕獲例外直接報 `INTERNAL`；`FileCache` 無容量上限且 Windows 併發 `os.replace` 可能 `PermissionError`。
- **為什麼這是一個問題**：高併發下快取形同虛設，且單一損毀快取檔會讓該圖永久辨識失敗。
- **可能造成的影響**：不必要的長延遲、磁碟空間無限消耗與永久單圖錯誤。
- **建議改善方式**：改為 `CachedOcr(LockedOcr(raw), cache)`（並保護 `hits`/`misses` 執行緒安全）；快取反序列化失敗視為 cache miss 並重建；為 `FileCache` 加入大小上限與 Windows 原子替換重試；伺服器結束時關閉 `OCR_EXECUTOR`。
- **修正優先順序**：P2（Phase 2）

---

#### [M-09] Python `synthetic/variants.py` `item.split` 路徑穿越＋參數上界與串流背壓缺口＋`PostgresCatalog` 無連線池／逾時
- **嚴重程度**：Medium（已確認安全與資源風險）
- **所屬稽核面向**：7. 安全性 ／ 10. 效能與資源管理
- **涉及檔案與程式碼位置**：[`ai/src/dietai/synthetic/variants.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/synthetic/variants.py#L224-L232)、[`ai/src/dietai/preprocess/config.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/preprocess/config.py#L639-L654)、[`ai/src/dietai/synthetic/scenes.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/synthetic/scenes.py#L16-L240)、[`ai/src/dietai/server/rpc.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/server/rpc.py#L182-L209)、[`ai/src/dietai/adapters/db/catalog.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/adapters/db/catalog.py#L118-L126)
- **實際問題說明**：(1) `variants.py` 未消毒 `item.split` 允許 `../../` 穿越；(2) `LadderConfig`（`locate_gap`、`locate_pad`、`scales`/`angles`/`pipelines` 長度）、`FoodConfig` 與 `synthetic/scenes.py` 缺少上界驗證，可能觸發大陣列 OOM；(3) `rpc.stream` 使用無界 `asyncio.Queue()` 且每次串流起獨立無上限執行緒；(4) `PostgresCatalog` 每次請求新建連線、無連線池與 `connect_timeout`/`statement_timeout`。
- **為什麼這是一個問題**：異常輸入或慢速客戶端／資料庫卡頓會迅速耗盡 Python 服務記憶體與執行緒。
- **可能造成的影響**：gRPC 服務 OOM、執行緒耗盡或阻塞。
- **建議改善方式**：嚴格驗證 `item.split` 與 `resolve().is_relative_to`；補齊所有設定與合成場景上界驗證；`rpc.stream` 設佇列上限與並發上限；`PostgresCatalog` 導入 `psycopg_pool` 與連線／查詢逾時。
- **修正優先順序**：P2（Phase 2–3）

---

#### [M-10] Python 缺少 Lockfile、`write_truth` 併發寫檔競態與 `TesseractEngine` 全域狀態突變
- **嚴重程度**：Medium（已確認依賴／併發／封裝缺陷）
- **所屬稽核面向**：12. 套件與依賴管理 ／ 6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`ai/pyproject.toml`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/pyproject.toml#L10-L44)、[`ai/src/dietai/evaluation/best_flow.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/evaluation/best_flow.py#L194-L202)、[`ai/src/dietai/devtools/rename_by_truth.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/devtools/rename_by_truth.py#L173)、[`ai/src/dietai/adapters/ocr/tesseract.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/adapters/ocr/tesseract.py#L55-L89)
- **實際問題說明**：(1) `ai/` 無 lockfile 且多項執行期依賴未鎖版本；(2) `write_truth` 使用固定檔名 `.csv.tmp` 且 `set_truth` 無鎖 RMW，併發呼叫會於 Windows 失敗或互蓋真值；(3) `rename_by_truth.py` 檔名衝突檢查區分大小寫（Windows 大小寫不敏感會相撞）；(4) `TesseractEngine` 直接修改全域 `pytesseract.pytesseract.tesseract_cmd`，且 `tessdata` 路徑僅擋空白未擋引號／跳脫字元、`timeout` 未驗證有限非負。
- **為什麼這是一個問題**：降低環境可重現性、並發可靠性與多實例安全性。
- **可能造成的影響**：不同機器建置結果漂移、真值資料遺失、Windows 改名失敗。
- **建議改善方式**：導入 `uv.lock` 或 `pip-compile` 鎖定全量依賴；`write_truth` 改用 `tempfile.NamedTemporaryFile`＋目錄鎖；`rename_by_truth` 改採 `.lower()` 比對；修正 `TesseractEngine` 參數驗證並避免跨實例污染全域變數。
- **修正優先順序**：P2（Phase 2–3）

---

#### [M-11] React Workbench 資源與狀態缺陷：`useStream` timer 未清理、`BestFlow` 上傳快取永不失效且無 `AbortSignal`、`flowPresets.edits` 未驗證
- **嚴重程度**：Medium（已確認缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性 ／ 10. 效能與資源管理
- **涉及檔案與程式碼位置**：[`workbench/src/hooks/useStream.ts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/hooks/useStream.ts#L31-L40)、[`workbench/src/pages/results/bestflow/items.ts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/results/bestflow/items.ts#L69-L83)、[`workbench/src/lib/flowPresets.ts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/lib/flowPresets.ts#L62-L75)
- **實際問題說明**：(1) `useStream` 的 `flush()` 與 `cancel()` 皆未呼叫 `clearTimeout(timer.current)`，殘留計時器可能覆寫新執行的狀態；(2) `BestFlow` 的 `useUploads()` 以 `useRef(new Map())` 永久快取上傳 Promise，移除項目不清除、Python 重啟後 `IMAGE_NOT_FOUND` 不失效、亦未傳入 `AbortSignal`；(3) `flowPresets.loadStored()` 未以 `isPreset` 驗證 `edits` 物件。
- **為什麼這是一個問題**：造成記憶體殘留、Python 重啟後「找最佳流程」重試永遠失敗、以及損毀 `localStorage` 導致畫面當機。
- **可能造成的影響**：操作中斷後無法復原、必須重整瀏覽器並流失尚未提交的選圖狀態。
- **建議改善方式**：`useStream` 統一呼叫 `clearTimeout`；`useUploads` 改用 React Query（掛載 `BASE_KEY`）或暴露清除／失效 API 並傳遞 `AbortSignal`；對 `edits` 逐項套用 `isPreset` 驗證。
- **修正優先順序**：P2（Phase 2）

---

#### [M-12] React Workbench 互動與防護缺陷：`FolderPicker` 鍵盤可選鎖定測試集、`ImageSourcePanel` 假拖曳區、無障礙表格列與 `<MainView>` 漏 `scroll`
- **嚴重程度**：Medium（已確認 UX／安全防呆／無障礙缺陷）
- **所屬稽核面向**：6. 錯誤處理與系統可靠性 ／ 2. Clean Code
- **涉及檔案與程式碼位置**：[`workbench/src/components/FolderPicker.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/components/FolderPicker.tsx#L368-L373)、[`workbench/src/components/ImageSourcePanel.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/components/ImageSourcePanel.tsx#L65-L86)、[`workbench/src/pages/CatalogPage.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/CatalogPage.tsx#L153-L160)、[`workbench/src/pages/multi/FolderMode.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/multi/FolderMode.tsx#L268-L277)、[`workbench/src/pages/results/E1Results.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/results/E1Results.tsx#L665-L674)、[`workbench/src/pages/results/AdaptiveResults.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/results/AdaptiveResults.tsx#L326)、[`workbench/src/pages/tools/NamingPage.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/tools/NamingPage.tsx#L320)
- **實際問題說明**：(1) `FolderPicker` 滑鼠點擊會擋下 `f.locked`（測試集），但鍵盤 `ArrowDown`/`ArrowUp` 卻能選取並啟用確認按鈕；(2) `ImageSourcePanel` 標示「選擇或拖曳 JPG／PNG」卻未實作 `onDragOver`/`onDrop`，拖入圖片會直接導致瀏覽器跳離工作台；(3) 三張主資料表的 `<tr onClick>` 缺少 `tabIndex` 與鍵盤事件；(4) `AdaptiveResults` 與 `NamingPage` 的 `<MainView>` 漏加 `scroll`，長表格會將工具列捲出視窗。
- **為什麼這是一個問題**：破壞前端測試集防護一致體驗、造成意外跳頁與鍵盤操作不可用。
- **可能造成的影響**：操作中斷、版面錯位與無障礙不合規。
- **建議改善方式**：`FolderList` 鍵盤移動時跳過或停用確認 `locked` 資料夾；為 `ImageSourcePanel` 補上拖曳處理；為表格列改用 `<button>` 或 `tabIndex={0}`＋`onKeyDown`；補齊 `<MainView scroll>`。
- **修正優先順序**：P2（Phase 2–4）

---

#### [M-13] React Workbench 過大元件、`FreeJson` 14 處無驗證強制轉型、缺 E2E 覆蓋與 `HydrateFallback`
- **嚴重程度**：Medium（已確認維護性與測試缺口）
- **所屬稽核面向**：2. Clean Code ／ 5. API 與前後端溝通 ／ 8. 測試與品質保證
- **涉及檔案與程式碼位置**：[`workbench/src/pages/multi/SweepMode.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/multi/SweepMode.tsx)（1,130 行）、[`workbench/src/pages/arch/Inspector.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/arch/Inspector.tsx)（771 行）、[`workbench/src/pages/results/bestflow/ResultStep.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/results/bestflow/ResultStep.tsx)（745 行）、[`workbench/src/App.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/App.tsx#L31-L121)、`workbench/e2e/`
- **實際問題說明**：多個頁面與檢視器超過 600–1,130 行；7 個檔案共 14 處將 `FreeJson` 以 `as unknown as` 強轉型且無執行期防禦；懶載入路由缺 `HydrateFallback` 造成所有頁面測試輸出警告；`/m3/catalog` 與 `/m1/results/adaptive` 缺少 `workbench/CLAUDE.md` 規定的 Playwright E2E 冒煙測試。
- **為什麼這是一個問題**：大檔難以維護、後端欄位微調不會觸發編譯錯誤而於執行期爆錯、新頁面缺乏端到端回歸護欄。
- **可能造成的影響**：長期維護與重構風險升高。
- **建議改善方式**：逐步拆分 `SweepMode`（依 target 拆分）與 `Inspector`；將穩定回傳結構升格至 `openapi/workbench.yaml`（或加入輕量 runtime guard）；補齊 `HydrateFallback` 與兩支 E2E 冒煙測試。
- **修正優先順序**：P2（Phase 2–3）

---

#### [M-14] Flutter 依賴鎖定不當（`material_ui: any`、SDK 約束不一致）與 `ApiConfig`/`ApiClient` 邊界缺陷
- **嚴重程度**：Medium（已確認依賴與可靠度缺陷）
- **所屬稽核面向**：12. 套件與依賴管理 ／ 6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`app/pubspec.yaml`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/pubspec.yaml#L21-L40)、[`app/lib/core/api/api_config.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/core/api/api_config.dart#L20-L26)、[`app/lib/core/api/api_client.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/core/api/api_client.dart#L13-L74)
- **實際問題說明**：(1) `pubspec.yaml:40` 寫成 `material_ui: any`，且 `sdk: ^3.11.0` 與 lock 的 `dart >=3.13.0`／`flutter >=3.47.0` 脫節；(2) `isValidApiBaseUrl` 允許 query/fragment/userinfo，搭配 `Uri.parse('$baseUrl$normalizedPath')` 字串拼接會破壞路徑；(3) `ApiClient.getText` 未捕獲 `utf8.decode` 的 `FormatException`，網路錯誤直接暴露原始 `e.toString()` 給終端使用者，且未提供 `close()` 釋放內部預設 `http.Client`。
- **為什麼這是一個問題**：`any` 可能在下次升級引入破壞性更新；非預期網路或 Captive Portal 回應會讓 `healthCheckProvider` 崩潰並洩漏底層 socket 例外。
- **可能造成的影響**：建置不穩定、App 錯誤體驗不佳與 HTTP 連線洩漏。
- **建議改善方式**：鎖定 `material_ui: ^1.14.0` 並對齊 `environment` 約束；嚴格過濾 URL query/fragment/userinfo 並以 `Uri` 路徑組裝；包裝 `utf8.decode` 與網路錯誤訊息，並實作 `ApiClient.close()`。
- **修正優先順序**：P2（Phase 2–3）

---

#### [M-15] Flutter 架構分層耦合、死控制項、API 解析寬鬆與表單驗證規格落差
- **嚴重程度**：Medium（已確認架構／規格／清潔度缺陷）
- **所屬稽核面向**：1. 專案結構與架構設計 ／ 3. SOLID ／ 5. API 與前後端溝通
- **涉及檔案與程式碼位置**：[`app/lib/features/scan/presentation/coldstart_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/scan/presentation/coldstart_page.dart#L4-L24)、[`app/lib/features/diary/presentation/diary_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/diary/presentation/diary_page.dart#L4)、[`app/lib/features/insights/presentation/insights_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/insights/presentation/insights_page.dart#L4)、[`app/lib/features/profile/presentation/profile_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/profile/presentation/profile_page.dart#L6)、[`app/lib/features/scan/data/http_product_repository.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/scan/data/http_product_repository.dart#L55-L108)
- **實際問題說明**：(1) 四個 feature 的 presentation 層直接匯入具體 `data/fake_*_repository.dart`（違反 DIP）；(2) `ColdStartPage` 宣告了未使用的 `_servingsPerPackageController` 與 `_netContentController`；(3) `ColdStartPage` 接受 `serving_size=0` 與無上限位數、未驗證 GTIN，與 Go `coldstart/validate.go` 規則不符；(4) `parseProductJson` 允許必填字串為空字串且未將 `content_unit` 解析為嚴格列舉（非 `ml` 一律靜默當 `g`）。
- **為什麼這是一個問題**：抽換真實 API 時須改動所有畫面檔，且前後端驗證與單位處理不一致會導致大量 400 或錯誤顯示。
- **可能造成的影響**：行動端串接後端階段的重工成本與單位顯示錯誤風險。
- **建議改善方式**：將 Provider 抽至 `presentation/*_providers.dart`（或 DI 檔）解除 UI 對 `fake_*` 的直接依賴；移除或實作兩個未綁定欄位；將 `content_unit` 改為 `enum` 並對齊後端數值上下限。
- **修正優先順序**：P2（Phase 2）

---

#### [M-16] 意外提交至 Git 的二進位測試產物（`ai/_photos_a.png/clean_0.png`）
- **嚴重程度**：Medium（已確認版本控制汙染）
- **所屬稽核面向**：9. Git 與版本控制
- **涉及檔案與程式碼位置**：[`ai/_photos_a.png/clean_0.png`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/_photos_a.png/clean_0.png)（commit `1df46d10`，27,179 bytes）
- **實際問題說明**：修補路徑清理測試時產生的暫存影像與資料夾被意外 `git add` 提交並留在 `ai/` 根目錄下，無任何程式碼引用。
- **為什麼這是一個問題**：汙染服務根目錄與 Git 儲存庫。
- **可能造成的影響**：混淆新進成員並增加儲存庫雜訊。
- **建議改善方式**：於 Phase 2 執行 `git rm ai/_photos_a.png/clean_0.png` 移除。
- **修正優先順序**：P2（Phase 2）

---

### Low（低嚴重程度 — 10 項）

---

#### [L-01] Git 本機分支囤積（47 條已合併舊分支）與 `.github/CODEOWNERS` 佔位帳號
- **嚴重程度**：Low
- **所屬稽核面向**：9. Git 與版本控制 ／ 11. 文件與開發規範
- **涉及檔案與程式碼位置**：[`.github/CODEOWNERS`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/.github/CODEOWNERS#L4-L15)、本機 Git 分支表（49 條分支中 47 條已合併、1 條未合併 `docs/m2-task-draft`）
- **實際問題說明**：`CODEOWNERS` 仍寫 `@member-a`～`@member-d`，且本地留存大量已合併短命分支。
- **為什麼這是一個問題**：無法自動觸發跨服務審查指派；過多陳舊分支易導致切錯分支。
- **可能造成的影響**：規格／migration PR 漏審風險上升。
- **建議改善方式**：替換為實際團隊 GitHub 帳號；定期清理已合併本機分支並確認 `docs/m2-task-draft` 是否廢棄。
- **修正優先順序**：P3（Phase 4）

---

#### [L-02] Go 契約與可靠性微調：`appapi` 5xx 缺 `request_id`、SSE 中途錯誤未記日誌、`wbuser` 無換行 stdin 失敗、`pgxpool` 預設設定
- **嚴重程度**：Low
- **所屬稽核面向**：5. API 與前後端溝通 ／ 6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`api/internal/appapi/handler.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/appapi/handler.go#L195-L201)、[`api/internal/workbench/stream.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/workbench/stream.go#L296-L312)、[`api/cmd/wbuser/main.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/cmd/wbuser/main.go#L81-L84)、[`api/internal/pgstore/pgstore.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/pgstore/pgstore.go#L24)、[`api/go.mod`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/go.mod#L1)
- **實際問題說明**：`appapi` 5xx 回應未帶 `request_id`；SSE 中途失敗未記 slog 且未防換行字元；`wbuser` 透過 pipe 輸入無尾隨 `\n` 密碼時會因 `io.EOF` 報錯；`pgxpool` 未顯式調校連線上限；`go.mod` 仍用佔位模組路徑 `github.com/your-org/diet-app/api`。
- **為什麼這是一個問題**：影響維運可追蹤性、CLI 腳本化與高併發連線控管。
- **可能造成的影響**：線上除錯不便與極端情境下 CLI 失敗。
- **建議改善方式**：於 `appapi` 5xx 補上 `request_id`；SSE 中途錯誤記 `slog.ErrorContext` 並確保單行 JSON；`wbuser` 允許 `io.EOF` 且 `len(line) > 0`；顯式設定 `pgxpool.Config`；確認正式 org 名稱後調整 module path。
- **修正優先順序**：P3（Phase 3–4）

---

#### [L-03] Go 與 Python 局部 DRY 重複、錯誤包裝不一致與大型檔案拆分
- **嚴重程度**：Low
- **所屬稽核面向**：2. Clean Code 與程式碼品質
- **涉及檔案與程式碼位置**：[`api/internal/product/item.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/product/item.go#L123-L218)、[`api/internal/product/fda/parse.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/product/fda/parse.go#L487-L504)、[`api/internal/pgstore/coldstart.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/pgstore/coldstart.go#L129-L135)、[`api/internal/coldstart/prefill.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/coldstart/prefill.go#L175-L235)、[`ai/src/dietai/preprocess/config.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/preprocess/config.py)（1,431 行）
- **實際問題說明**：多處小型工具函式重複（`decimalGreaterThan100`/`deref`/`uuidPattern`/`_ms_since`/`_by_level`/`_natural_key`/`pct()`）；`pgstore/coldstart.go` 與 `auth.go` 未用 `fmt.Errorf("...: %w", err)` 包裝驅動錯誤；`coldstart/prefill.go` `dropPrefill` 在迴圈內重複 JSON marshal/unmarshal；Python `devtools/*_eval.py` 使用中文 dict 鍵並跨模組匯入私有 `_` 函式。
- **為什麼這是一個問題**：增加修改同步成本與閱讀負擔。
- **可能造成的影響**：長期維護摩擦與細微行為分歧（例如 `uuidPattern` 大小寫不一致、`pgstore/items.go` Unicode `lower()` 與 Go ASCII `NormalizeAlias` 差異）。
- **建議改善方式**：抽離共用小工具、統一錯誤包裝、在既有修改時順勢拆分超大設定模組。
- **修正優先順序**：P3（Phase 4）

---

#### [L-04] Python 驗證規則歸屬模糊、生產碼含 `assert`、`TestSplitHashes` 持鎖掃碟與內部細節外露
- **嚴重程度**：Low
- **所屬稽核面向**：6. 錯誤處理與系統可靠性 ／ 10. 效能與資源管理
- **涉及檔案與程式碼位置**：[`ai/src/dietai/label_parsing/validation.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/label_parsing/validation.py#L53-L60)、[`ai/src/dietai/devtools/split_guard.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/devtools/split_guard.py#L66-L92)、[`ai/src/dietai/server/rpc.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/server/rpc.py#L92)、[`ai/src/dietai/adapters/ocr/paddle.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/adapters/ocr/paddle.py#L173-L192)、[`ai/src/dietai/domain/nutrition_label.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/domain/nutrition_label.py#L6-L27)
- **實際問題說明**：(1) `validate()` 對 `per_serving` 與 `per_100g` 產出同名 `rule` 字串，呼叫端無從分辨是哪一欄失敗；(2) `paddle.py`/`app.py`/`workbench.py` 存在生產期 `assert`（`-O` 模式下會失效）；(3) `TestSplitHashes.check()` 每次上傳持鎖遞迴 `os.walk`；(4) `rpc.py:92` 與 `workbench.py:114` 直接回傳原始例外字串；(5) `NutritionLabel` 未設 `frozen=True, extra="forbid"`。
- **為什麼這是一個問題**：影響除錯清晰度、上傳延遲與安全衛生。
- **可能造成的影響**：標示檢查提示不清；大型資料集上傳變慢；非預期例外字串外露。
- **建議改善方式**：將生產 `assert` 改為顯式檢查；`TestSplitHashes` 改為定期或 mtime 增量刷新；非 dev 模式隱藏原始例外細節；`NutritionLabel` 補齊 `ConfigDict(frozen=True, extra="forbid")`。
- **修正優先順序**：P3（Phase 4）

---

#### [L-05] React 19 純度違規與本地安全／效能細節（`useLastDefined`、`ServiceStatus` 輪詢、隱藏 `<StaticDiagram>` 與 CSV 公式注入）
- **嚴重程度**：Low
- **所屬稽核面向**：10. 效能與資源管理 ／ 7. 安全性 ／ 2. Clean Code
- **涉及檔案與程式碼位置**：[`workbench/src/hooks/useLastDefined.ts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/hooks/useLastDefined.ts#L4-L8)、[`workbench/src/pages/results/bestflow/items.ts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/results/bestflow/items.ts#L47-L57)、[`workbench/src/components/layout/AppShell.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/components/layout/AppShell.tsx#L127)、[`workbench/src/pages/arch/ArchEditorPage.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/arch/ArchEditorPage.tsx#L155-L450)、[`workbench/src/pages/multi/FolderMode.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/multi/FolderMode.tsx#L120-L157)、[`workbench/scripts/dev.mjs`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/scripts/dev.mjs#L23-L264)
- **實際問題說明**：`useLastDefined` 於 render 階段直接寫入 `ref.current`；`useItems` 在狀態更新器內執行 `URL.revokeObjectURL`；`ServiceStatus` 每 15 秒拉取完整 `config-schemas`；編輯架構圖時隱藏匯出用 `<StaticDiagram>` 每幀重算連線；`FolderMode` 匯出 CSV 未防範 `=+-@` 公式注入且 `events` 篩選缺 `useMemo`；`dev.mjs` 未驗證 `API_PORT`/`WEB_PORT` 為純數字即傳入 Windows `cmd /c start`。
- **為什麼這是一個問題**：違反 React 19 並發渲染純度，造成不必要的 CPU／網路開銷與小幅本地安全風險。
- **可能造成的影響**：StrictMode 副作用異常、編輯器拖曳掉幀、Excel 開啟匯出 CSV 觸發公式。
- **建議改善方式**：改用 `useEffect` 更新 ref 與釋放 ObjectURL；健康檢查改打 `/healthz` 或共用 `config-schemas` 快取；按需掛載匯出用 SVG；驗證 port 為 `/^\d+$/`；CSV 欄位開頭含公式字元時補前置單引號。
- **修正優先順序**：P3（Phase 4）

---

#### [L-06] Workbench 邊界瑕疵：`ArchEditorPage` 未編碼 URL 參數、`ProblemPanel` 核取框殘留、登出失敗靜默、樣式規範微偏離
- **嚴重程度**：Low
- **所屬稽核面向**：2. Clean Code ／ 6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`workbench/src/pages/arch/ArchEditorPage.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/arch/ArchEditorPage.tsx#L155)、[`workbench/src/pages/SubmissionPage.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/SubmissionPage.tsx#L552)、[`workbench/src/components/layout/AppShell.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/components/layout/AppShell.tsx#L172)、[`workbench/src/pages/HomePage.tsx`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/workbench/src/pages/HomePage.tsx#L77)
- **實際問題說明**：`ArchEditorPage.done()` 未對 `diagram.id` 執行 `encodeURIComponent` 且 `setTimeout` 未於卸載清理；`SubmissionPage` 連續出現兩次 422 時 `accepted` 勾選狀態未重置；`UserMenu` 登出錯誤靜默吞掉；`HomePage` 仍寫死 `"模組一"`；少數元件使用 `rounded-full` 偏離 `workbench/CLAUDE.md` 圓角規範。
- **為什麼這是一個問題**：特定邊界操作下會出現非預期 UI 狀態或無聲失敗。
- **可能造成的影響**：輕微使用體驗與規範一致性問題。
- **建議改善方式**：補上 `encodeURIComponent`、於 `problem` 變更時重置 `accepted`、顯示登出錯誤提示、更新 `HomePage` 文案。
- **修正優先順序**：P3（Phase 4）

---

#### [L-07] Flutter 測試覆蓋不足、缺少值相等性、跨模組多餘匯入、`cupertino_icons` 未使用與 `analysis_options` 嚴格度
- **嚴重程度**：Low
- **所屬稽核面向**：8. 測試與品質保證 ／ 2. Clean Code ／ 12. 套件與依賴管理
- **涉及檔案與程式碼位置**：[`app/analysis_options.yaml`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/analysis_options.yaml)、[`app/pubspec.yaml`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/pubspec.yaml#L35)、[`app/lib/features/profile/presentation/profile_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/profile/presentation/profile_page.dart#L5)、[`app/lib/features/scan/presentation/coldstart_page.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/features/scan/presentation/coldstart_page.dart#L239-L242)、`app/test/`
- **實際問題說明**：(1) `analysis_options.yaml` 未啟用 `strict-casts`/`strict-inference`/`unawaited_futures`（若啟用即可在編譯期抓出 H-11/H-12）；(2) `cupertino_icons` 未使用；(3) `ProfilePage` 多餘匯入 `scan_providers.dart`；(4) Domain 模型與 State 未實作 `==`/`hashCode`；(5) `ColdStartPage` 送審成功卡片插在清單最頂端但未自動捲動或跳 SnackBar；(6) `BarcodeScannerPage`／`BarcodeLookupNotifier`／`ApiClient` 錯誤邊界缺乏測試。
- **為什麼這是一個問題**：降低重構安全性、增加不必要重建與測試盲點。
- **可能造成的影響**：日後擴充行動端功能時較難防範回歸錯誤。
- **建議改善方式**：開啟 Dart 嚴格模式與 `unawaited_futures`；移除未使用的 `cupertino_icons`；補齊核心單元／元件測試；為送審成功加上捲動或 SnackBar 回饋。
- **修正優先順序**：P3（Phase 3–4）

---

#### [L-08] PowerShell 安裝腳本與研究腳本細微缺陷
- **嚴重程度**：Low
- **所屬稽核面向**：6. 錯誤處理與系統可靠性
- **涉及檔案與程式碼位置**：[`scripts/setup-dev.ps1`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/scripts/setup-dev.ps1#L59-L64)、[`scripts/install-codebase-memory.ps1`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/scripts/install-codebase-memory.ps1#L64-L67)、[`research/experiments/e1_barcode/make_variants.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/research/experiments/e1_barcode/make_variants.py#L70)、[`research/experiments/e3_invoice_qr/make_synthetic.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/research/experiments/e3_invoice_qr/make_synthetic.py#L50)、[`ai/src/dietai/evaluation/barcode.py`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/ai/src/dietai/evaluation/barcode.py#L899-L903)
- **實際問題說明**：(1) 全新 Windows 使用者若尚未建立 User `Path` 環境變數，`Add-UserPath` 呼叫 `$user.TrimEnd(';')` 會拋出 null 參考例外；(2) `Invoke-WebRequest` 下載中斷未清理 `.download` 暫存檔；(3) 兩支研究腳本 `manifest.open()` 未使用 `with` 關閉檔案；(4) `_git_info` 呼叫 `subprocess.run(["git", ...])` 無 timeout；(5) `ai/pyproject.toml` mypy 清單漏列 `e2_label` 與 `e3_invoice_qr`。
- **為什麼這是一個問題**：影響新成員一鍵安裝成功率與腳本健壯性。
- **可能造成的影響**：首次環境建置失敗或檔案控制代碼外洩。
- **建議改善方式**：處理 `$user` 為空情境、加 `try/finally` 清理暫存檔、補 `with` 與 `timeout=10`、將 `e2_label`/`e3_invoice_qr` 納入 mypy。
- **修正優先順序**：P3（Phase 4）

---

#### [L-09] 文件與組態漂移（`sqlc` 殘留、`Makefile` 漏 `app/`、`app/README.md` 範本、佔位 Android ID）
- **嚴重程度**：Low
- **所屬稽核面向**：11. 文件與開發規範
- **涉及檔案與程式碼位置**：[`api/CLAUDE.md`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/CLAUDE.md#L25)、[`Makefile`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/Makefile#L48-L95)、[`app/README.md`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/README.md)、[`app/android/app/build.gradle.kts`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/android/app/build.gradle.kts#L10-L24)
- **實際問題說明**：`api/CLAUDE.md` 與 `Makefile` 仍引用未實際使用的 `sqlc`；`Makefile` `test`/`lint` 漏掉 `app/`；`app/README.md` 未更新；Android `applicationId` 仍為 `tw.edu.yourschool.diet_app`。
- **為什麼這是一個問題**：文件與實作不一致容易誤導新組員與 AI 工具。
- **可能造成的影響**：新人上手困惑與本地檢查漏跑 Flutter 測試。
- **建議改善方式**：同步清理過時敘述，於 `Makefile` 補上 `test-app`/`lint-app`（若本機有 Flutter 時可執行），補寫 `app/README.md`。
- **修正優先順序**：P3（Phase 4）

---

#### [L-10] Migration 測試與 `cmd/wbuser` 測試缺口
- **嚴重程度**：Low
- **所屬稽核面向**：8. 測試與品質保證 ／ 4. 資料庫設計與資料管理
- **涉及檔案與程式碼位置**：[`api/cmd/wbuser/main.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/cmd/wbuser/main.go)、[`db/migrations/000001_init.down.sql`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/db/migrations/000001_init.down.sql)、[`db/migrations/000002_coldstart.down.sql`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/db/migrations/000002_coldstart.down.sql)
- **實際問題說明**：`cmd/wbuser` 覆蓋率 0.0%（無測試檔）；`000001` 與 `000002` 的 `.down.sql` 未納入 CI 回滾驗證（僅測了 `000003` 與 `000004`）。
- **為什麼這是一個問題**：帳號管理工具與早期 migration 回滾路徑缺乏自動化保證。
- **可能造成的影響**：未來修改帳號流程或需回滾資料庫時存在潛在失敗風險。
- **建議改善方式**：為 `cmd/wbuser` 補上單元測試（含無換行 stdin），並於 `pgstore` 測試全套 `up → down → up` 往復驗證。
- **修正優先順序**：P3（Phase 3）

---

### Info（建議性改善 — 4 項）

---

#### [I-01] Flutter `IndexedStack` 啟動即建構四分頁（未來接真實 API 之效能預警）
- **嚴重程度**：Info
- **所屬稽核面向**：10. 效能與資源管理
- **涉及檔案與程式碼位置**：[`app/lib/app.dart`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/lib/app.dart#L51)
- **實際問題說明**：目前四個分頁使用假資料無影響，但日後接上真實 API 後，App 一啟動就會對尚未點開的分頁同時發出 4 個請求。
- **為什麼這是一個問題**：提前規畫可避免上線後首頁冷啟動併發尖峰。
- **可能造成的影響**：不必要的行動網路流量與後端負載。
- **建議改善方式**：改為首次切換分頁時延遲載入，並將 `DiaryPage` 改為 `ListView.builder`。
- **修正優先順序**：P4（Phase 4）

---

#### [I-02] Go 正式與開發邊界解耦：`Preprocessor` 遷移與未註冊 `InfoService` 清理
- **嚴重程度**：Info
- **所屬稽核面向**：1. 專案結構與架構設計
- **涉及檔案與程式碼位置**：[`api/internal/workbench/preprocessor.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/workbench/preprocessor.go)、[`proto/dietai/v1/health.proto`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/proto/dietai/v1/health.proto)
- **實際問題說明**：正式冷啟動依賴 `workbench.NewPreprocessor`；`InfoService` proto 已產生程式碼但 Go/Python 兩端皆未實作或註冊。
- **為什麼這是一個問題**：長期會模糊正式 API 與開發工具套件的職責界線。
- **可能造成的影響**：閱讀與打包邊界較不直覺。
- **建議改善方式**：未來可將 `Preprocessor` 移至 `internal/platform/aiclient` 或 `internal/coldstart` 轉接層，並決定實作或移除 `health.proto`。
- **修正優先順序**：P4（Phase 4）

---

#### [I-03] 跨服務規格預先對齊：發票 QR Raw Bytes、APP OpenAPI Codegen 與雙語標籤細節
- **嚴重程度**：Info
- **所屬稽核面向**：5. API 與前後端溝通 ／ 11. 文件與開發規範
- **涉及檔案與程式碼位置**：[`app/CLAUDE.md`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/app/CLAUDE.md#L30)、[`openapi/openapi.yaml`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/openapi/openapi.yaml#L222-L233)
- **實際問題說明**：`app/CLAUDE.md` 要求電子發票 QR 以 raw bytes 傳後端，但 `openapi.yaml` 目前定義為 `string`；另 APP 尚未引入 `openapi-generator`（`Makefile:95` TODO），且少數 badge 標籤僅有中文未附英文。
- **為什麼這是一個問題**：在啟動 Phase 3 電子發票或擴大 APP API 前對齊，可避免重複重構。
- **可能造成的影響**：未來開發電子發票功能時需額外調整契約。
- **建議改善方式**：啟動發票實作前先由人修訂 `openapi.yaml`；待 APP 端點增多時再評估啟用 `openapi-generator`（目前僅 2 個端點，手寫 DTO 屬合理權衡）。
- **修正優先順序**：P4（Phase 4）

---

#### [I-04] 工作台團隊權限模型與線上維運文件規劃
- **嚴重程度**：Info
- **所屬稽核面向**：7. 安全性 ／ 11. 文件與開發規範
- **涉及檔案與程式碼位置**：[`api/internal/workbench/coldstart_handler.go`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/api/internal/workbench/coldstart_handler.go)、[`docs/adr/0003-workbench-react-go.md`](file:///c:/Users/gino9/OneDrive/Desktop/diet-app/docs/adr/0003-workbench-react-go.md#L63)
- **實際問題說明**：目前任一已登入組員皆可審核／確認自己或他人的冷啟動草稿及刪除手動別名；正式部署、HTTPS/HSTS、DB 備份還原與監控告警文件尚未補齊。
- **為什麼這是一個問題**：小團隊內部協作階段合理，但進入產品化或多角色外部營運前須明文化權限邊界與維運手冊。
- **可能造成的影響**：對外營運前若未補齊，將增加維運風險與資料誤操作機率。
- **建議改善方式**：於產品化前建立 `docs/deployment.md`（含反向代理 TLS、安全標頭、`pg_dump` 排程、演練流程）並評估是否需要審核者角色分離。
- **修正優先順序**：P4（Phase 4）

---

## 7. Technical Debt（技術債分析）

| 技術債項目 | 類型 | 累積成因 | 未來維護成本與風險 |
| --- | --- | --- | --- |
| **前端 Node 24 測試不相容與 19 項 npm 漏洞** | 依賴與環境債 | 嚴格鎖死套件版本但未設定 `engines.node` 且尚未建立定期依賴升級節奏 | 隨 Node LTS 演進與 CVE 增加，本地測試失效與升級跨度越大（breaking changes 成本升高） |
| **Python 無 Lockfile 且 Dockerfile 缺 OCR 依賴** | 建置與部署債 | 本機開發仰賴 `setup-dev.ps1` 與 `.venv-paddle`，Docker 映像未同步更新 | 每次正式部署或跨平台驗證都將遇「本機可跑、容器不能跑」與不可重現的套件升級故障 |
| **Workbench 14 處 `FreeJson` 強轉與超大元件檔** | 架構與可維護債 | 實驗工具迭代快速，前期刻意保留彈性 JSON 避免頻繁改規格 | 後端調整欄位將直接引發前端白屏（因無 `ErrorBoundary`），且 1,130 行元件修改極易產生副作用 |
| **PostgreSQL 搜尋與匯入無索引路徑** | 資料庫效能債 | 目前僅 ~2,100 筆食藥署資料與少量冷啟動產品，全表掃描延遲尚未顯現 | 當商品庫成長至數萬筆並開放 APP 搜尋時，將出現明顯查詢延遲與匯入鎖表逾時 |
| **Flutter 初期骨架未建立統一 DI 與錯誤處理模式** | 行動端基礎債 | 模組剛起步，先以 `Fake*Repository` 與 `setState` 快速驗證 UI | 若在 4 個模組陸續串接真實 API 前未統一 `Notifier`、錯誤邊界與驗證規則，重工幅度將倍增 |
| **多語測試覆蓋率與 CVE 掃描尚未進 CI 門檻** | QA 自動化債 | CI 著重「跑過測試與 lint」，尚未接入 `govulncheck`/`pip-audit`/`npm audit` 與覆蓋率報表 | 資安漏洞與新模組測試漏網只能靠人工定期審查發現，無法在 PR 階段自動攔截 |

---

## 8. Improvement Roadmap（分階段改善計畫）

### Phase 1：Critical / High 問題（優先修正）

| 項目 | 對應問題 | 預期效益 | 影響範圍 | 修改風險 |
| --- | --- | --- | --- | --- |
| **Go 安全邊界修補**：限制 `multipart/` 32 MB 僅適用上傳端點；`Preprocessor` 遮蔽 5xx 原文改記 slog；Auth 加 per-IP 限流與防全域鎖死 | H-01, H-02, H-03 | 消除已確認 DoS 與正式路徑內部資訊外洩，完全恢復符合 `api/CLAUDE.md` | `api/internal/auth/`、`api/internal/workbench/` | **中**（Auth 限流邏輯須附高併發單元測試避免誤鎖合法登入） |
| **開發環境與檔案安全修補**：`dev.mjs` 隔離父 Shell `DATABASE_URL`；`undo_renames` 加路徑邊界；Python 拒絕非 loopback 開 dev tools | H-04, H-05 | 守住規則 2（Python 唯讀）並阻斷任意檔案改名與誤暴露風險 | `workbench/scripts/dev.mjs`、`ai/src/dietai/devtools/rename_log.py`、`server/__main__.py` | **低**（不影響正常本機開發流程） |
| **Python 核心正確性與穩定性修補**：`best_flow._judge` 改呼叫 `judge_texts`；修復 `background.py` 死鎖；修復 `PaddleEngine` 日誌環狀緩衝與 JSON 失步重啟 | H-06, H-07, H-08 | 恢復實驗評測正確性，消除串流死鎖、OCR 錯配與長駐 OOM 風險 | `ai/src/dietai/evaluation/best_flow.py`、`devtools/background.py`、`adapters/ocr/paddle.py`、`research/experiments/e2_label/run.py` | **低～中**（須補上假子行程失步與死鎖回歸測試） |
| **Workbench 當機防護、Node 相容與高危漏洞升級**：修 `parseDoc` 原型查詢；加 `ErrorBoundary`/`errorElement`；鎖 `engines.node`（或修 Node 24 測試相容）並升級 `react-router`/`vite`/`cross-spawn` | H-09, H-10 | 消除永久當機迴圈與高危 CVE，恢復本機測試可執行性 | `workbench/src/lib/arch/model.ts`、`App.tsx`、`package.json`、`package-lock.json` | **中**（套件升級須跑完整 `lint`、`typecheck`、`test` 與 `build`） |
| **Flutter 閃退、凍結與 Release 安全修補**：修 `BarcodeScannerPage` `clamp()` 與相機 Future 例外；修 `ColdStartPage` `try/catch/finally` 與 `BarcodeLookupNotifier` 競態；Release 隱藏端點切換並強制 HTTPS | H-11, H-12, H-13 | 消除已確認行動端閃退與畫面凍結，避免發佈版安全缺口 | `app/lib/features/scan/`、`profile/`、`core/api/`、`android/` | **低**（小範圍聚焦修正，易以 widget/unit test 驗證） |

### Phase 2：架構與核心程式碼品質

| 項目 | 對應問題 | 預期效益 | 影響範圍 | 修改風險 |
| --- | --- | --- | --- | --- |
| **後端併發與資料完整性修補**：`UploadImage` 加隨機 ObjectKey 與 `deleteObject` timeout；`DeleteAlias` 交易加 `FOR SHARE` 鎖；`write_truth` 改安全暫存檔＋鎖；`LockedOcr`/`CachedOcr` 順序對調＋損毀快取復原 | M-01, M-02, M-08, M-10 | 消除併發刪檔／漏刪別名／真值覆寫問題並釋放快取併發效能 | `api/internal/coldstart/`、`pgstore/items.go`、`ai/src/dietai/server/`、`adapters/ocr/`、`evaluation/best_flow.py` | **中**（須於 Postgres 整合測試驗證併發行為） |
| **資料庫查詢與索引優化**：修 `fda_import.go` `COALESCE` 索引命中、`itemRepo.Search` CTE 先 `LIMIT` 後聚合、新增 `000005` migration（須由人主導）補 FK 索引 | M-03 | 大幅降低食藥署匯入持鎖時間與搜尋延遲 | `api/internal/pgstore/`、`db/migrations/`（需人審） | **低～中**（`000005` migration 須遵循規則 3 由人主導並驗證 up/down） |
| **Go 可靠性與錯誤碼對齊**：修 `httpmw.Recover` stack trace 與串流保護；`DATABASE_URL` 未設時統一回 503；`appapi` 5xx 補 `request_id` | M-04, M-05, L-02 | 提升線上除錯能力與規格一致性 | `api/internal/platform/httpmw/`、`workbench/`、`appapi/` | **低** |
| **前端狀態與體驗修正＋移除誤提交檔案**：修 `useStream` timer、`BestFlow` 上傳快取、`flowPresets` 驗證、`FolderPicker` 鍵盤、`ImageSourcePanel` 拖曳、`<MainView scroll>`；`git rm ai/_photos_a.png/clean_0.png` | M-11, M-12, M-16 | 改善穩定性、操作體驗與 Git 整潔度 | `workbench/src/`、`ai/_photos_a.png/` | **低** |
| **Flutter 分層解耦與契約嚴格化**：解除 UI 對 `fake_*` 直接依賴、清死控制項、對齊 `content_unit` 列舉與驗證上下限、補 `ApiClient` 邊界與 `close()` | M-14, M-15 | 降低後續串接真實 API 的改動成本 | `app/lib/` | **低** |

### Phase 3：測試與安全性改善

| 項目 | 對應問題 | 預期效益 | 影響範圍 | 修改風險 |
| --- | --- | --- | --- | --- |
| **容器與依賴鎖定治理**：建立 Python lockfile；修正 `ai/Dockerfile` OCR 依賴與非 root；`api/Dockerfile` 改 `:nonroot`；鎖定 `migrate/migrate` tag；Flutter 鎖 `material_ui: ^1.14.0` 與 SDK 約束 | M-07, M-10, M-14 | 確保容器開箱可用、建置可重現與最小權限執行 | `ai/Dockerfile`、`api/Dockerfile`、`deploy/`、`ai/pyproject.toml`、`app/pubspec.yaml` | **中**（容器建置與 OCR 映像體積需實測調整） |
| **縱深防禦與資源防護**：Go 補安全標頭、`MinIO.Get`/`parseZipFile` 讀取上限；Python 補 `variants.py` `split` 驗證、設定上界、`PostgresCatalog` 連線池與逾時 | M-05, M-06, M-09 | 提升系統抗異常輸入與資源耗盡能力 | `api/internal/platform/`、`product/fda/`、`ai/src/dietai/` | **低～中** |
| **測試護欄升級**：CI 接入 `npm audit`／`govulncheck`／`pip-audit` 與覆蓋率報告；補齊 `/m3/catalog` 與 `/m1/results/adaptive` Playwright E2E、`cmd/wbuser` 測試、`000001`–`000002` down 測試、Flutter 嚴格 lint 與錯誤邊界測試 | M-13, L-07, L-10 | 將安全漏洞與回歸缺陷自動攔截在 PR 階段 | `.github/workflows/ci.yml`、`workbench/e2e/`、`api/`、`app/` | **低** |

### Phase 4：效能、文件及其他優化

| 項目 | 對應問題 | 預期效益 | 影響範圍 | 修改風險 |
| --- | --- | --- | --- | --- |
| **大型檔案漸進拆分與 DRY 收斂**：拆分 `SweepMode.tsx`、`Inspector.tsx`、`preprocess/config.py`，抽離共用 helper，將穩定 `FreeJson` 升格進 OpenAPI | M-13, L-03 | 降低認知負荷與跨檔同步成本 | `workbench/src/`、`ai/src/`、`api/internal/` | **低**（採小步漸進，不一次大重構） |
| **前端純度與微效能優化**：修 `useLastDefined`/`useItems` 純度、`ServiceStatus` 改輕量健康檢查、按需渲染匯出 SVG、無障礙表格鍵盤支援、CSV 公式中和 | M-12, L-05, L-06 | 符合 React 19 與無障礙標準，減少冗餘負載 | `workbench/src/`、`workbench/scripts/` | **低** |
| **文件與專案衛生收尾**：更新 `CODEOWNERS`、清理 47 條已合併本機分支、同步 `api/CLAUDE.md`/`Makefile`/`app/README.md`、補寫正式部署與資料庫備份還原手冊、修 PowerShell 腳本空 PATH 問題 | L-01, L-08, L-09, I-04 | 消除文件漂移，建立產品上線前的運維標準 | `.github/CODEOWNERS`、`docs/`、`Makefile`、`scripts/` | **低** |

---

## 9. Final Assessment（最終綜合評估）

1. **目前是否符合基本 Clean Code 原則？**
   **大致符合（部分需改善）。** 各語言皆具備嚴格靜態分析（`mypy --strict`、`go vet`、`eslint`、`flutter analyze` 均零錯誤），命名清楚、核心層純淨且無過度抽象。但在部分核心頁面與設定檔（600–1,431 行）、局部 DRY 重複、以及新建立的 Flutter 頁面死控制項上仍有整理空間。

2. **是否符合基本軟體工程要求？**
   **符合架構與流程要求，但可靠性與依賴治理尚有缺口。** 專案在規格驅動開發、CI 護欄、ADR 決策紀錄與資料庫契約隔離上表現突出；惟在 Node 24 測試相容性、19 項 npm 漏洞、Python lockfile 與容器執行可用性、以及數個已確認的併發／例外處理缺陷補齊前，尚未達嚴格的生產就緒標準。

3. **是否具備良好的可維護性？**
   **具備良好基礎。** 文件（`CLAUDE.md`、`module-map.md`、ADR、審查紀錄）完整度遠超平均水準，模組邊界清晰，且沒有循環依賴與無謂抽象層。只要按部就班拆分少數超長檔案並補齊 `ErrorBoundary` 與回歸測試，長期維護成本可控。

4. **是否具備良好的可擴充性？**
   **具備良好可擴充性。** 模組四（LLM 辨識校正）與模組五（缺口與建議）已在目錄結構、資料庫（`pgvector`、`jobs`）與 gRPC／OpenAPI 契約中預留清晰掛載點，不須推倒既有架構即可演進；但資料庫搜尋索引與 Python DB 連線池需在資料量與流量成長前先到位。

5. **是否適合進一步產品化？**
   **架構方向適合，但須先完成 Phase 1 與部分 Phase 3 後再對外試營運。** 特別是 Go 認證／本文上限與錯誤遮蔽、Flutter Release 安全設定、容器化 OCR 可用性、npm 漏洞升級、以及正式環境 TLS／資料庫備份還原 SOP，皆為對外產品化前的必要門檻。

6. **最優先應改善的五個問題是什麼？**
   1. **Go 正式 API 安全防護缺口（[H-01](#h-01-go-認證模組全域登入鎖定-dos-風險maxtrackedusernames-耗盡取消計次無-ip-限流)＋[H-02](#h-02-go-workbench-json-端點-1-mb-本文上限可透過偽造-content-type-multipart-繞過至-32-mb)＋[H-03](#h-03-正式冷啟動路徑-preprocessorpreprocess-洩漏內部錯誤原文並永久寫入資料庫)）**：封堵認證全域鎖定 DoS、JSON 32 MB 繞過與冷啟動內部錯誤外洩。
   2. **Python 服務穩定性與核心正確性缺陷（[H-06](#h-06-python-evaluationbest_flowpy-_judge-將多條碼歧義誤判為-correct)＋[H-07](#h-07-python-devtoolsbackgroundpy-progress_events-在-discard-失敗時永久死鎖)＋[H-08](#h-08-python-paddleengine-暫存日誌無限成長oom-風險與-jsonloads-協定失步)）**：修正多條碼誤判、背景任務死鎖與 PaddleOCR 子行程日誌洩漏／協定失步。
   3. **Workbench 測試環境相容性、高危套件漏洞與防當機護欄（[H-09](#h-09-react-workbench-parsedoc-原型屬性查找造成永久當機迴圈且全站無-errorboundary)＋[H-10](#h-10-react-workbench-測試於-nodejs-24-下全面失敗125267且-npm-audit-檢出-19-項已知漏洞)）**：恢復本地測試可執行性、升級含 Critical/High 漏洞之套件、修復 `parseDoc` 原型查詢並加上全站 `ErrorBoundary`。
   4. **開發／檔案安全邊界修補（[H-04](#h-04-workbenchscriptsdevmjs-可能將寫入權限-database_url-洩漏給-python-服務違反規則-2)＋[H-05](#h-05-python-undo_renames-未限制路徑邊界任意檔案改名風險且開發模式未防範非-loopback-綁定)）**：杜絕 `dev.mjs` 將寫入型 `DATABASE_URL` 洩漏給 Python，並限制 `undo_renames` 路徑範圍與非 loopback 開發模式啟動。
   5. **Flutter 行動端已確認閃退、凍結與 Release 安全修補（[H-11](#h-11-flutter-coldstartpage-非同步未捕獲例外凍結介面且-barcodelookupnotifier-存在競態覆寫與缺少-refmounted-防護)＋[H-12](#h-12-flutter-barcodescannerpage-在狹窄視窗下-clamp-必然閃退且相機控制-future-未處理例外)＋[H-13](#h-13-flutter-release-建置暴露執行期任意-http-端點切換明文預設值與-debug-key-簽署)）**：修復 `clamp()` 閃退、未捕獲例外凍結畫面、查詢競態以及 Release 版明文 HTTP 與簽署設定。

---

> [!IMPORTANT]
> **Phase 1 稽核已完成，未修改任何專案原始碼。** 請審閱本報告並確認優先處理範圍；待您明確授權後，才會進入 **Phase 2（小範圍、漸進式修正與回歸測試）**。
