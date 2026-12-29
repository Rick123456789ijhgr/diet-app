# 0006. 模組四 VLM 飲食辨識的資料庫約束、統計校正與雙層數值計算

- 狀態：已採納
- 日期：2026-12-29
- 決策者：專案團隊

## 情境

模組四需要整合外部 VLM 辨識餐盤照片，但存在四個關鍵風險與研究限制：
1. **LLM 幻覺與亂編營養素數字**：外部模型常自行估算錯誤熱量，或偶發多報畫面中不存在的食物（違反規則 1）。
2. **份量估計具系統性偏差，但不可微調模型**：專案規則 5 禁止訓練或微調神經網路，必須以可解釋的統計方法校正 VLM 份量偏差。
3. **無使用者提示時無法直接做文字 RAG**：使用者常只拍照片不輸入品名線索，單階段文字檢索在無 `hint` 時無法提供候選清單約束 VLM。
4. **Go 唯一寫入者與外鍵完整性**：飲食紀錄必須記錄 VLM 原始估計與使用者確認克數以回饋校正，同時遵守規則 2（Go 唯一寫入）與模組三雙外鍵規範（`product_id`、`food_id`）。

## 決策

1. **白名單解析＋Go 端權威計算（規則 1）**：
   - Python `domain.recognition.parse_vlm_items_json` 僅擷取白名單欄位（品名、估計份量、信心、候選索引、備註），主動丟棄任何 LLM 輸出的熱量或營養素。
   - Python `recognition.grounding` 產出之營養素僅供使用者確認頁**預覽**；正式寫入 `meal_entry_items` 時一律由 Go `diary.Service` 呼叫 `product.ItemService` 與純函式 `internal/nutrition` 重算八項營養素並寫入快照（缺值維持 `NULL`，不補 0）。
2. **可切換的兩階段 RAG＋自我一致性（支援 E4 消融）**：
   - 有 `hint` 時單階段檢索候選注入 prompt；無 `hint` 且 `enable_two_stage_rag=True` 時，先以低溫單次粗辨識取得初步品名，再檢索合併候選清單注入主辨識。
   - 主辨識以 `ConsistencyConfig` 多次取樣做多數決濾除偶發幻覺、對克數取中位數，並依投票一致度與變異係數標記 `LOW_CONFIDENCE`／`PORTION_UNCERTAIN`。
   - 所有階段透過 `RecognitionConfig.enable_*` 開關控制，供 `dietai.evaluation.recognition` 與 `research/experiments/e4_recognition` 執行消融實驗。
3. **階層式中位數比例＋向 `1.0` 收縮平滑份量校正**：
   - `PortionCalibrator` 透過唯讀 view `ai_portion_observations_v1` 讀取歷史 `(predicted_grams, actual_grams)`，依 `item → category → global → none` 階層套用「中位數比例 → 向 `1.0` 收縮 → 安全上下界夾緊」。
   - `RecognitionServicer` 對食物清單與歷史觀測值皆設 TTL 記憶體快取，避免每次請求全表掃描 PostgreSQL；DB 暫時失敗時沿用舊快取。
4. **雙可空外鍵＋確認頁改名防護**：
   - `meal_entry_items` 採 `product_id`、`food_id` 雙可空外鍵搭配 `CHECK (NOT (product_id IS NOT NULL AND food_id IS NOT NULL))`。
   - APP 確認頁在使用者修改已對齊品項的品名文字時自動解除舊的資料庫綁定（並提供一鍵還原），避免改了品名卻沿用舊品項 ID 計算錯誤營養素。

## 考慮過的其他方案

| 方案 | 優點 | 缺點 | 未採用原因 |
| --- | --- | --- | --- |
| 直接採用 VLM 輸出的熱量與營養素 | 開發最快、不需對齊資料庫 | 幻覺嚴重且不可驗證 | 違反不可違反規則 1 |
| 以使用者修正資料微調 VLM／份量回歸神經網路 | 潛在擬合能力較強 | 需要大量標註與 GPU、不可解釋 | 違反不可違反規則 5 |
| 在確認頁直接把 Python 預覽營養素寫進資料庫 | Go 不需再查一次 `ItemService` | 若用戶端篡改或修改克數會導致資料失真 | 違反規則 1（數值必須由 Go 確定性重算） |
| 僅在有 `hint` 時啟用 RAG | 少一次 VLM 呼叫 | 純拍照情境完全喪失候選約束 | 改為 `enable_two_stage_rag` 可開關，兼顧效果與消融比較 |

## 後果

- **好處**：全程確定性可稽核、抗幻覺與離群份量修正、不依賴模型微調即可隨使用累積逐步改善份量偏差，且完整支援 E4 消融實驗。
- **代價與後續**：
  - 無 `hint` 且開啟兩階段 RAG 會多 1 次粗辨識呼叫（可用快取與 `enable_two_stage_rag` 消融評估成本效益）。
  - 目前 APP 確認頁尚缺資料庫品項搜尋重綁 API，以及長時間任務 SSE 推播與工作台模組四頁面，列於 `docs/tasks/m4-llm-recognition.md` Phase 6–7 待規格審核後補齊。
