# 軟體工程品質與 Clean Code 全面稽核報告（Phase 1：Audit Only）

- **稽核日期**：2026-12-30
- **稽核對象**：`c:\Users\User\diet-app`（分支 `feat/m4-phase6-catalog-diary-sse`，Commit `9f0d741`）
- **稽核範圍**：`api/`（Go 主伺服器）、`ai/`（Python 外掛服務）、`app/`（Flutter APP）、`workbench/`（React 開發工作台）、`db/`（PostgreSQL Migrations）、`openapi/`、`proto/`、`deploy/`、`research/`、`.github/`、`docs/`
- **稽核階段**：**Phase 1（僅檢查與分析，未修改任何專案原始碼、設定、資料庫或 Git 歷史）**

---

## 1. Executive Summary

### 專案整體品質評估
本專案是一個架構規劃相當清晰、工程紀律明顯高於一般專題／初期產品水準的多服務單一倉儲（Monorepo）系統。團隊已建立明確的「不可違反規則」（根目錄與各服務 `CLAUDE.md`）、規格優先流程（OpenAPI 3.1 + Protobuf/Buf）、架構決策紀錄（ADR），並實際貫徹「營養數值由確定性程式計算」、「Go 為資料庫唯一寫入者」、「Python 唯讀視圖隔離」、「LLM 金鑰不進入 APP 與 Go」等核心防線。靜態檢查工具鏈（`gofmt`、`go vet`、`ruff`、`mypy`、ESLint、Prettier、`tsc`、`buf lint`）在本次實測中全數零錯誤通過。

然而，在最新納入的模組四（食物辨識、非同步任務、SSE 推播、飲食紀錄 CRUD 與 Flutter APP 頁面）與容器部署層中，仍存在 **1 項 Critical** 與 **12 項 High** 級別的實作與營運風險，主要集中在：
1. **可靠性與資源生命週期**：Flutter 對話框關閉動畫期間提前 `dispose()` `TextEditingController`（崩潰風險）；Go `job.Service` 優雅停機逾時與孤兒 `running` 任務；Flutter SSE 無讀取逾時、離頁未取消訂閱且缺少前景補齊；Python `PostgresPortionStore` 遇 SQL `NULL` 拋出 `InvalidOperation`。
2. **安全性與部署加固**：Go `appapi` 認證採用 fail-open 白名單（漏列即公開）；Python gRPC/LiteLLM/PaddleOCR 直接外洩底層例外細節；Flutter Release 預設明文位址、debug 簽章與開放任意本機路徑讀檔；`api/Dockerfile` 與 `ai/Dockerfile` 以 `root` 執行且 `ai/Dockerfile` 缺少 `libzbar0`。
3. **可維護性與效能債**：前端與後端出現多個 800–1,400+ 行的大型單檔（`food_recognition_page.dart`、`SweepMode.tsx`、`appapi/handler.go`）；產品搜尋為全表掃描加 NFKC Regex；Python 磁碟快取無容量上限、TTL 快取有 Stampede 與鎖內重建問題。

### 整體分數
**78 / 100（尚可偏良好）**

### 主要優點
- **核心業務邊界乾淨**：Go `internal/nutrition` 100% 純函式且 100% 測試覆蓋；Python 核心層（`domain`、`preprocess`、`label_parsing`、`recognition`、`analytics`）零 import `adapters` 或外部基礎設施套件。
- **「數字由程式決定」與資料隔離落地**：`VlmDetectedItem` 白名單丟棄 LLM 營養數字、以 `Decimal` 確定性換算；Python DB 連線強制 `read_only = True` 且只查 `ai_*_v1` 視圖；所有 SQL 均參數化。
- **認證與防濫用基礎紮實**：Go `internal/auth` 採用 OWASP Argon2id、常數時間比對、未知帳號假雜湊防列舉、並發雜湊槽位防 DoS、SHA-256 session 雜湊與 `HttpOnly`/`SameSite=Lax` Cookie。
- **多層防禦意識高**：具備影像解壓炸彈三層防護、FDA ZIP 炸彈上限、工作台 DNS rebinding（`Host` 檢查）防護、Workbench 0 `any` / 0 `dangerouslySetInnerHTML`。
- **高品質規範與版本控制**：441 筆提交遵守 Conventional Commits，`.env` 未進版控，CI 具備 Go `-race`、Postgres/RustFS 整合測試、Buf breaking check 與產碼漂移檢查。

### 主要問題（Top Risks）
- **[Critical]** Flutter 對話框退場動畫期間提前 `dispose()` `TextEditingController`，易觸發執行期崩潰。
- **[High]** Go `job.Service` 與 `cmd/server` 優雅停機設計易逾時，重啟後殘留永久 `running` 孤兒任務。
- **[High]** Go `appapi` 認證採 fail-open 白名單（`!protectedOperations[operationID]`），新增路由漏列將無保護暴露。
- **[High]** Flutter SSE 無 chunk 讀取逾時、離頁未 `cancel()` 訂閱、缺少回前景以 `GET /jobs/{id}` 補齊機制。
- **[High]** Python gRPC / LiteLLM / PaddleOCR 將底層例外原文（可能含 API key URL、DB 資訊、stderr）傳回錯誤訊息；`PostgresPortionStore` 遇資料庫 `NULL` 直接崩潰。
- **[High]** 容器與行動端發佈未加固：`ai/Dockerfile` 缺 `libzbar0` 且兩支 Dockerfile 皆以 `root` 執行；`migrate/migrate` 未鎖版本；Flutter Release 預設明文 `http://10.0.2.2:8080`、使用 debug 簽章且開放任意路徑讀檔。

### 是否適合持續開發與維護
**適合持續開發與維護**，專案架構骨架健全、測試與 Lint 文化良好；但在**正式對外上線／產品化前**，必須先完成 Phase 1（Critical / High）修正。

---

## 2. Project Overview

### 實際使用的技術棧
| 層級 | 技術與版本（取自實際設定檔） |
| --- | --- |
| **行動端 APP (`app/`)** | Flutter / Dart（`pubspec.yaml` 要求 Dart SDK `^3.11.0`，`material_ui`、`flutter_riverpod`、`http`、`mobile_scanner`） |
| **開發工作台前端 (`workbench/`)** | React 19、TypeScript（`strict: true`、`noUncheckedIndexedAccess: true`）、Vite、Tailwind CSS、TanStack Query、`openapi-fetch`、Vitest + MSW、Playwright |
| **主後端 (`api/`)** | Go 1.26、`net/http` + `oapi-codegen` strict server、`pgx/v5`、`grpc-go`、`minio-go`、`golang.org/x/crypto/argon2`、`log/slog` |
| **AI / 影像外掛服務 (`ai/`)** | Python 3.12、gRPC (`grpcio`/`protobuf`)、Pydantic v2、OpenCV、NumPy、`zxing-cpp`、`pyzbar`、Tesseract / PaddleOCR（獨立 `.venv-paddle` 子行程）、LiteLLM、`psycopg`（唯讀） |
| **資料庫與儲存 (`db/`, `deploy/`)** | PostgreSQL 16（`pgvector/pgvector:pg16`）、`golang-migrate`（5 支 migration）、MinIO（物件儲存；CI 使用 RustFS） |
| **跨服務契約 (`openapi/`, `proto/`)** | OpenAPI 3.1（`openapi/openapi.yaml`、`openapi/workbench.yaml`）、Protocol Buffers v3 + Buf |
| **CI/CD (`.github/workflows/ci.yml`)** | GitHub Actions（路徑觸發 Go/Python/Flutter/Workbench/Proto/OpenAPI/Gen-drift 檢查） |

### 專案結構概覽
```text
diet-app/
├── api/          Go 主伺服器（cmd/server, cmd/fdaimport, cmd/wbuser, internal/*, gen/）
├── ai/           Python AI 外掛服務（src/dietai/{domain,preprocess,label_parsing,recognition,analytics,adapters,server,devtools,evaluation,synthetic,v1}, tests/）
├── app/          Flutter 行動端 APP（lib/{core,features/{scan,diary,insights,profile}}, test/, android/）
├── workbench/    React 開發工作台（src/{api,components,hooks,lib,pages}, scripts/dev.mjs）
├── db/           PostgreSQL migrations（000001_init ~ 000005_diary）
├── openapi/      REST API 規格（openapi.yaml 981 行、workbench.yaml 2,617 行）
├── proto/        gRPC 規格（dietai/v1/*.proto）
├── research/     E1~E4 實驗腳本與分析（呼叫 dietai 套件）
├── deploy/       Docker Compose 與 PostgreSQL 唯讀帳號初始化腳本
├── docs/         ADR、模組對照表、任務書、審查紀錄
└── scripts/      Windows 開發環境安裝腳本（含 SHA-256 校驗）
```

### 第三方服務與外部整合
- **外部 VLM / LLM**：透過 Python `adapters/llm/litellm_client.py` 呼叫 LiteLLM（支援 Gemini / OpenAI / 自訂 OpenAI 相容端點），金鑰僅由 `ai/` 讀取。
- **物件儲存**：Go `internal/platform/objstore` 透過 S3/MinIO 介面存取冷啟動影像。
- **食藥署食品營養成分資料庫（8543）**：由 Go CLI `cmd/fdaimport` 匯入 PostgreSQL。

---

## 3. Architecture Review

### 目前架構分析
專案採用**多服務分層 + 六角形／依賴反轉（Hexagonal / Clean-inspired）架構**：
- **通訊拓撲**：
  - `Flutter APP` ──(REST / SSE, `/healthz`, `/auth/*`, `/products/*`, `/catalog/*`, `/recognition/*`, `/jobs/*`, `/diary/*`)──▶ `Go API`
  - `React Workbench` ──(REST / SSE, `/workbench/v1/*`，生產由 Go `embed` 提供)──▶ `Go API`
  - `Go API` ──(gRPC, `PreprocessService`, `LabelService`, `RecognitionService`, `WorkbenchService`)──▶ `Python AI`
  - `Go API` ──(讀寫, `pgx`)──▶ `PostgreSQL` ◀──(唯讀 view `ai_*_v1`, `psycopg`)── `Python AI`
  - `Go API` ──(讀寫)──▶ `MinIO`

### 模組責任與依賴關係
- **Go (`api/internal/`)**：領域服務（`auth`、`barcode`、`coldstart`、`diary`、`job`、`nutrition`、`product`、`recognition`）各定義窄介面，由 `pgstore` 與 `platform/*` 實作；`appapi` 與 `workbench` 作為 HTTP 轉接層；`cmd/server` 負責組裝依賴。無領域相依 `pgstore`，無循環依賴。
- **Python (`ai/src/dietai/`)**：核心層（`domain`、`preprocess`、`label_parsing`、`recognition`、`analytics`）完全不依賴 `adapters`、`server`、`devtools`、`evaluation`、`v1`。**唯獨 `evaluation` 與 `devtools` 之間存在套件級循環依賴**（`evaluation/recognition.py:21` import `devtools.configs.config_from_override`，而 `devtools/` 有 11 支檔案 import `evaluation`）。
- **Flutter (`app/lib/`)**：採 feature-first（`scan`、`diary`、`insights`、`profile`），每個 feature 下分 `data`/`domain`/`presentation`。但目前尚未接入 `lib/gen/` OpenAPI 產生碼，且出現 `domain` 反向依賴 `material_ui`、`data` 混入 UI Provider/Filter 狀態、以及跨 feature 直接 import `presentation` 的分層滲漏。
- **Workbench (`workbench/src/`)**：嚴格只透過 `/workbench/v1` 與 Go 溝通，以 `openapi-fetch` 搭配產生型別；但多個 `/dev/*` 端點在規格中被宣告為 `FreeJson`，導致頁面層出現 13 處 `as Promise<unknown> as Promise<...>` 型別繞過。

