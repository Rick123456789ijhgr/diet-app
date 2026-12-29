# 任務書：模組四「LLM 辨識與校正」實作

> 狀態：Phase 1–5（核心管線、gRPC、Go API／DB、APP 確認與紀錄、E4 消融評測骨架）已於工作區完成（待分批審核合併）；Phase 6–7（需變更 `openapi/`、`proto/` 或新增原生套件的項目）待規格審核後展開
> 對應：`docs/module-map.md` 模組四那行、ADR 0001、ADR 0006、`docs/tasks/m3-product-db.md` 第 2.2 與 11 節
> **規劃書 V3.2 不在 repo 中**：本任務書依模組一至三任務書移交介面與系統規則撰寫；若與規劃書 V3.2 原文細節有出入，以規劃書與組員決議為準並開新 PR 補齊。

---

## 1. 範圍與核心原則

**白話說明**：模組四負責以模組三的「有真值食物清單」約束、評測與校正外部 VLM／LLM 的飲食照片辨識結果，並提供使用者確認修正後寫入飲食紀錄的閉環，同時將歷史份量修正回流作為統計校正依據。

不可違反的專案規則：
1. **數字由程式決定（規則 1）**：提示詞禁止 VLM 輸出熱量與營養素；`parse_vlm_items_json` 以白名單主動丟棄 LLM 回傳的任何營養欄位；寫入飲食紀錄時的最終八項營養素一律由 Go `internal/nutrition` 依資料庫每 100 含量與確認克數計算。
2. **Go 是資料庫唯一寫入者（規則 2）**：Python 僅透過唯讀帳號（`ai_reader`）查詢 `ai_food_items_v1`、`ai_food_aliases_v1`、`ai_portion_observations_v1`。
3. **不訓練、不微調神經網路（規則 5）**：份量校正採階層式中位數比例＋向 `1.0` 收縮平滑＋上下界夾緊。
4. **API 金鑰只在 Python（規則 6）**：APP 與 Go 不得接觸 LLM 金鑰；外部 VLM 呼叫一律經 `adapters.llm.CachedVlmClient` 快取。
5. **測試集鎖定（規則 7）**：E4 消融評測一律經 `dietai.evaluation.read_manifest` 讀取 manifest，預設排除 `test` split。

---

## 2. 資料流

```
Flutter APP（拍照／確認修正）
  │ POST /recognition/food (Bearer)
  ▼
Go API（appapi → recognition → job 非同步排程）
  │ gRPC RecognitionService.RecognizeFood
  ▼
Python AI（server/recognition）
  ├─ 模組一 preprocess_food（依 RecognitionConfig.food 開關切菜／盤緣）
  ├─ 階段 1–2 RAG：有 hint 直接檢索；無 hint 時先粗辨識再檢索候選
  ├─ 自我一致性：多次取樣多數決濾幻覺＋中位數克數＋CV／低信心警告
  ├─ 資料庫對齊 → 階層統計份量校正（ai_portion_observations_v1）→ 預覽營養素
  ▼
Go API（GET /jobs/{id} 回傳候選結果）
  │ 使用者確認／修正克數後 POST /diary/entries
  ▼
Go diary.Service（依 product.ItemService + internal/nutrition 計算八項營養素）
  └─ 寫入 meal_entries、meal_entry_items（雙外鍵 product_id／food_id）
       └─ 透過 ai_portion_observations_v1 唯讀回饋給模組四統計校正器
```

---

## 3. 各 Phase 進度清單

| Phase | 範圍 | 狀態 |
| --- | --- | --- |
| Phase 1 | Python 資料契約（`domain/recognition.py`）、`VlmClient`、`LiteLlmVlmClient`、`CachedVlmClient`、`FakeVlmClient` | 已實作（待合併） |
| Phase 2 | RAG 檢索與候選約束提示（`recognition/rag.py`，含兩階段無提示檢索、`ml` 與廢棄率提示） | 已實作（待合併） |
| Phase 3 | 自我一致性多次取樣與彙整（`recognition/consistency.py`） | 已實作（待合併） |
| Phase 4 | 份量統計校正（`recognition/calibration.py`、`adapters/db/calibration.py`）、確定性數值替換（`recognition/grounding.py`）、端到端管線與切菜／盤緣整合（`recognition/pipeline.py`）、gRPC `RecognitionService`（`server/recognition.py`）、參數表單註冊（`devtools/configs.py`） | 已實作（待合併） |
| Phase 5 | Go 任務與飲食紀錄（`000005_diary`、`recognition`、`job`、`diary`、`pgstore/diary.go`、`appapi`）、Flutter 辨識確認頁（含改名自動解綁防護）、條碼結果加入紀錄、紀錄頁日期篩選、E4 消融評測套件（`evaluation/recognition.py`）與實驗腳本（`research/experiments/e4_recognition/`） | 已實作（待合併） |
| Phase 6 | `openapi/openapi.yaml` 新增：APP 品項關鍵字搜尋（`GET /catalog/items`，供確認頁重綁資料庫品項）、飲食紀錄編輯／刪除（`PATCH`/`DELETE /diary/entries/{id}`）、長時間任務 SSE 即時推播（`GET /jobs/{id}/events`）與 Go／Flutter 完整串接 | 已實作（待合併） |
| Phase 7（需規格審核） | `openapi/workbench.yaml` 與 `workbench.proto` 新增模組四工作台互動測試／消融頁（`workbench/src/pages/m4/`）；Flutter 引入相機／相簿套件（如 `image_picker`）與本地品質檢查壓縮；評估 pgvector 混合檢索與使用者修正回流別名審核機制 | 待規格審核 |

---

## 4. 驗收與合併前檢查

- 依規則 3，工作區內的規格檔（`db/migrations/000005_diary.*.sql`、`proto/dietai/v1/recognition.proto`、`openapi/openapi.yaml`）須由組員明確審核後，拆成短命分支分批 PR 合併。
- Python：`pytest`、`ruff check .`、`ruff format --check .`、`mypy`。
- Go：`go test ./...`、`go vet ./...`。
- Flutter（Flutter 3.50 / Dart 3.11 環境或 CI）：`dart format --output=none --set-exit-if-changed lib test`、`flutter analyze`、`flutter test`。
