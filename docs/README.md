# 文件索引

新增、改名或改變狀態時一併更新本表。研究規劃書（V3.2）不在 repo 中；文件裡的「規劃書 6.1」等章節編號指的是它。

## 先讀這些

| 文件 | 用途 |
| --- | --- |
| [`../CLAUDE.md`](../CLAUDE.md) | 專案規則（不可違反的 8 條）、溝通語言、常用指令 |
| [`../ONBOARDING.md`](../ONBOARDING.md) | 新組員上手 |
| [`module-map.md`](module-map.md) | 研究模組一至五 ↔ 各服務的程式套件 |

## 任務書（`tasks/`）：交給 AI 工具或組員實作，一個 Phase 一個 PR

| 文件 | 範圍 | 狀態 |
| --- | --- | --- |
| [`tasks/m1-preprocess.md`](tasks/m1-preprocess.md) | 模組一：影像前處理 | Phase 1–5 完成 |
| [`tasks/m2-barcode-invoice-label.md`](tasks/m2-barcode-invoice-label.md) | 模組二：條碼查詢、電子發票、營養標示讀取 | Phase 0–2、4、5 完成；Phase 3（電子發票）暫緩 |
| [`tasks/m3-product-db.md`](tasks/m3-product-db.md) | 模組三：產品資料庫（食藥署資料、別名、給 Python 的 `ai_*` view） | Phase 0–5 完成 |
| [`tasks/m4-llm-recognition.md`](tasks/m4-llm-recognition.md) | 模組四：LLM 辨識與校正（RAG、自我一致性、統計校正、飲食紀錄與 E4 消融） | Phase 1–5 實作完成（待分批審核合併）；Phase 6–7 待規格審核 |
| [`tasks/workbench-react.md`](tasks/workbench-react.md) | 開發工作台改版（React＋Go）與冷啟動上傳 | 已實作 |

## 架構決策（`adr/`）

| 文件 | 決策 | 狀態 |
| --- | --- | --- |
| [`adr/0000-template.md`](adr/0000-template.md) | 範本 | — |
| [`adr/0001-three-services-in-monorepo.md`](adr/0001-three-services-in-monorepo.md) | 三個服務放在同一個 repo | 已採納 |
| [`adr/0002-experiment-records.md`](adr/0002-experiment-records.md) | 實驗紀錄寫成本機資料夾（不用 MLflow／W&B） | 已採納 |
| [`adr/0003-workbench-react-go.md`](adr/0003-workbench-react-go.md) | 工作台改為 React，經 Go 存取 | 已採納 |
| [`adr/0004-preprocess-scope-static-photos.md`](adr/0004-preprocess-scope-static-photos.md) | 伺服器前處理只服務靜態照片；APP 即時掃描用現成套件 | 已採納 |
| [`adr/0005-preprocess-experiment-design.md`](adr/0005-preprocess-experiment-design.md) | 前處理實驗改為「每個方法都執行」，以原始樣本為統計單位 | 已採納 |
| [`adr/0006-module4-vlm-grounding-calibration.md`](adr/0006-module4-vlm-grounding-calibration.md) | 模組四 VLM 飲食辨識的資料庫約束、統計校正與雙層數值計算 | 已採納 |

## 實驗設計

| 文件 | 內容 |
| --- | --- |
| [`preprocess-experiment-design.md`](preprocess-experiment-design.md) | 模組一前處理實驗（E1 條碼、E2 營養標示、E3 發票 QR）的設計修訂版，ADR 0005 的依據 |

各實驗的執行方式與結果在 `research/experiments/eN_*/README.md`。

## 審查紀錄（`reviews/`）

| 文件 | 內容 | 狀態 |
| --- | --- | --- |
| [`reviews/module1-code-review.md`](reviews/module1-code-review.md) | 第一輪（M1）：模組一與工作台的疑似問題清單 | 已處理 |
| [`reviews/round2-full-review-plan.md`](reviews/round2-full-review-plan.md) | 第二輪（M2）：全專案 code review 的方法與範圍（「M2」是第二輪，不是模組二） | 已執行 |
| [`reviews/round2-full-review-findings.md`](reviews/round2-full-review-findings.md) | 第二輪（M2）：全專案問題清單（P1 9 項、P2 22 項、需確認 8 項，含 M1 回歸對照） | 已處理（全部合併） |
| [`reviews/round2-decisions.md`](reviews/round2-decisions.md) | 第二輪（M2）：其餘需人決定的項目與建議做法（勾選清單） | 已決議（全部照建議），已完成 |

## 工具

| 文件 | 內容 |
| --- | --- |
| [`codebase-memory-mcp.md`](codebase-memory-mcp.md) | 選用的程式碼圖索引（Claude Code 查呼叫鏈）：安裝、使用、移除 |
| [`../workbench/README.md`](../workbench/README.md) | 開發工作台：啟動、新增頁面 |

## 命名慣例

- 任務書：`tasks/m<模組編號>-<主題>.md`；跨模組的工具用主題命名（例如 `workbench-react.md`）。
- 審查：`reviews/module<N>-…`（針對單一模組）或 `reviews/round<N>-…`（全專案第 N 輪）。
- ADR：`adr/NNNN-標題.md`，格式見範本。