### 架構優點
1. **單一寫入者與唯讀視圖邊界明確**：資料庫寫入權責集中於 Go，Python 僅能讀 `ai_*_v1` view，大幅降低跨語言資料一致性與權限擴散風險。
2. **確定性營養計算隔離**：AI 只負責候選辨識與份量估計，數值計算由確定性程式與資料庫主檔完成，符合飲食醫療／健康記錄系統的正確性要求。
3. **規格驅動與工具鏈驗證**：CI 驗證 OpenAPI/Proto 變更與產生碼一致，避免規格與後端漂移。

### 架構缺陷
1. **背景任務生命週期與停機協定未閉合**：`job.Service` 的 goroutine 使用 `context.Background()` 且無停機取消／啟動回收機制。
2. **Python `evaluation` ↔ `devtools` 循環依賴**：破壞單向分層。
3. **Flutter `gen/` 產碼管線尚未接通**：手寫 Repository 與 OpenAPI 契約的同步僅靠人工維護，且各 Repository 嚴格度不一。
4. **部分模組仍為骨架或未實作**：Go `internal/invoice`、`internal/profile`、Python `analytics/` 僅為佔位套件；Flutter `ColdStartPage`/`InsightsPage`/`ProfilePage` 仍接 Fake Repository。

---

## 4. Detailed Audit Results（12 面向逐項稽核）

> 狀態定義：`已符合` / `部分符合` / `不符合` / `無法確認` / `不適用`。

### 4.1 專案結構與架構設計 — **84 / 100（部分符合）**
- **依據與優點**：
  - Monorepo 服務邊界清楚；Go `internal/nutrition/nutrition.go:1-84` 僅 import `errors` 與 `math`；Python 核心 5 個套件經 AST 全量掃描確認 0 筆違規 import `adapters`/`server`/`v1`。
  - 模組依業務領域命名，並有 `docs/module-map.md` 對照表與 `docs/adr/` 架構決策紀錄。
- **不足處**：
  - Python `ai/src/dietai/evaluation/recognition.py:21` import `dietai.devtools.configs`，與 `devtools/` 形成循環依賴（**M-01**）。
  - Flutter `app/lib/features/scan/domain/food_recognition.dart:3,166-167` 在 Domain 層 import `material_ui`；`rawJson` 滲漏至 Domain/UI；`data/` 層混放 `DiaryDateFilter` 與 Riverpod Providers 導致跨 feature 耦合（**M-02**）。
  - `app/lib/gen/` 尚未建立（`Makefile:95` 仍為 `TODO`）。

### 4.2 Clean Code 與程式碼品質 — **74 / 100（部分符合）**
- **實測靜態分析證據**：
  - Go：`gofmt -l .` 無輸出、`go vet ./...` 0 錯誤。
  - Python：`ruff check . ../research` 全部通過、`ruff format --check` 182 檔全數合規、`mypy` 108 檔 0 錯誤。
  - Workbench：`eslint . && prettier --check .` 與 `tsc -b --noEmit` 全數通過；原始碼中 0 個 `any`、0 個 `@ts-ignore`、僅 1 處 `eslint-disable`（`EditorCanvas.tsx:164`）。
  - Proto：`buf lint proto` 0 錯誤。
  - Flutter：`flutter analyze` 因本機 Dart SDK 3.10.3 不符 `pubspec.yaml` 的 `^3.11.0`，標記為**無法確認**。
- **不足處**：
  - **大型檔案／巨型元件**：`ai/src/dietai/preprocess/config.py`（1,440 行）、`app/lib/features/scan/presentation/food_recognition_page.dart`（1,322 行，含 148 行 inline JPEG array 與 490 行 State）、`workbench/src/pages/multi/SweepMode.tsx`（1,130 行）、`api/internal/appapi/handler.go`（892 行）、`app/lib/features/scan/presentation/scan_page.dart`（787 行）、`workbench/src/pages/arch/Inspector.tsx`（771 行）、`ai/src/dietai/evaluation/recognition.py:304-469`（166 行函式）、`api/internal/pgstore/fda_import.go:23-196`（174 行函式）。
  - **重複程式碼**：Flutter 正數克數驗證重複 3 處、JSON helper 重複 3 處、401 判斷重複 7 處；Go `CreateItemInput` 轉換與 `meal_entry_items` 插入迴圈各重複 2 處；Workbench `pct` helper 重複 6 處、`RunList` 型別重複 3 處；`research/experiments/e1_barcode/` `_write_csv` 重複 3 處。
  - **死碼與規範違規**：`app/lib/features/diary/data/fake_diary_repository.dart`（108 行）全專案未用；`AuthRepository.me()` 未用；`app/test/module4_recognition_diary_test.dart` 與 3 處 UI 文案暴露「模組四／五」內部編號（違反根目錄 `CLAUDE.md`）；`api/internal/coldstart/validate.go:169-174` 走訪 map 導致驗證錯誤欄位具非決定性；`research/experiments/e4_recognition/make_synthetic.py:13-14` 直接以 `cv2`/`numpy` 畫圖違反 `research/CLAUDE.md`。

### 4.3 SOLID 與物件導向設計 — **81 / 100（部分符合）**
- **依據與優點**：
  - **DIP / ISP 表現優異**：Go 跨領域均以窄介面解耦（`barcode.ProductFinder`、`diary.ItemLookup`、`recognition.JobSubmitter`、`coldstart.Preprocessor`）；Python 以 `typing.Protocol` 抽象 `Decoder`、`FoodCatalog`、`VlmClient`、`OcrEngine`；`domain`/`preprocess`/`label_parsing`/`recognition` 全部 dataclass 均為 `frozen=True`。
  - 未見為套用設計模式而過度抽象（Over-engineering）。
- **不足處**：
  - **SRP 違反**：`api/internal/appapi/handler.go` 單檔混合路由、Auth middleware、12 個 handler、6 個 DTO mapper、SSE 與 body limiter；`food_recognition_page.dart` 單檔承載 10 個類別／函式與照片選取／輪詢／SSE／編輯／目錄搜尋；`SweepMode.tsx` 混合三種完全不同的掃描目標。
  - **耦合問題**：Flutter `FoodPhotoPicker`（Domain 介面）綁死 `BuildContext`，`DiaryPage` 與 `ProfilePage` 跨 feature import 其他頁面的 presentation/data。

### 4.4 資料庫設計與資料管理 — **80 / 100（部分符合）**
- **依據與優點**：
  - 5 支向前遞增的 SQL migration（`000001_init` 至 `000005_diary`），具明確 PK/FK、檢查約束、雙外鍵隔離（`product_id`/`food_id`）與 `ai_reader` 唯讀角色及 `ai_*_v1` 視圖。
  - `pgstore/product.go`、`items.go`、`diary.go` 均以 `::text` 保留 `NUMERIC(10,2)` 精確十進位字串；`coldstart` 使用 `If-Match` 樂觀鎖 + `FOR UPDATE` + Savepoint。
  - 所有 SQL 皆使用 `$1..$N` 或 `%s` 參數化查詢，`LIKE` 萬用字元有 `escapeLike` 跳脫。
- **不足處**：
  - **缺少索引**：`food_aliases(food_id)`（`ai_food_aliases_v1` 執行 `LEFT JOIN`）、`product_submissions(product_id)`、`product_submissions(created_by)` 均無索引（**M-05**）。
  - **搜尋效能瓶頸**：`pgstore/items.go:150-225` 對 `ai_food_items_v1` 執行 `ILIKE '%...%'` + 即時 `regexp_replace(lower(normalize(..., NFKC)))` + 兩次 correlated subqueries，無 `pg_trgm` GIN 索引（**M-03**）。
  - **交易與時間戳一致性**：`diary.Service.UpdateEntry` 分兩次交易做讀改寫（存在 Lost-Update 視窗），且刪除重建 `meal_entry_items` 會重置 `created_at`，影響 `ai_portion_observations_v1`（**M-04**）。
  - **精度與讀取快照不一致**：`pgstore/coldstart.go:64-70,144-195` 將 `NUMERIC` 轉 `::float8` 且多表讀取未包 `RepeatableRead` 唯讀交易（**M-07**）。
  - **Migration 細節**：`000004_food_catalog_fields.up.sql` 原地擴充 `ai_food_items_v1` 欄位（與 `000003` 註解「欄位變更就開新版 `_v2`」略有出入）；`000002_coldstart.down.sql` 缺 `IF EXISTS`。
  - **資料備份與復原機制**：專案中無 PostgreSQL 備份／PITR／RPO-RTO 設定與文件，標記為**無法確認**。

### 4.5 API 與前後端溝通 — **79 / 100（部分符合）**
- **依據與優點**：
  - OpenAPI 3.1 規格完整（`openapi/openapi.yaml`、`openapi/workbench.yaml`），Go 採 `oapi-codegen` strict server，Workbench 採 `openapi-fetch`，統一輸出 `{"code","message","field"}` 錯誤格式，CI 自動檢查規格與產生碼同步。
- **不足處**：
  - **影像大小上限不匹配（High）**：`recognition.MaxImageBytes = 12 MiB` 經 Base64 編碼即達 16 MiB，加上 JSON 包裝必定超過 `appapi.MaxRecognitionBodyBytes = 16 MiB`，合法 11.99–12 MiB 圖片會被 `413` 拒絕（**H-02**）。
  - **Flutter 未接 `gen/` 產碼**：手寫 Repository 對 `required` 欄位寬鬆程度不一致（`HttpProductRepository` 嚴格檢查，其餘三個靜默補空字串／`DateTime.now()`／`queued`）（**M-09**）。
  - **Workbench 13 處 `FreeJson` 雙重強制轉型**：使 `tsc` 無法偵測後端 `/dev/*` 欄位改名（**M-10**）。
  - **細部不一致**：`workbench/errors.go:176` 回 `"UNAUTHORIZED"`，而 `appapi/handler.go:852` 回 `"UNAUTHENTICATED"`；`openapi.yaml` 無 `/v1/` 前綴而 `workbench.yaml` 有 `/workbench/v1/`；`RecognizeFoodRequest.image_base64` 描述僅寫 JPEG 但實作支援 JPEG/PNG；`POST /diary/entries` 的 `note`/`display_name` 缺長度上限；`POST /invoices/parse` 仍為 `501` 佔位。

### 4.6 錯誤處理與系統可靠性 — **68 / 100（部分符合）**
- **依據與優點**：
  - Go `aiclient` 具結構化錯誤映射（`ErrorInfo.reason`）；Workbench 具備 Route `ErrorBoundary`、`useStream` 防過期競態與 `localStorage` 全數 `try/catch`；PaddleOCR 子行程具啟動與單次逾時並會 `kill()` + `wait()` 回收。
