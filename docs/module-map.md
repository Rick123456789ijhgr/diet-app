# 研究模組與程式套件對照表

規劃書以「模組一至五」敘述研究內容；程式碼則依業務領域命名。新增套件時請更新本表。

| 研究模組 | Flutter（app/lib/features） | Go（api/internal） | Python（ai/src/dietai） |
| --- | --- | --- | --- |
| 模組一 影像前處理 | `scan`（簡易品質檢查、壓縮） | — | `preprocess.quality`（品質檢查）、`preprocess.features`（自適應策略用的品質量測值）、`preprocess.adaptive`（規則式自適應策略：依量測值排出嘗試順序）、`preprocess.barcode`（條碼逐步升級，含固定角度旋轉 `rotate` 階、以 OpenCV 條碼偵測器定位後轉正裁切的 `locate` 階與疊加型固定流程 `pipeline` 階，流程步驟可帶參數縮放、旋轉）、`preprocess.decoders`（解碼器介面）、`preprocess.invoice_qr`（電子發票雙 QR 定位）、`preprocess.label`（營養標示：表格定位、透視校正、光斑、對比）、`preprocess.food`（食物照片：切出各道菜、盤緣橢圓、VLM 輸入縮放壓縮）、`preprocess.ops`（基本操作）、`preprocess.config`（門檻）、`preprocess.types`（共用型別）；`synthetic`（合成影像與條碼、已知程度的劣化、合成實驗資料集，以及由真實照片產生劣化變體的半合成資料集 `synthetic.variants`；測試與研究用）；`evaluation`（實驗評測：manifest、E1 批次執行與判定、「每個方法都執行」結果表與離線逐步升級、貪婪選擇（`evaluation.methods`）、Wilson／McNemar 與以原始樣本為單位的集群 bootstrap、Holm 校正（`evaluation.stats`）、混合效果邏輯迴歸（`evaluation.glmm`）、自適應策略的離線評估與門檻調整（`evaluation.adaptive`）、找最佳流程的真值推定與依確認真值重新判定（`evaluation.best_flow`）、以原始樣本為單位切分 dev／test 並寫出來源 manifest（`evaluation.splits`）、營養標示的真值格式與欄位評分（`evaluation.label`；逐格對應 `compare_fields` 與工作台共用）與 OCR 批次評估（`evaluation.label_run`）、電子發票 QR 的判定與離線逐步升級（`evaluation.invoice`）；`research/experiments/e1_barcode`、`e2_label`、`e3_invoice_qr` 只呼叫它） |
| 模組二 條碼、發票、營養標示 | `scan` | `barcode`（`ParseScan`：正規化與店內碼判斷；`Service.Lookup`：條碼查詢）、`product`（`Service.ByGTIN`：唯讀查詢，數值為十進位字串）、`appapi`（APP REST API 的轉接層：`GET /products/by-barcode/{code}`）、`invoice`、`coldstart`（營養標示照片的讀取值只預填草稿的空欄位：`prefill.go`）、`workbench.Preprocessor`（呼叫 `LabelService.ParseLabel`） | `server.label`（gRPC `LabelService.ParseLabel`；OCR 引擎依 `AI_OCR_ENGINE` 在啟動時建立，預設 `paddle:mobile`，經 `CachedOcr`＋`LockedOcr`）、`label_parsing`（讀取入口 `reader.read_label`：前處理 → OCR → 欄位解析 → 欄基準判斷 → 邏輯驗證，產品與 E2 共用；設定 `config.LabelReadConfig`；營養標示欄位解析 `fields`、OCR 介面與文字行排版 `ocr`、邏輯驗證 `validation`）、`adapters/ocr`（Tesseract；PaddleOCR 在獨立環境 `ai/.venv-paddle` 以子行程執行；結果經 `CachedOcr` 快取；gRPC 服務多執行緒共用時再包 `LockedOcr`）、`preprocess` |
| 模組三 產品資料庫 | — | `product` | `domain.food`（資料契約：`FoodItem`、`FoodCatalog` 介面、別名正規化 `normalize_alias`，與 Go 共用 `testdata/food_alias_normalize.json`）、`adapters/db`（唯讀；目前只有記憶體假實作 `InMemoryCatalog` 與示範資料 `sample_catalog.json`） |
| 模組四 LLM 辨識與校正 | `diary`（確認修正） | `diary`、`job` | `recognition`、`adapters/llm` |
| 營養計算（步驟 08） | — | `nutrition` | — |
| 模組五 營養分析與建議 | `insights`、`profile` | `profile` | `analytics` |
| 共用基礎 | `core` | `platform`、`appapi`（`openapi/openapi.yaml` 的 strict server，含 `/healthz`） | `domain`、`adapters`、`server` |
| 開發工作台（前端為 `workbench/`，React，ADR 0003） | — | `workbench`（`label_read.go`：營養標示讀取轉接）、`webui`（提供建置後的前端） | `server`（`WorkbenchService.ReadLabel`：營養標示讀取並以真值逐格比對，與 `LabelService.ParseLabel` 共用 `LabelServicer.read`）、`devtools`（找最佳流程：`devtools.best_flow`） |
| 冷啟動上傳（任務書 2.6 節） | — | `coldstart`（流程與規則）、`auth`（組員登入）、`barcode`（GTIN）、`pgstore`（PostgreSQL）、`platform/objstore`（MinIO） | `preprocess`（經 gRPC） |