- **不足處**：
  - **[Critical]** Flutter `scan_page.dart:314-315,427-428` 與 `food_recognition_page.dart:180,265` 在 `showDialog` 返回後於 `finally` 立即 `dispose()` `TextEditingController`，對話框退場動畫期間仍被 `TextField` 使用，導致執行期崩潰（**C-01**）。
  - **[High]** Go `job.Service` 的 `Shutdown(ctx)` 不取消進行中的 `bgCtx`（上限 120s），`cmd/server/main.go:111-121` 又共用單一 10s `shutdownCtx` 且先關 HTTP server 再關 job service，重啟時易逾時並留下永久 `running` 孤兒任務（**H-01**）。
  - **[High]** Flutter SSE（`api_client.dart:191-247`、`food_recognition_page.dart:425-456`）無 per-chunk 讀取逾時、離頁未 `cancel()` 訂閱、且未監聽 `AppLifecycleState.resumed` 補齊 `GET /jobs/{id}`（直接違反 `app/CLAUDE.md`）（**H-04**）。
  - **[High]** Flutter `401 Unauthorized` 處理遺漏於 `diaryEntriesProvider` 與 `_CatalogSearchDialog`，登入過期時畫面卡在原始例外錯誤（**H-06**）。
  - **[High]** Python `PostgresPortionStore.observations()`（`adapters/db/calibration.py:50-57`）遇資料庫 `NULL` 執行 `Decimal("None")` 直接拋出 `InvalidOperation` 崩潰，且非 `Decimal` 數值繞過 `clean_decimal` NaN/Inf 檢查（**H-08**）。
  - **[Medium]** Python `OCR_EXECUTOR` 從未 `shutdown()` 且 `ocr.close()` 繞過 `LockedOcr` 的鎖（**M-12**）；Go `httpmw.Recover` 500 回應遺漏 `request_id`（**M-08**）；Go `aiclient` stream interceptor 未包裝 `RecvMsg`/`SendMsg` 錯誤（**M-09**）；Flutter 輪詢遇單次暫時性網路錯誤即中止無重試（**M-14**）；Flutter 多處非同步競態（`_CatalogSearchDialog._search`、`AuthNotifier`、`initState` 同步 `setState`）（**M-13**）。

### 4.7 安全性（Security）— **75 / 100（部分符合）**
> 以下嚴格區分「已確認設計／實作缺陷」與「潛在風險」。
- **依據與優點**：
  - 密碼雜湊（Argon2id OWASP 參數 + `ConstantTimeCompare` + dummy-hash 防帳號列舉 + `maxConcurrentHashes=4` 防 DoS）、Session Token（32B `crypto/rand` + SHA-256 儲存）、SQL 參數化、IDOR 使用者隔離、影像／ZIP 炸彈防護、DNS rebinding 防護、LLM JSON 白名單丟棄數字、金鑰嚴格只存於 Python、Docker 預設僅綁 `127.0.0.1`、Android Release 預設禁止明文 HTTP。
- **已確認缺陷與潛在風險**：
  - **[High｜已確認設計缺陷]** Go `appapi/handler.go:84-95,138-161` 認證採 **fail-open** 白名單（`if !protectedOperations[operationID]`），未來新增端點若漏列即暴露未認證存取（**H-03**）。
  - **[High｜潛在資訊洩漏]** Python `litellm_client.py:93-95`、`server/rpc.py:91-99`、`paddle.py:151-159` 將底層例外原文（含潛在 API URL `?key=...`、DB 連線細節、800 字元 stderr）寫入 gRPC 錯誤細節（**H-07**；註：Go `recognition/service.go:134-152` 已遮蔽外部使用者訊息，但開發工作台與內部日誌仍會暴露）。
  - **[High｜已確認發佈安全缺陷]** Flutter Release 預設 `API_BASE_URL` 為明文 `http://10.0.2.2:8080`、Android `release` 使用 `debug` 簽章與佔位 `applicationId`（`build.gradle.kts:23,38`）、且正式版照片選取器仍開放任意本機路徑 `File(rawPath).readAsBytes()`（`food_recognition_page.dart:179-267`）（**H-05**, **H-09**）。
  - **[High｜已確認容器權限缺陷]** `api/Dockerfile:8`（未用 `:nonroot`）與 `ai/Dockerfile:1-11`（無 `USER`）皆以 `root` 執行容器（**H-10**, **H-11**）。
  - **[Medium｜潛在風險]** Go `workbench/crosssite.go:27-38` 未驗證 `Origin` scheme 且無條件信任 `X-Forwarded-Host`（**M-06**）；`httpmw.SecurityHeaders` 缺 CSP/HSTS（**M-08**）；`aiclient` 硬編碼不加密 gRPC（**M-09**）；Python `rag.py:32-37` 提示詞清理未跳脫 `<`/`>`（可能破壞 `<user_hint>` 邊界，但受規則 1 限制無法篡改營養素數值）（**M-15**）；`devtools/images.py:151-161` `list_images` 未對 `resolve()` 檢查測試集 symlink、`rename_by_truth.py:199` `undo()` 未帶 `allowed_root`（**M-16**）。
  - **無法確認**：第三方套件即時 CVE 狀態（無外網查詢 `govulncheck`/`pip-audit`/`npm audit`）；iOS ATS（`app/ios/` 尚未建立）；生產反向代理 TLS 與標頭清洗設定。

### 4.8 測試與品質保證（Testing & QA）— **76 / 100（部分符合）**
- **實際執行證據（本次稽核實測）**：
  - **Go (`go test -cover ./...`)**：
    - 覆蓋率實測：`internal/nutrition` **100.0%**、`internal/barcode` **97.7%**、`internal/platform/httpmw` **93.0%**、`internal/product` **92.4%**、`internal/coldstart` **88.6%**、`internal/auth` **85.3%**、`internal/workbench` **85.2%**、`internal/recognition` **82.9%**、`internal/diary` **82.6%**、`internal/product/fda` **82.5%**、`internal/job` **80.8%**、`internal/platform/aiclient` **76.7%**、`cmd/fdaimport` **73.6%**、`internal/appapi` **73.1%**、`internal/webui` **71.4%**、`cmd/server` **5.3%**。
    - 未覆蓋／本機跳過：`internal/pgstore` **0.0%**（需 Postgres）、`internal/platform/objstore` **0.0%**（需 MinIO）、`cmd/wbuser` **0.0%**、`internal/platform/requestid` **0.0%**、`internal/invoice`/`profile`/`platform` 無測試檔。
    - **穩定性觀察**：高併發負載下 `TestSubmitFoodExecutesAndMapsErrors` 於 `Shutdown jobs2` 觸發 3s 逾時失敗；單獨重跑 `go test -v -count=1 ./internal/recognition` 則於 `0.49s` 通過，顯示該測試在負載下對 3s timeout 敏感。
  - **Python (`pytest -m "not slow"`)**：
    - 在到達 `tests/server/test_catalog_service.py` 之前，約 88%（~1,170+ 個）單元測試全數通過（3 skipped）；但執行至 `tests/server/conftest.py:47` 啟動本機 `grpc.aio` server 時，因受限 Windows 沙盒環境發生 `Windows fatal exception: code 0xc0000008`（無效 handle）。因此 `ai/tests/server/` 執行結果與 Python 覆蓋率標記為**無法確認（環境限制）**。
  - **Workbench (`vitest run`)**：
    - 全量併行執行（20 檔 268 測試）時，在與 Go/Python 同時競爭 CPU 下有 21 個測試觸發 5000ms timeout（247 passed）；單獨重跑失敗代表檔案 `stage3.test.tsx` 與 `tools.test.tsx`（共 27 測試）全數通過（27/27），但單筆測試耗時達 2.0–2.6s（逼近預設 5s 上限），且 `components.test.tsx` 與 `stage3.test.tsx` 輸出大量 React `act(...)` 警告。Playwright E2E 未啟動真實服務故標記為**無法確認**。
  - **Flutter (`flutter test`)**：本機 MCP Dart SDK 為 3.10.3，不滿足 `app/pubspec.yaml` 的 `^3.11.0`（Flutter 3.50.4），故實際執行結果與覆蓋率標記為**無法確認（環境限制）**。靜態檢視 `app/test/`（6 檔 1,478 行）發現缺少 `ApiClient`、`AuthNotifier`、401 過期與多數錯誤路徑測試。
  - **CI 缺口**：`.github/workflows/ci.yml` 缺安全掃描（`govulncheck`、`npm audit`、secret scan），Python CI 僅裝 `.[dev,vision,grpc,db]` 漏掉 `ocr`/`llm` extra，且 `@redocly/cli@latest` 未鎖版本（**M-18**）。

### 4.9 Git 與版本控制 — **86 / 100（部分符合）**
- **依據與優點**：
  - 共 441 筆 commit，最近 30 筆全數符合 Conventional Commits，語意清楚、粒度適當。
  - 採 `main` + 短命功能分支與 PR 合併流程。
  - `.gitignore` 涵蓋 `.env`、`*.pem`、`.venv`、`.dart_tool`、`build/`、研究資料與快取；實測 `.env` 未被追蹤，且倉儲中無大於 500 KB 的二進位追蹤檔。
- **不足處**：
  - 疑似測試殘留檔 `ai/_photos_a.png/clean_0.png` 被追蹤在 Git 中（**L-06**）。
  - `.github/CODEOWNERS:4-15` 仍為 `@member-a`~`@member-d` 佔位帳號（**L-04**）。
  - 舊版 `SOFTWARE_ENGINEERING_AUDIT_REPORT.md` 曾提交於根目錄（本次覆寫更新，建議未來考量是否置於 `docs/reviews/` 統一管理）。

### 4.10 效能與資源管理 — **73 / 100（部分符合）**
> 以下區分「靜態分析推測風險」與「實測觀察」。
- **實測觀察**：
  - Workbench 部分頁面測試單筆需 2.0–2.6s（與大型元件與 jsdom 渲染有關）。
  - Python 1,170+ 非 server 單元測試耗時約 5 分鐘（含影像處理）。
- **靜態分析識別之效能與資源風險**：
  - **資料庫查詢**：`pgstore/items.go:150-225` 產品搜尋全表掃描 + NFKC Regex + 雙 correlated subquery（**M-03**）；`pgstore/fda_import.go:71-173` 逐筆執行 SQL（約 8,000–10,000 往返，屬離線 CLI 低風險）（**L-02**）；`pgstore/auth.go:54-60` 每次登入都執行全表過期 session 清理（**L-03**）。
  - **記憶體／磁碟／連線洩漏風險**：
    - Python `FileCache`（`adapters/cache.py:12-47`）無容量上限、無 TTL、無淘汰，長期運作將撐爆磁碟（**M-11**）。
    - Python `RecognitionServicer` TTL 快取有 Cache Stampede、DB 失敗沿用舊快取時未設 backoff 導致重試風暴、且在鎖內重建 `CatalogRetriever` 與 `PortionCalibrator`（**M-17**）。
    - Go `auth.Service` 達 50,000 追蹤帳號時在全域 mutex 內進行 O(N) 兩輪掃描（**M-05b**）；`job.Service` 全域 4 槽位無單一使用者上限且 SSE 訂閱者無上限（**M-05a**）。
    - Flutter `FoodRecognitionPage` 離頁未取消 SSE `StreamSubscription` 且照片上傳前未壓縮與限大小（**H-04**, **H-05**）。
    - Workbench `BestFlow.tsx` 上傳與真值提交未傳 `AbortSignal`（**M-19**）；Python `devtools/images.py:139-145` 先讀檔再檢查大小、`server/rpc.py:198` `asyncio.Queue` 無上限（**L-05**）。

### 4.11 文件與開發規範 — **82 / 100（部分符合）**
- **依據與優點**：
  - 階層式 `CLAUDE.md`（根目錄 + 4 服務）撰寫極為細緻，涵蓋架構邊界、安全規則與指令。
  - 具備 `README.md`、`ONBOARDING.md`、`.env.example`、`docs/module-map.md`、`docs/adr/`、開發審查紀錄與 Windows 一鍵腳本。
- **不足處（文件與實作漂移／缺口）**：
  - `api/CLAUDE.md:23` 與 `Makefile:95` 仍提及 `sqlc`，但實際專案全採手寫 `pgx`（`internal/pgstore/`）並無 `sqlc`。
  - `README.md:7-17` 目錄表遺漏 `workbench/`、`configs/`、`scripts/`。
  - `workbench/README.md:63,96-127` 列出過時網址 `/arch/diagram`、違背現行視覺規範的「頂部膠囊」，且遺漏 `pages/tools/`、`CatalogPage`、`SubmissionsPage`、`useStream`、`FolderPicker`。
  - **缺少正式營運文件**：無獨立的資料庫 Schema／ER 文件、無集中式環境變數總表（分散於 `.env.example`、`dev.mjs`、`workbench/README.md`）、無正式環境部署與 TLS／Secrets／備份指南。

### 4.12 套件與依賴管理 — **72 / 100（部分符合）**
- **依據與優點**：
  - `api/go.mod` 僅 10 個直接依賴且 100% 使用中，具 `go.sum` 鎖定。
  - `workbench/package.json` 全部依賴固定精確版本（無 `^`/`~`），具 `package-lock.json`。
- **不足處**：
  - **[High]** `ai/Dockerfile:1-11` 缺少 `libzbar0`（`pyzbar` 執行期必需），卻又透過 `pip install ".[vision,llm,analytics,server]"` 安裝 5 個全專案未使用的套件（`pandas`、`scipy`、`pulp`、`pgvector`、`minio`），其中 4 個無版本鎖定（**H-10**, **M-20**）。
  - **[High]** `deploy/docker-compose.yml:29` 的 `migrate/migrate` 未標註 tag（隱含 `:latest`），其餘基礎映像（`pgvector:pg16`、`golang:1.26`、`python:3.12-slim`）均為浮動 tag（**H-12**）。
  - **[Medium]** `app/pubspec.yaml:36,41` 使用無上限約束 `material_ui: any` 且含未使用依賴 `cupertino_icons`（**M-21**）。
  - **[Medium]** `Makefile:51,61` 使用 `npm install`（可能改動 lockfile）而非 `npm ci`；`dev.mjs` 與 `Makefile` 安裝的 Python extras 不一致（**L-07**）；`ai/pyproject.toml` `types-protobuf==7.35.1.20260906` 略低於 `protobuf>=7.36.2`。
  - **無法確認**：`govulncheck`、`pip-audit`、`npm audit`、`flutter pub outdated` 即時漏洞與過期清單（離線唯讀稽核未連網查詢）。

---

## 5. Score Summary

| # | 稽核面向 | 分數 | 狀態 | 核心評分依據 |
| --- | --- | :---: | :---: | --- |
| 1 | 專案結構與架構設計 | **84** | 部分符合 | 服務與核心層依賴潔淨、規格驅動；扣分於 Python `evaluation↔devtools` 循環依賴與 Flutter 分層滲漏 |
| 2 | Clean Code 與程式碼品質 | **74** | 部分符合 | Go/Python/TS Lint & 型別全過；扣分於多處 800–1,400 行巨型檔、驗證／轉換重複碼、死碼與模組編號外露 |
| 3 | SOLID 與物件導向設計 | **81** | 部分符合 | DIP/ISP 與不可變模型執行良好；扣分於巨型 Handler/Page 違反 SRP 與 Flutter Domain 依賴 `BuildContext` |
| 4 | 資料庫設計與資料管理 | **80** | 部分符合 | Migration/唯讀 view/參數化/樂觀鎖佳；扣分於缺 FK 索引、搜尋全表掃描、`diary` 更新競態與 `coldstart` `float8`；備份無法確認 |
| 5 | API 與前後端溝通 | **79** | 部分符合 | OpenAPI strict server + Protobuf/Buf；扣分於 12 MiB Base64 超過 16 MiB 上限、Flutter 未接 `gen/`、Workbench 13 處 `FreeJson` 轉型 |
| 6 | 錯誤處理與系統可靠性 | **68** | 部分符合 | 存在 Flutter 對話框控制器崩潰、Go 停機孤兒任務、Flutter SSE 無逾時／漏取消／漏回前景、Python DB `NULL` 崩潰 |
| 7 | 安全性（Security） | **75** | 部分符合 | Argon2id/SQLi/IDOR/DNS rebinding 佳；扣分於 fail-open 認證白名單、Python 例外外洩、Flutter Release 預設、root 容器 |
| 8 | 測試與品質保證（Testing & QA） | **76** | 部分符合 | Go/Python/Workbench 測試量足且 CI 完善；扣分於 `pgstore`/`objstore` 本機 0%、`act()` 警告與緊迫逾時、CI 缺資安掃描；Flutter/Py-gRPC 無法確認 |
| 9 | Git 與版本控制 | **86** | 部分符合 | Conventional Commits、無 `.env` 或大檔進版控；扣分於誤追蹤 `ai/_photos_a.png/clean_0.png` 與佔位 `CODEOWNERS` |
| 10 | 效能與資源管理 | **73** | 部分符合 | 串流節流與多數資源釋放佳；扣分於搜尋全表掃描、`FileCache` 無上限、TTL Stampede、Auth 鎖內 O(N) 掃描、無單用戶任務上限 |
| 11 | 文件與開發規範 | **82** | 部分符合 | `CLAUDE.md`/ADR/`ONBOARDING.md` 完整；扣分於 `sqlc`/舊路徑文件漂移及缺 DB/部署/環境變數專文 |
| 12 | 套件與依賴管理 | **72** | 部分符合 | `go.mod`/`package.json` 整潔；扣分於 `ai/Dockerfile` 缺 `libzbar0` 卻裝 5 個未用套件、`migrate:latest`、`material_ui: any`；CVE 無法確認 |
| — | **整體平均分數** | **78** | **部分符合** | 基礎架構與工程紀律優良，須先修補高風險可靠性、安全與容器缺陷再進入產品化 |

---

## 6. Issues & Findings（依嚴重度排序）

> 優先順序定義：`P0`（立即修正）、`P1`（上線前必改）、`P2`（近期排程重構）、`P3`（後續優化）。

### Critical（1 項）

#### [C-01] Flutter 對話框關閉動畫期間提前 `dispose()` `TextEditingController`
- **嚴重程度**：Critical ｜ **稽核面向**：錯誤處理與系統可靠性 ｜ **修正優先順序**：P0
- **涉及檔案與位置**：
  - [`app/lib/features/scan/presentation/scan_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/presentation/scan_page.dart#L314-L315)（及 `#L385`, `#L427-L428`）
  - [`app/lib/features/scan/presentation/food_recognition_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/presentation/food_recognition_page.dart#L180)（及 `#L265`）
- **實際問題說明**：在 `_openLogToDiaryDialog()` 與 `_defaultFoodPhotoPicker()` 中建立區域 `TextEditingController`，並於 `try { await showDialog(...); } finally { controller.dispose(); }` 立即釋放。
- **為什麼這是一個問題**：Flutter 的 `showDialog` 在 `Navigator.pop()` 時即完成 Future，但對話框退場動畫（約 150ms）尚未結束，內層 `TextField` 仍持有並重繪該 controller。
- **可能造成的影響**：使用者取消或快速關閉對話框時觸發 `A TextEditingController was used after being disposed` 執行期例外／畫面崩潰。
- **建議改善方式**：比照 `diary_page.dart:414`（`_EditDiaryEntryDialog`）與 `food_recognition_page.dart:1115`（`_CatalogSearchDialog`），抽離為獨立 `StatefulWidget`，在 `State.dispose()` 中釋放 controller。

---

### High（12 項）

#### [H-01] Go `job.Service` 優雅停機死鎖與孤兒 `running` 任務
- **嚴重程度**：High ｜ **稽核面向**：錯誤處理與系統可靠性 ｜ **修正優先順序**：P0
- **涉及檔案與位置**：
  - [`api/internal/job/service.go`](file:///c:/Users/User/diet-app/api/internal/job/service.go#L231-L258)（及 `#L267`）
  - [`api/cmd/server/main.go`](file:///c:/Users/User/diet-app/api/cmd/server/main.go#L111-L121)
- **實際問題說明**：背景任務使用 `context.Background()`（上限 120s），`Shutdown(ctx)` 不取消進行中的 `runCtx`；`main.go` 共用單一 10s `shutdownCtx` 先等 `srv.Shutdown`（被開啟中的 SSE 連線阻塞）再等 `jobSvc.Shutdown`。
- **為什麼這是一個問題**：部署或重啟時若有辨識任務執行中，10s 內幾乎必定逾時強制終止，且系統啟動時沒有清理殘留任務的機制。
- **可能造成的影響**：資料庫 `jobs` 留下永久 `status = 'running'` / `'queued'` 的孤兒紀錄，前端無限等待。
- **建議改善方式**：在 `job.Service` 維護可取消的 `baseCtx` 與關閉所有 SSE 訂閱者的訊號；於 `srv.Shutdown` 前先關閉 SSE 訂閱者並給予獨立停機預算；啟動時將超過 `DefaultTaskTimeout` 的舊 `queued`/`running` 任務標記為 `failed`。

#### [H-02] 辨識影像 Body 上限不匹配導致合法 12 MiB 圖片遭 `413` 拒絕
- **嚴重程度**：High ｜ **稽核面向**：API 與前後端溝通 ｜ **修正優先順序**：P0
- **涉及檔案與位置**：
  - [`api/internal/appapi/handler.go`](file:///c:/Users/User/diet-app/api/internal/appapi/handler.go#L78-L80)（及 `#L855-L865`）
  - [`api/internal/recognition/service.go`](file:///c:/Users/User/diet-app/api/internal/recognition/service.go#L25)（及 `#L112-L122`）
- **實際問題說明**：`recognition.MaxImageBytes = 12 MiB`，但 Base64 編碼後即為精確 `16 MiB`，加上 JSON 欄位外殼必然超過 `appapi.MaxRecognitionBodyBytes = 16 MiB`；且 `decodeBase64Image` 在 `DecodeString` 配置完整記憶體後才檢查大小。
- **為什麼這是一個問題**：規格宣稱支援 12 MiB 影像卻在中介層提前擋掉，同時浪費超大 Base64 字串的解碼配置。
- **可能造成的影響**：接近 12 MiB 的合法高解析照片無法上傳，且大請求增加 GC 壓力。
- **建議改善方式**：將 `MaxRecognitionBodyBytes` 調升至 `(12<<20)*4/3 + (64<<10)`（約 16.1 MiB）；並在 `decodeBase64Image` 先以 `base64.StdEncoding.DecodedLen(len(encoded)) > MaxImageBytes` 提前拒絕。

#### [H-03] Go `appapi` 認證採 Fail-Open 白名單
- **嚴重程度**：High ｜ **稽核面向**：安全性 ｜ **修正優先順序**：P0
- **涉及檔案與位置**：[`api/internal/appapi/handler.go`](file:///c:/Users/User/diet-app/api/internal/appapi/handler.go#L84-L95)（及 `#L138-L161`）
- **實際問題說明**：認證中介層以 `if !protectedOperations[operationID] { return f }` 判斷是否放行。
- **為什麼這是一個問題**：安全控制應採「預設拒絕（Fail-Closed）」。白名單制一旦新增端點忘記加入 map，將完全繞過認證。
- **可能造成的影響**：未來新增個人飲食／設定端點時可能意外公開敏感資料或寫入權限。
- **建議改善方式**：改為 `publicOperations` 公開白名單（僅 `GetHealth`、`Login`、`GetProductByBarcode`、`ParseInvoice`），或直接依據 `oapi-codegen` 注入的 `BearerAuthScopes` context key 與 OpenAPI `security` 保持單一真相來源。

#### [H-04] Flutter SSE 缺讀取逾時、離頁未取消訂閱、缺前景回復補齊
- **嚴重程度**：High ｜ **稽核面向**：錯誤處理與系統可靠性 ｜ **修正優先順序**：P0
- **涉及檔案與位置**：
  - [`app/lib/core/api/api_client.dart`](file:///c:/Users/User/diet-app/app/lib/core/api/api_client.dart#L191-L247)
  - [`app/lib/features/scan/presentation/food_recognition_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/presentation/food_recognition_page.dart#L425-L456)
- **實際問題說明**：`getSseDataEvents` 僅在建立連線時設 15s timeout，`await for (final line in lines)` 無 chunk 逾時；`_watchOrPollJob` 離頁時僅遞增 `_pollEpoch` 未取消 `StreamSubscription`；未監聽 `AppLifecycleState.resumed` 呼叫 `GET /jobs/{id}`（違反 `app/CLAUDE.md`）。
- **為什麼這是一個問題**：行動網路極常發生半開連線與切背景暫停，缺少讀取逾時與前景補齊會使 UI 永久卡死。
- **可能造成的影響**：辨識畫面永久停在「辨識中」，且離頁後底層 HTTP 長連線與記憶體持續洩漏。
- **建議改善方式**：對 SSE 串流加入 25–35s per-chunk timeout（大於 Go 15s keepalive）逾時即退回輪詢；保存 `StreamSubscription` 並於 `dispose()`／新任務時 `cancel()`；以 `AppLifecycleListener` 在 `onResume` 補查未完成任務。

#### [H-05] Flutter 食物照片選取器於正式版仍開放任意本機路徑讀取，且無大小／格式檢查與壓縮
- **嚴重程度**：High ｜ **稽核面向**：安全性 / 效能與資源管理 ｜ **修正優先順序**：P1
- **涉及檔案與位置**：[`app/lib/features/scan/presentation/food_recognition_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/presentation/food_recognition_page.dart#L179-L267)
- **實際問題說明**：僅範例照片按鈕受 `kDebugMode` 限制，任意路徑輸入與 `File(rawPath).readAsBytes()` 在 Release 仍開放；未檢查檔案大小、JPEG/PNG 魔數或執行影像壓縮。
- **為什麼這是一個問題**：違反 `app/CLAUDE.md`（`scan/` 應做壓縮），大檔會造成 OOM 或 413 錯誤，且正式版不應暴露任意檔案路徑讀取入口。
- **可能造成的影響**：記憶體溢位崩潰、上傳失敗、不當檔案存取面。
- **建議改善方式**：導入 `image_picker` 搭配解析度與品質壓縮，上傳前檢驗上限（如 ≤10 MiB）與 JPEG/PNG header，並將手動路徑輸入鎖在 `kDebugMode`。

#### [H-06] Flutter `401 Unauthorized` 工作階段過期處理遺漏且散落 7 處
- **嚴重程度**：High ｜ **稽核面向**：錯誤處理與系統可靠性 ｜ **修正優先順序**：P1
- **涉及檔案與位置**：
  - 遺漏處：[`app/lib/features/diary/data/http_diary_repository.dart`](file:///c:/Users/User/diet-app/app/lib/features/diary/data/http_diary_repository.dart#L187-L206)、[`app/lib/features/diary/presentation/diary_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/diary/presentation/diary_page.dart#L107-L122)、[`app/lib/features/scan/presentation/food_recognition_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/presentation/food_recognition_page.dart#L1159-L1165)
- **實際問題說明**：Token 過期後，飲食紀錄列表與目錄搜尋未呼叫 `clearExpiredSession`，反而直接把原始 `ApiException(401)` 印到畫面上；其餘 7 處則重複手寫 `if (e.statusCode == 401)`。
- **為什麼這是一個問題**：認證狀態與 UI 脫節，使用者不知道需重新登入。
- **可能造成的影響**：過期後核心頁面無法操作且暴露技術錯誤訊息。
- **建議改善方式**：於 `ApiClient` 注入集中式 `onUnauthorized` 回呼清除過期 session，移除散落 7 處的重複判斷。

#### [H-07] Python 錯誤訊息直接外洩底層例外細節（潛在 API Key / DB / stderr）
- **嚴重程度**：High ｜ **稽核面向**：安全性 ｜ **修正優先順序**：P1
- **涉及檔案與位置**：
  - [`ai/src/dietai/adapters/llm/litellm_client.py`](file:///c:/Users/User/diet-app/ai/src/dietai/adapters/llm/litellm_client.py#L93-L95)
  - [`ai/src/dietai/server/rpc.py`](file:///c:/Users/User/diet-app/ai/src/dietai/server/rpc.py#L91-L99)
  - [`ai/src/dietai/server/recognition.py`](file:///c:/Users/User/diet-app/ai/src/dietai/server/recognition.py#L124-L127)
  - [`ai/src/dietai/adapters/ocr/paddle.py`](file:///c:/Users/User/diet-app/ai/src/dietai/adapters/ocr/paddle.py#L151-L159)
- **實際問題說明**：將 LiteLLM、psycopg 與 PaddleOCR 子行程 `stderr`（最多 800 字元）原文直接塞進 `VlmError`／`OcrUnavailableError`／`RpcError`。
- **為什麼這是一個問題**：部分 LLM SDK 例外訊息包含含 `?key=...` 的請求 URL 或內部端點；DB 與子行程錯誤暴露內部拓撲。
- **可能造成的影響**：透過 gRPC 錯誤細節或開發工具介面外洩敏感資訊（屬於潛在資訊洩漏風險；Go `recognition` 對 APP 端已做一層遮蔽）。
- **建議改善方式**：詳細例外僅寫入伺服器端遮罩日誌，gRPC `RpcError` 只回傳固定安全中文訊息與 `ErrorInfo.reason`。

#### [H-08] Python `PostgresPortionStore.observations()` 遇資料庫 `NULL` 崩潰
- **嚴重程度**：High ｜ **稽核面向**：錯誤處理與系統可靠性 ｜ **修正優先順序**：P0
- **涉及檔案與位置**：[`ai/src/dietai/adapters/db/calibration.py`](file:///c:/Users/User/diet-app/ai/src/dietai/adapters/db/calibration.py#L50-L57)
- **實際問題說明**：當 `predicted` 或 `actual` 為 `None` 時，`isinstance(None, Decimal)` 為 `False`，轉而執行 `Decimal(str(None))`（即 `Decimal("None")`）直接拋出 `decimal.InvalidOperation`，永遠到不了下方的 `if pred_dec is None: continue`；且非 `Decimal` 浮點數繞過 `clean_decimal` 的 NaN/Inf 檢查。
- **為什麼這是一個問題**：單筆不完整資料就會中斷整批份量校正觀測值載入。
- **可能造成的影響**：份量校正器（`PortionCalibrator`）無法更新或服務報錯。
- **建議改善方式**：先檢查 `if predicted is None or actual is None: continue`，其餘值轉 `Decimal` 後一律經 `clean_decimal()` 驗證。

#### [H-09] Flutter Release 建置預設明文 URL、debug 簽章與範本 `applicationId`
- **嚴重程度**：High ｜ **稽核面向**：安全性 ｜ **修正優先順序**：P1
- **涉及檔案與位置**：
  - [`app/lib/core/api/api_config.dart`](file:///c:/Users/User/diet-app/app/lib/core/api/api_config.dart#L6-L9)（及 `#L36-L38`）
  - [`app/android/app/build.gradle.kts`](file:///c:/Users/User/diet-app/app/android/app/build.gradle.kts#L23)（及 `#L35-L39`）
- **實際問題說明**：`defaultApiBaseUrl` 預設為明文 `http://10.0.2.2:8080` 且 `ApiBaseUrlNotifier.build()` 在 `kReleaseMode` 未檢核 HTTPS；`build.gradle.kts` `release` 採用 `signingConfigs.getByName("debug")` 且 `applicationId` 仍為 `tw.edu.yourschool.diet_app`。
- **為什麼這是一個問題**：建置腳本漏傳 `--dart-define=API_BASE_URL` 會產出無法連線且非 HTTPS 的正式包；debug 簽章不可用於正式發佈。
- **可能造成的影響**：正式版安全與發佈阻斷。
- **建議改善方式**：在 `kReleaseMode` 強制檢查 `API_BASE_URL` 為合法 `https://`；發佈前配置正式簽章與實際 `applicationId`。

#### [H-10] `ai/Dockerfile` 缺少系統套件 `libzbar0` 且以 `root` 執行
- **嚴重程度**：High ｜ **稽核面向**：安全性 / 套件與依賴管理 ｜ **修正優先順序**：P1
- **涉及檔案與位置**：[`ai/Dockerfile`](file:///c:/Users/User/diet-app/ai/Dockerfile#L1-L11)
- **實際問題說明**：`apt-get install` 僅安裝 `libgl1` 與 `libglib2.0-0`，未安裝 `pyzbar==0.1.9` 所需的 `libzbar0`（CI 在 `.github/workflows/ci.yml:136` 有明確安裝）；且未設定 `USER`，容器以 `root` 執行。
- **為什麼這是一個問題**：容器內呼叫 `pyzbar` 將在執行期拋出 `ImportError: Unable to find zbar shared library`；以 `root` 執行違反最小權限原則。
- **可能造成的影響**：Docker 部署環境條碼相關功能故障，且增加容器逃逸風險面。
- **建議改善方式**：加入 `libzbar0`，建立非特權帳號（如 `useradd -r -u 10001 appuser`）並以 `USER appuser` 啟動。

#### [H-11] `api/Dockerfile` 未採用 distroless `:nonroot` 映像
- **嚴重程度**：High ｜ **稽核面向**：安全性 ｜ **修正優先順序**：P1
- **涉及檔案與位置**：[`api/Dockerfile`](file:///c:/Users/User/diet-app/api/Dockerfile#L8)
- **實際問題說明**：使用 `FROM gcr.io/distroless/static-debian12`，預設以 UID 0 (`root`) 執行。
- **為什麼這是一個問題**：對外暴露 HTTP 服務應採非 root 執行以降低漏洞影響。
- **可能造成的影響**：違反容器最小權限安全基線。
- **建議改善方式**：改為 `FROM gcr.io/distroless/static-debian12:nonroot`。

#### [H-12] `deploy/docker-compose.yml` 使用未鎖定 tag 的 `migrate/migrate`（`:latest`）與浮動基礎映像
- **嚴重程度**：High ｜ **稽核面向**：套件與依賴管理 ｜ **修正優先順序**：P1
- **涉及檔案與位置**：[`deploy/docker-compose.yml`](file:///c:/Users/User/diet-app/deploy/docker-compose.yml#L8)（及 `#L29`, `#L38`）、`api/Dockerfile:1,8`、`ai/Dockerfile:1`
- **實際問題說明**：`image: migrate/migrate` 未指定版本號（自動拉取 `:latest`），其餘基礎映像也未鎖定小版號或 digest。
- **為什麼這是一個問題**：上游更新可能造成不可重現建置或破壞性 migration CLI 變更，亦有供應鏈風險。
- **可能造成的影響**：部署突然中斷或資料庫遷移異常。
- **建議改善方式**：明確鎖定 `migrate/migrate:v4.18.x` 及所有基礎映像版本或 `@sha256:` digest。

---

### Medium（21 項）

#### [M-01] Python `evaluation` 與 `devtools` 套件級循環依賴
- **嚴重程度**：Medium ｜ **面向**：架構設計 ｜ **優先順序**：P2
- **位置**：[`ai/src/dietai/evaluation/recognition.py`](file:///c:/Users/User/diet-app/ai/src/dietai/evaluation/recognition.py#L21)（import `devtools.configs.config_from_override`，反方向 `devtools/` 有 11 檔 import `evaluation`）。
- **問題與影響**：破壞單向分層，重構時易引發執行期 circular import。
- **建議改善**：將 `config_from_override` 與 `ConfigError` 抽至獨立共用模組（如 `dietai/config_override.py`）。

#### [M-02] Flutter 分層與依賴方向違規（Domain import UI、跨 feature 耦合）
- **嚴重程度**：Medium ｜ **面向**：架構設計 / SOLID ｜ **優先順序**：P2
- **位置**：[`app/lib/features/scan/domain/food_recognition.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/domain/food_recognition.dart#L3)（`#L166-L167`、`#L127`）、[`app/lib/features/diary/data/http_diary_repository.dart`](file:///c:/Users/User/diet-app/app/lib/features/diary/data/http_diary_repository.dart#L151-L206)、`diary_page.dart:6`、`profile_page.dart:7-8`。
- **問題與影響**：Domain 層相依 `material_ui` 的 `BuildContext`、`rawJson` 滲漏至 UI、`data/` 混放 UI filter 與 Provider，降低可測試性與 feature 獨立性。
- **建議改善**：將 `FoodPhotoPicker` 移至 `presentation/`；將應用層 Provider／篩選狀態移出 `data/`。

#### [M-03] 產品目錄搜尋全表掃描、即時 NFKC Regex 與雙重 Correlated Subqueries
- **嚴重程度**：Medium ｜ **面向**：資料庫設計 / 效能 ｜ **優先順序**：P2
- **位置**：[`api/internal/pgstore/items.go`](file:///c:/Users/User/diet-app/api/internal/pgstore/items.go#L150-L225)、[`db/migrations/000003_food_catalog.up.sql`](file:///c:/Users/User/diet-app/db/migrations/000003_food_catalog.up.sql#L41-L95)。
- **問題與影響**：對 `ai_food_items_v1` 做前綴萬用字元 `ILIKE '%...%'` + 即時 NFKC 正規化 + `COUNT(*) OVER()` + 每列兩次別名子查詢，隨產品數成長呈線性劣化（靜態分析風險，無實測 `EXPLAIN ANALYZE`）。
- **建議改善**：新增預先正規化欄位與 `pg_trgm` GIN 索引，合併兩次 `food_aliases` 子查詢為單一 `LATERAL` 聚合。

#### [M-04] `diary.Service.UpdateEntry` 存在 Lost-Update 視窗且重置 `meal_entry_items.created_at`
- **嚴重程度**：Medium ｜ **面向**：資料庫設計 ｜ **優先順序**：P2
- **位置**：[`api/internal/diary/service.go`](file:///c:/Users/User/diet-app/api/internal/diary/service.go#L118-L143)、[`api/internal/pgstore/diary.go`](file:///c:/Users/User/diet-app/api/internal/pgstore/diary.go#L244-L310)。
- **問題與影響**：讀與寫分屬兩次交易，並行部分更新會互相覆蓋；刪除重建子項會覆寫 `created_at`，影響 `ai_portion_observations_v1` 的時間序列分析。
- **建議改善**：改為單一交易內 `SELECT ... FOR UPDATE` 讀改寫，並保留原始 `created_at`（或增設 `updated_at`）。

#### [M-05] 資料庫缺少外鍵／視圖關聯索引、Go 併發公平性與 Auth 全域鎖 O(N) 掃描
- **嚴重程度**：Medium ｜ **面向**：資料庫設計 / 效能與資源管理 ｜ **優先順序**：P2
- **位置**：
  - 索引：[`db/migrations/000003_food_catalog.up.sql`](file:///c:/Users/User/diet-app/db/migrations/000003_food_catalog.up.sql#L41-L44)（缺 `food_aliases(food_id)`）、[`db/migrations/000002_coldstart.up.sql`](file:///c:/Users/User/diet-app/db/migrations/000002_coldstart.up.sql#L53-L66)（缺 `product_submissions(product_id, created_by)`）。
  - 公平性（M-05a）：[`api/internal/job/service.go`](file:///c:/Users/User/diet-app/api/internal/job/service.go#L18)（全域 4 槽位無單一使用者上限、SSE 訂閱者無上限）。
  - Auth 鎖（M-05b）：[`api/internal/auth/auth.go`](file:///c:/Users/User/diet-app/api/internal/auth/auth.go#L206-L253)（達 50,000 追蹤帳號時於全域 mutex 內進行兩輪全掃描，且無 Per-IP 限流）。
- **建議改善**：新增補索引 migration；`job.Service` 加入 per-user 併發與 SSE 上限；`auth.Service` 改用 O(1) LRU 淘汰並於邊界層加 Per-IP 限流。

#### [M-06] Workbench `crossSite` 防護忽略 Origin Scheme 且無條件信任 `X-Forwarded-Host`
- **嚴重程度**：Medium ｜ **面向**：安全性 ｜ **優先順序**：P2
- **位置**：[`api/internal/workbench/crosssite.go`](file:///c:/Users/User/diet-app/api/internal/workbench/crosssite.go#L27-L38)。
- **問題與影響**：未檢查 `u.Scheme`（HTTPS 部署可能接受 `http://` Origin），且未經可信代理設定即信任 `X-Forwarded-Host`。
- **建議改善**：啟用 `SecureCookie` 時強制 `u.Scheme == "https"`，並僅在顯式啟用 trusted-proxy 時採用 `X-Forwarded-Host`。

#### [M-07] `pgstore/coldstart.go` 使用 `float8` 轉型且多表查詢未包唯讀交易
- **嚴重程度**：Medium ｜ **面向**：資料庫設計 ｜ **優先順序**：P2
- **位置**：[`api/internal/pgstore/coldstart.go`](file:///c:/Users/User/diet-app/api/internal/pgstore/coldstart.go#L64-L70)（及 `#L144-L195`）。
- **問題與影響**：與其他 `pgstore` 檔保留 `NUMERIC::text` 不一致，存在浮點精度微幅誤差與多查詢撕裂讀取（torn read）風險。
- **建議改善**：將 `GetSubmission`、`ProductByGTIN` 包入 `RepeatableRead` 唯讀交易，並視規格評估對齊十進位字串。

#### [M-08] `httpmw.Recover` 500 回應缺少 `request_id` 且安全標頭缺 CSP / HSTS
- **嚴重程度**：Medium ｜ **面向**：錯誤處理 / 安全性 ｜ **優先順序**：P2
- **位置**：[`api/internal/platform/httpmw/httpmw.go`](file:///c:/Users/User/diet-app/api/internal/platform/httpmw/httpmw.go#L16-L24)（及 `#L70-L91`）。
- **問題與影響**：Panic 發生時違反 `api/CLAUDE.md`（5xx 須回 `request_id`）難以追查日誌；缺少 CSP/HSTS 縱深防禦。
- **建議改善**：於 `Recover` 回應帶入 `requestid.From(r.Context())`，並加入基線 CSP 與可選 HSTS。

#### [M-09] Go `aiclient` 硬編碼不加密 gRPC 且串流錯誤未自動包裝；Flutter 未接入 `gen/` 產碼
- **嚴重程度**：Medium ｜ **面向**：API 與前後端溝通 / 安全性 ｜ **優先順序**：P2
- **位置**：[`api/internal/platform/aiclient/client.go`](file:///c:/Users/User/diet-app/api/internal/platform/aiclient/client.go#L39-L47)（`#L88-L96`）；Flutter [`app/lib/features/scan/data/http_food_recognition_repository.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/data/http_food_recognition_repository.dart#L47-L63)、`http_diary_repository.dart:111-145`、`http_catalog_repository.dart:35-49`。
- **問題與影響**：跨機部署時無法透過設定啟用 gRPC TLS；串流呼叫端易漏包 `aiclient.FromError`；Flutter 缺必填欄位驗證且未知 `Job.status` 靜默回 `queued` 導致輪詢空轉 60 次。
- **建議改善**：`aiclient` 支援可選 TLS 憑證並包裝 `grpc.ClientStream` 的 `RecvMsg`/`SendMsg`；Flutter 接入 `openapi-generator` 或統一必填欄位檢查。

#### [M-10] Workbench 13 處 `as Promise<unknown> as Promise<...>` 繞過 OpenAPI 型別檢查
- **嚴重程度**：Medium ｜ **面向**：API 與前後端溝通 ｜ **優先順序**：P2
- **位置**：`FolderPicker.tsx:30,51`、`SweepMode.tsx:599,603,606`、`ResultStep.tsx:86,102`、`AdaptiveResults.tsx:23,141,159`、`BestFlow.tsx:117,127`、`E1Results.tsx:35-38,164,186`、`NamingPage.tsx:20-28,70,110,117`。
- **問題與影響**：因 `openapi/workbench.yaml` 使用 `FreeJson`，後端改名欄位時前端編譯不會報錯。
- **建議改善**：於 `workbench.yaml` 補齊具體 response schema 並重新 `make gen`。

#### [M-11] Python `FileCache`（VLM / OCR 磁碟快取）無容量上限、無 TTL、無淘汰
- **嚴重程度**：Medium ｜ **面向**：效能與資源管理 ｜ **優先順序**：P2
- **位置**：[`ai/src/dietai/adapters/cache.py`](file:///c:/Users/User/diet-app/ai/src/dietai/adapters/cache.py#L12-L47)、`adapters/llm/factory.py:59-61`、`server/__main__.py:86`。
- **問題與影響**：長期運行下快取目錄只增不減，有撐爆磁碟風險。
- **建議改善**：加入最大檔案數／容量上限與 LRU/TTL 清理機制。

#### [M-12] Python 停機未關閉 `OCR_EXECUTOR` 且 `ocr.close()` 與 `LockedOcr` 競態
- **嚴重程度**：Medium ｜ **面向**：錯誤處理與系統可靠性 ｜ **優先順序**：P2
- **位置**：[`ai/src/dietai/server/__main__.py`](file:///c:/Users/User/diet-app/ai/src/dietai/server/__main__.py#L208-L211)、[`ai/src/dietai/server/label.py`](file:///c:/Users/User/diet-app/ai/src/dietai/server/label.py#L29)、`adapters/ocr/paddle.py:194-203`。
- **問題與影響**：停機逾時仍有請求在跑時直接操作 `self._proc` 會引發執行緒競態，且執行緒池未回收。
- **建議改善**：由 `LockedOcr` 提供加鎖的 `close()` 並於 `finally` 關閉 `OCR_EXECUTOR`。

#### [M-13] Flutter 多處非同步競態條件與 `initState` 同步 `setState`
- **嚴重程度**：Medium ｜ **面向**：錯誤處理與系統可靠性 ｜ **優先順序**：P2
- **位置**：[`app/lib/features/scan/presentation/food_recognition_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/presentation/food_recognition_page.dart#L1126-L1171)、[`app/lib/core/auth/auth_state.dart`](file:///c:/Users/User/diet-app/app/lib/core/auth/auth_state.dart#L97-L141)、[`app/lib/features/diary/presentation/diary_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/diary/presentation/diary_page.dart#L210-L270)。
- **問題與影響**：目錄快速搜尋時舊回應覆寫新結果；登入未完成前登出可能被舊登入覆寫回已登入；刪除／編輯無防連點鎖。
- **建議改善**：加入遞增 `_requestId` 序號檢查、移除 `initState` 同步 `setState`、為卡片操作加 in-flight 狀態鎖。

#### [M-14] Flutter 任務輪詢遇單次暫時性網路錯誤即中止
- **嚴重程度**：Medium ｜ **面向**：錯誤處理與系統可靠性 ｜ **優先順序**：P2
- **位置**：[`app/lib/features/scan/presentation/food_recognition_page.dart`](file:///c:/Users/User/diet-app/app/lib/features/scan/presentation/food_recognition_page.dart#L458-L499)。
- **問題與影響**：行動網路瞬斷即停止輪詢，迫使使用者手動點擊重試。
- **建議改善**：對非 401/404 的網路錯誤允許連續退避重試 3 次。

#### [M-15] LLM 提示詞清理未跳脫 `<` / `>` XML 標籤
- **嚴重程度**：Medium ｜ **面向**：安全性 ｜ **優先順序**：P2
- **位置**：[`ai/src/dietai/recognition/rag.py`](file:///c:/Users/User/diet-app/ai/src/dietai/recognition/rag.py#L32-L37)（及 `#L194-L203`）。
- **問題與影響**：使用者 `hint` 可傳入 `</user_hint>` 干擾提示詞邊界（雖受規則 1 限制無法偽造熱量數字，但可干擾品名與克數推估）。
- **建議改善**：在 `_sanitize_prompt_text` 移除或替換 `<`、`>`。

#### [M-16] 開發模式（`WORKBENCH_DEV_TOOLS=1`）本機路徑白名單與 symlink / undo 邊界缺口
- **嚴重程度**：Medium ｜ **面向**：安全性 ｜ **優先順序**：P2
- **位置**：[`ai/src/dietai/devtools/folders.py`](file:///c:/Users/User/diet-app/ai/src/dietai/devtools/folders.py#L27-L31)、[`ai/src/dietai/devtools/images.py`](file:///c:/Users/User/diet-app/ai/src/dietai/devtools/images.py#L139-L161)、[`ai/src/dietai/devtools/rename_by_truth.py`](file:///c:/Users/User/diet-app/ai/src/dietai/devtools/rename_by_truth.py#L199)。
- **問題與影響**：`list_images` 未對 `p.resolve()` 檢查測試集 symlink；`rename_by_truth.undo` 未帶 `allowed_root`；`load_image` 讀檔前未先檢查 `stat().st_size`。
- **建議改善**：檢查 `is_test_split(p.resolve())`、`load_image` 先查檔案大小、補上 `allowed_root` 並考慮支援可選 `WORKBENCH_ALLOWED_ROOTS`。

#### [M-17] Python `RecognitionServicer` TTL 快取存在 Stampede、失敗重試風暴與鎖內重建
- **嚴重程度**：Medium ｜ **面向**：效能與資源管理 ｜ **優先順序**：P2
- **位置**：[`ai/src/dietai/server/recognition.py`](file:///c:/Users/User/diet-app/ai/src/dietai/server/recognition.py#L100-L184)。
- **問題與影響**：TTL 到期時多請求並發重查 DB；DB 故障沿用舊快取時未設 backoff 導致每筆請求重打失敗 DB；`CatalogRetriever` 與 `PortionCalibrator.fit` 在鎖內執行阻塞所有執行緒。
- **建議改善**：加入 single-flight 更新鎖、失敗 backoff（如 30s），並將索引／擬合移至鎖外。

#### [M-18] `deploy/docker-compose.yml` 缺健康檢查／重啟策略，以及 CI 缺資安掃描與 unpinned `@redocly/cli@latest`
- **嚴重程度**：Medium ｜ **面向**：測試與品質保證 / 套件與依賴管理 ｜ **優先順序**：P2
- **位置**：[`deploy/docker-compose.yml`](file:///c:/Users/User/diet-app/deploy/docker-compose.yml#L19-L76)、[`.github/workflows/ci.yml`](file:///c:/Users/User/diet-app/.github/workflows/ci.yml#L130-L235)。
- **問題與影響**：`minio`/`api`/`ai` 無 `healthcheck` 與 `restart: unless-stopped`、`api` 缺依賴 `minio` 且用 MinIO root 帳密；CI 缺 `govulncheck`/`npm audit`/secret scan，且 `@redocly/cli@latest` 可能造成非預期失敗。
- **建議改善**：補齊 Compose healthcheck／restart／依賴順序；固定 Redocly 版本並在 CI 加入依賴漏洞與密鑰掃描。

#### [M-19] Workbench `BestFlow` 上傳與真值送出缺少 `AbortSignal` 取消機制
- **嚴重程度**：Medium ｜ **面向**：效能與資源管理 ｜ **優先順序**：P2
- **位置**：[`workbench/src/pages/results/bestflow/items.ts`](file:///c:/Users/User/diet-app/workbench/src/pages/results/bestflow/items.ts#L71-L83)、[`workbench/src/pages/results/BestFlow.tsx`](file:///c:/Users/User/diet-app/workbench/src/pages/results/BestFlow.tsx#L167-L213)。
- **問題與影響**：使用者取消或離頁時，進行中的影像上傳與 `PUT .../truth` 不會中斷。
- **建議改善**：將 `AbortSignal` 傳入 `uploadImage` 與真值請求，於取消／卸載時 `abort()`。

#### [M-20] `ai/Dockerfile` 與 `pyproject.toml` 打包 5 個未使用且多數未鎖版的依賴
- **嚴重程度**：Medium ｜ **面向**：套件與依賴管理 ｜ **優先順序**：P2
- **位置**：[`ai/pyproject.toml`](file:///c:/Users/User/diet-app/ai/pyproject.toml#L23)（`#L33`）、[`ai/Dockerfile`](file:///c:/Users/User/diet-app/ai/Dockerfile#L8)。
- **問題與影響**：`pandas`、`scipy`、`pulp`、`pgvector`、`minio` 全專案未 import 卻打包進正式映像，徒增映像體積與攻擊面。
- **建議改善**：在實際實作模組五／向量檢索前，從正式 Dockerfile 移除未使用 extras 並為所有依賴加上版本上限。

#### [M-21] Flutter `pubspec.yaml` 使用無約束 `material_ui: any` 與未用依賴；多處巨型檔案與程式碼重複
- **嚴重程度**：Medium ｜ **面向**：Clean Code / 套件與依賴管理 ｜ **優先順序**：P2
- **位置**：[`app/pubspec.yaml`](file:///c:/Users/User/diet-app/app/pubspec.yaml#L36)（`#L41`）；巨型檔 `food_recognition_page.dart`（1,322 行）、`SweepMode.tsx`（1,130 行）、`appapi/handler.go`（892 行）、`scan_page.dart`（787 行）。
- **問題與影響**：`material_ui: any` 易在升級時引入破壞性變更；巨型檔案與重複驗證／格式化邏輯提高維護與審查成本。
- **建議改善**：將 `material_ui` 鎖定為 `^1.14.0`、移除 `cupertino_icons`；分階段拆分巨型頁面與 handler 並抽出共用驗證器／helper。

---

### Low（10 項）

| 編號 | 問題名稱 | 面向 | 涉及檔案與位置 | 建議改善（優先順序：P3） |
| --- | --- | --- | --- | --- |
| **L-01** | 測試檔名與 UI 文案暴露「模組四／五」內部編號，零星雙語標籤遺漏，UI 輸出原始 `$err` | Clean Code | `app/test/module4_recognition_diary_test.dart`, `scan_page.dart:109`, `insights_page.dart:18,37`, `diary_page.dart:113`, `profile_page.dart:205,257` | 改以業務領域命名；`ApiException` 只顯示 `message`；補齊「中文 · English」 |
| **L-02** | `pgstore.ImportFDAFoods` 逐筆迴圈執行 SQL（~8k–10k round-trips） | 效能 | `api/internal/pgstore/fda_import.go:71-173` | 屬離線 CLI 影響低，未來可改 `pgx.Batch` 加速 |
| **L-03** | `CreateSession` 每次登入執行過期 Session 清理、錯誤碼命名漂移與 OpenAPI 小落差 | API / DB | `pgstore/auth.go:54-60`, `workbench/errors.go:176` vs `appapi/handler.go:852`, `openapi/openapi.yaml:162,846,930` | 改背景定期清理；統一 `UNAUTHENTICATED`；補齊 OpenAPI 長度約束與說明 |
| **L-04** | `.github/CODEOWNERS` 仍為佔位帳號；`api/go.mod` 仍為 `github.com/your-org/diet-app/api` | Git / 規範 | `.github/CODEOWNERS:4-15`, `api/go.mod:1` | 替換為實際團隊帳號與模組路徑 |
| **L-05** | Python `server/rpc.py` 串流佇列無背壓、`TesseractEngine` 改全域變數且預設無逾時、`estimated_grams` 無上限 | 可靠性 | `server/rpc.py:198`, `adapters/ocr/tesseract.py:61-75`, `domain/recognition.py:44,106-114` | `asyncio.Queue(maxsize=64)`；Tesseract 預設 30s 逾時；`estimated_grams` 加上限（如 `10000`） |
| **L-06** | 死碼與測試殘留檔進版控 | Clean Code / Git | `app/lib/features/diary/data/fake_diary_repository.dart`, `auth_state.dart:31`, `ai/_photos_a.png/clean_0.png` | 清理未用檔案與誤追蹤的測試圖片目錄 |
| **L-07** | `Makefile` 與 CI 不一致（`npm install` vs `npm ci`、無 `-race`、`TODO`）及 Unix `dev.mjs` 停機孤兒行程 | 依賴 / 開發體驗 | `Makefile:34,45,51,61,95`, `workbench/scripts/dev.mjs:285-296` | 對齊 `npm ci` 與 `-race`；非 Windows 使用 `detached` process group 終止 |
| **L-08** | 文件與實作漂移（`sqlc`、`README.md` 漏目錄、`workbench/README.md` 過時路徑與「膠囊」描述） | 文件 | `api/CLAUDE.md:23`, `README.md:7-17`, `workbench/README.md:63,96-127`, `server/label.py:34` | 同步更新文件並補上 DB Schema、環境變數總表與部署指南 |
| **L-09** | `coldstart/validate.go` map 迭代非決定性、`prefill.go` 忽略 JSON 錯誤、重複 `contains`、`research/e4` 直接畫圖 | Clean Code | `coldstart/validate.go:169-174`, `coldstart/prefill.go:191-212`, `workbench/preprocessor.go:156`, `research/experiments/e4_recognition/make_synthetic.py:13` | 改用 slice 迭代、用 `slices.Contains`、E4 合成移入 `dietai.synthetic` |
| **L-10** | Flutter SSE 未檢查 `event:` 型別且未包裝 `FormatException`；Workbench 測試含 `act(...)` 警告 | 可靠性 / 測試 | `app/lib/core/api/api_client.dart:226-246`, `workbench/src/components/components.test.tsx`, `stage3.test.tsx` | SSE 過濾 `event == 'job'` 並包裝 `FormatException`；修正測試 `act(...)` 警告 |

---

### Info（4 項）
1. **Workbench CSV 匯出公式前綴**（`workbench/src/pages/multi/FolderMode.tsx:107`）：本機開發工具風險低，若檔名以 `=,+,-,@` 開頭且匯出給外部 Excel 開啟，可考慮加上前導單引號。
2. **Python `CachedVlmClient` / `CachedOcr` 並發 cache miss**：同一張新圖同時進入兩請求會重複呼叫一次外部 VLM，可依實際計費需求決定是否加 per-key single-flight。
3. **Python 正式碼使用 `assert` 做型別縮窄**（`server/app.py:93`、`server/recognition.py:104,139`、`server/workbench.py:495`）：若以 `python -O` 執行會失效，建議改為顯式判斷。
4. **尚未實作之既定排程模組**：模組五（`api/internal/profile`、`ai/src/dietai/analytics`、Flutter `InsightsPage`/`ProfilePage` 真實 API）、電子發票雙 QR（`api/internal/invoice`、`POST /invoices/parse` 501）、Flutter 持久化安全 Token（`flutter_secure_storage`）均為已記錄之待開發階段。

---

## 7. Technical Debt（技術債分析）

| 技術債類別 | 具體項目 | 未來維護成本與風險 |
| --- | --- | --- |
| **契約與產碼債** | Flutter 未接 `app/lib/gen/`；Workbench 13 處 `FreeJson` 雙重轉型；`api/CLAUDE.md` 殘留 `sqlc` 說明 | 每次修改 API 欄位需人工同步多處手寫 DTO，靜默 Runtime 失敗風險隨端點數倍增 |
| **巨型單檔債** | `food_recognition_page.dart` (1,322)、`SweepMode.tsx` (1,130)、`appapi/handler.go` (892)、`scan_page.dart` (787) | 新功能與修 bug 易互相干擾、PR 審查困難、元件重繪範圍過大且測試趨慢 |
| **併發與停機債** | Go `job.Service` 無取消與重啟回收；Python `RecognitionServicer` TTL Stampede；Go `auth.Service` 單機記憶體限流 | 擴充多實例或頻繁滾動部署時會出現孤兒任務、鎖定不共享與 DB 尖峰壓力 |
| **搜尋與快取擴展債** | `pgstore/items.go` 全表掃描 + NFKC Regex；`FileCache` 無容量上限 | 產品資料量或日活躍度成長後，搜尋延遲飆升且容器磁碟會被快取耗盡 |
| **營運與發佈債** | Dockerfile 權限／系統相依／未鎖版、Compose 缺 healthcheck、CI 缺 CVE/密鑰掃描、無 DB 備份與部署文件 | 進入正式上線階段時將產生高昂的臨時救火與合規補救成本 |

---

## 8. Improvement Roadmap（分階段改善計畫）

### Phase 1：Critical / High 風險修補（上線前阻斷項）
1. **修正 Flutter 對話框控制器生命週期（C-01）與 SSE／401 機制（H-04, H-06）**
   - *預期效益*：消除對話框崩潰、辨識畫面卡死與過期狀態錯亂。
   - *影響範圍*：`app/lib/core/api/`、`app/lib/features/scan/`、`app/lib/features/diary/`。
   - *修改風險*：低（局部 Widget 拆分與 `ApiClient` 集中回呼，易以 Widget 測試驗證）。
2. **修正 Go 優雅停機（H-01）、Body 上限（H-02）與 Fail-Closed 認證（H-03）**
   - *預期效益*：消除孤兒任務、修復 12 MiB 圖片上傳、杜絕新端點漏認證。
   - *影響範圍*：`api/internal/job/`、`api/cmd/server/`、`api/internal/appapi/`、`api/internal/recognition/`。
   - *修改風險*：中（涉及認證中介層與停機流程，須以既有與新增併發測試驗證無回歸）。
3. **修正 Python `PostgresPortionStore` `NULL` 崩潰（H-08）與錯誤細節遮罩（H-07）**
   - *預期效益*：避免校正載入中斷與敏感例外外洩。
   - *影響範圍*：`ai/src/dietai/adapters/db/calibration.py`、`adapters/llm/`、`server/rpc.py`。
   - *修改風險*：低（須同步確認工作台除錯訊息是否仍保留必要 `reason`）。
4. **加固容器與 Flutter Release 安全預設（H-05, H-09, H-10, H-11, H-12）**
   - *預期效益*：修復 Docker `pyzbar` 執行期缺件、消除 root 容器、鎖定映像版本、封閉 Release 任意讀檔與明文預設。
   - *影響範圍*：`api/Dockerfile`、`ai/Dockerfile`、`deploy/docker-compose.yml`、`app/android/`、`app/lib/core/api/api_config.dart`。
   - *修改風險*：低（須以 `docker compose up --build` 實測驗證）。

### Phase 2：架構與核心程式碼品質
1. 解除 Python `evaluation` ↔ `devtools` 循環依賴（M-01），抽離 `config_override.py`。
2. 修正 Flutter 分層滲漏（M-02）、非同步競態與輪詢重試（M-13, M-14），並將 `food_recognition_page.dart`、`scan_page.dart`、`appapi/handler.go`、`SweepMode.tsx` 逐步拆分為單一職責檔案（M-21）。
3. 補齊 `openapi/workbench.yaml` `FreeJson` 型別（M-10），評估接入 `app/lib/gen/`（M-09），修正 `diary.UpdateEntry` 交易一致性（M-04）與 `pgstore/coldstart.go` 快照隔離（M-07）。
   - *修改風險*：中（採小範圍、逐檔拆分，每步跑全套對應測試）。

### Phase 3：測試與安全性深化
1. 在 CI 補上 `govulncheck`、`npm audit`、secret scanning，並鎖定 `@redocly/cli` 版本（M-18）。
2. 補齊安全縱深：`crossSite` Origin scheme 與可信代理設定（M-06）、`httpmw` CSP/HSTS 與 `Recover` `request_id`（M-08）、`aiclient` 可選 TLS（M-09）、LLM `<`/`>` 跳脫（M-15）、`devtools` symlink/undo 檢查（M-16）。
3. 補齊 Flutter `ApiClient`/`AuthNotifier`/401 測試，修正 Workbench `act(...)` 警告（L-10），提升 Go `cmd/server` 與本機整合測試可執行性。
   - *修改風險*：低至中。

### Phase 4：效能、文件與套件優化
1. 資料庫補齊 FK 索引（M-05）與目錄搜尋 `pg_trgm` GIN 優化（M-03）；Go 加入 per-user 任務上限與 O(1) Auth LRU（M-05a, M-05b）。
2. Python `FileCache` 加入容量／TTL 上限（M-11）、`RecognitionServicer` 修正 TTL Stampede（M-17）、`OCR_EXECUTOR` 停機清理（M-12）、精簡 `ai/Dockerfile` 未使用依賴（M-20）；鎖定 `material_ui: ^1.14.0`（M-21）。
3. 清理 `ai/_photos_a.png/clean_0.png` 與死碼（L-06），同步更新 `README.md`、`workbench/README.md`、`api/CLAUDE.md` 並補上 DB Schema、環境變數與正式部署／備份文件（L-08）。
   - *修改風險*：低。

---

## 9. Final Assessment

1. **目前是否符合基本 Clean Code 原則？**
   **部分符合**。格式、型別、命名與核心純函式紀律極佳，但多個核心頁面與 handler 已膨脹至 800–1,300+ 行，且存在跨檔重複邏輯與少量死碼，需進行漸進式拆分。
2. **是否符合基本軟體工程要求？**
   **部分符合（接近良好）**。規格驅動、測試文化、Git 紀律與 CI 驗證遠勝一般專題；但優雅停機、資安 fail-closed 預設、容器最小權限與行動端連線生命週期仍須補強。
3. **是否具備良好的可維護性？**
   **具備良好基礎，但局部已有維護壓力**。清晰的 `CLAUDE.md`、ADR 與依賴反轉大幅降低理解成本；只要拆分巨型檔案並補齊前後端產生型別，長期維護成本可控。
4. **是否具備良好的可擴充性？**
   **具備中上水準的可擴充性**。新增前處理方法、辨識規則或 REST/gRPC 端點都有明確擴充點；但在多實例水平擴展與大量產品搜尋前，需處理單機記憶體狀態（Auth/Job）與目錄搜尋索引。
5. **是否適合進一步產品化？**
   **有條件適合**——架構路線正確且值得繼續產品化，但**必須先完成 Phase 1（Critical / High）修正**，並補齊正式部署、備份復原、Flutter Release 簽章與 CI 漏洞掃描後，方可對外上線。

### 最優先應改善的五個問題
1. **[C-01] Flutter 對話框退場動畫期間提前 `dispose()` `TextEditingController`**（直接造成操作崩潰）。
2. **[H-01] Go `job.Service` 優雅停機逾時與孤兒 `running` 任務**（每次部署／重啟都可能產生永久卡住的任務）。
3. **[H-03] Go `appapi` 認證採 fail-open 白名單**（高風險結構性資安隱患，修正成本極低）。
4. **[H-04] Flutter SSE 缺讀取逾時、離頁漏取消訂閱與回前景漏補齊**（行動網路下核心辨識流程易卡死並洩漏連線）。
5. **[H-08 + H-02] Python `PostgresPortionStore` SQL `NULL` 崩潰與 Go 12 MiB 影像 Base64 超出 16 MiB 上限**（兩者皆為明確可重現的執行期功能故障，且修補範圍極小）。

---

> **Phase 1 稽核完畢**。本報告所有結論均基於實際原始碼檢視與本機唯讀工具驗證，未修改任何專案原始碼。請確認報告內容與改善優先順序，待您授權後再進入 **Phase 2** 進行小範圍、漸進式修正與回歸驗證。
