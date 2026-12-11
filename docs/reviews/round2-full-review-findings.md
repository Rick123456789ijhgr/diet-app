# 第二輪（M2）全專案 code review：問題清單

> 依據：[round2-full-review-plan.md](round2-full-review-plan.md)。
> 審查快照：`abd8542`（#109 合併後）。之後到 `2a1fc56`（#110）只改了文件，以下行號在 `2a1fc56` 上逐一重新核對過。
> 範圍：`api/`、`ai/`、`workbench/`、`research/`、`openapi/`、`proto/`、`db/`、`deploy/`；`app/`（Flutter）尚未建立，無法檢查。
> 方式：五個唯讀審查代理分頭審查（跨服務契約與寫入路徑、Go API、Python AI 服務、工作台與研究腳本、M1 回歸驗證），再由協調者逐項讀程式複核、去除重複並統一嚴重度。**審查期間沒有修改任何程式、規格、migration、產生碼、設定或測試**；重現用的暫存程式只放在 repo 之外（Go 用 `go test -overlay`）。沒有使用 test split 校準任何規則或門檻。

> **處理狀態（2026-12-12）：** 除 GO-3（#144）與 Q-5（#146、#147）的規格待 Rick 審外，全部處理完畢，見[一覽](#一覽)的「處理」欄；決策經過見 [round2-decisions.md](round2-decisions.md)。

## 使用方式

- 每項在[一覽](#一覽)表的「處理」欄標記：**修正**（開 `fix/` 分支，依專案規則附測試）、**維持**（寫明理由）、**待討論**。
- 「需人決策」標為「是」的項目涉及規格（`openapi/`、`proto/`）、migration、門檻或安全模型，依根目錄 `CLAUDE.md` 規則 3 須由人主導，**不可交給 AI 直接修正**。
- 證據欄的驗證程度：
  - **已重現**：實際執行程式或測試得到錯誤結果。
  - **讀程式**：逐行閱讀確認，沒有實際執行。
  - **推論**：依程式與外部系統（例如 PostgreSQL）的行為推演，需要實測才能定案。
- 嚴重度：
  - **P0**：會寫入錯誤真值，或可在未授權下取得資料。本輪沒有。
  - **P1**：功能失效、數值會錯，或有可行的安全／穩定性攻擊。
  - **P2**：邊界情況、縱深防禦、規範不一致。
  - **需確認**：行為可能是刻意的，需要人決定方向。

## 總結

- **沒有 P0。** 八條不可違反的規則在程式中都守住了：營養數值只在人工確認後寫入；產生碼與規格一致（已實際重新產生後比對）；Go 與工作台沒有 LLM 金鑰；migration 合併後未被修改；`research/` 只 import `dietai`；需要讀測試集的腳本都必須明確加 `--include-test`。規則 2 的資料庫層防線（唯讀帳號與 view）還沒建立，見 [Q-1](#q-1規則-2-的資料庫層防線尚未建立)。
- **P1 共 9 項，集中在三處：**
  - 冷啟動的前端與後端銜接（CS-1、CS-2）。
  - 營養標示讀取的數值與設定驗證（LB-1、LB-2、AI-1）。
  - Go 的認證與輸入上限（SEC-1～SEC-4）。
- **M1 回歸：** 第一輪記為「已修正」的項目在 HEAD 都還在，#96–#109 沒有回退任何修正。但其中 4 項只修了一部分，已併入本清單的 P2（AI-2、AI-7、AI-8），另有 1 項缺少防護測試（WB-5）。對照表見[附錄 A](#附錄-am1-修正回歸對照)。

## 一覽

| ID | 嚴重度 | 標題 | 需人決策 | 處理 |
| --- | --- | --- | --- | --- |
| [CS-1](#cs-1營養標示照片的預填值被前端自動儲存清掉) | P1 | 營養標示照片的預填值被前端自動儲存清掉 | 否 | 修正 #114 |
| [CS-2](#cs-2警告面板開著時改過的數字照原樣存入時不再檢查) | P1 | 警告面板開著時改過的數字，「照原樣存入」時不再檢查 | 否 | 修正 #114 |
| [LB-1](#lb-1ocr-誤讀被解析成錯誤數值且沒有警告) | P1 | OCR 誤讀被解析成錯誤數值，且沒有警告 | 是（新增警告代碼） | 修正 #128 |
| [LB-2](#lb-2labelreadconfig-接受-naninf巢狀-preprocess-不經驗證) | P1 | `LabelReadConfig` 接受 NaN／Inf，巢狀 `preprocess` 不經驗證 | 否 | 修正 #115 |
| [AI-1](#ai-1paddleocr-子行程沒有逾時也不會重啟) | P1 | PaddleOCR 子行程沒有逾時，也不會重啟 | 是（逾時秒數、錯誤代碼） | 修正 #127 |
| [SEC-1](#sec-1開發工具沒有檢查-host-標頭可被-dns-rebinding-利用) | P1 | 開發工具沒有檢查 Host 標頭，可被 DNS rebinding 利用 | 是（安全模型） | 修正 #126 |
| [SEC-2](#sec-2並行登入可繞過失敗次數上限) | P1 | 並行登入可繞過失敗次數上限 | 否 | 修正 #113 |
| [SEC-3](#sec-3登入帳號名稱不限長度失敗紀錄可耗盡記憶體) | P1 | 登入帳號名稱不限長度，失敗紀錄可耗盡記憶體 | 否 | 修正 #113 |
| [SEC-4](#sec-4app-api-沒有本文大小上限) | P1 | APP API 沒有本文大小上限 | 否（上限值可順便決定） | 修正 #112 |
| [CS-3](#cs-3round2-的捨入方向不一致也接受--0004) | P2 | `Round2` 的捨入方向不一致，也接受 -0.004 | 部分（改十進位字串屬規格） | 修正 #131 |
| [CS-4](#cs-4單位不一致的營養數值可進入草稿與產品) | P2 | 單位不一致的營養數值可進入草稿與產品 | 部分（錯誤代碼） | 修正 #132 |
| [CS-5](#cs-5兩人同時修正同一產品的營養數值後到者得到-500) | P2 | 兩人同時修正同一產品的營養數值，後到者得到 500 | 否 | 修正 #121 |
| [AI-2](#ai-2解碼炸彈在解碼後才擋m1-d5-只修了一部分) | P2 | 解碼炸彈在解碼後才擋（M1 D5 只修了一部分） | 否 | 修正 #116、#120 |
| [AI-3](#ai-3空的影像位元組回-internal) | P2 | 空的影像位元組回 `INTERNAL` | 否 | 修正 #116 |
| [AI-4](#ai-4ocr-快取鍵不含轉接器程式版本) | P2 | OCR 快取鍵不含轉接器程式版本 | 否 | 修正 #119 |
| [AI-5](#ai-5serving_rel_tol-是沒有作用的參數) | P2 | `serving_rel_tol` 是沒有作用的參數 | 是（是否保留） | 修正 #133 |
| [AI-6](#ai-6rename_by_truth-的檔名比對與路徑檢查) | P2 | `rename_by_truth` 的檔名比對與路徑檢查 | 否 | 修正 #118 |
| [AI-7](#ai-7開發用設定缺少有限值檢查與上限m1-h1h2h7-只修了一部分) | P2 | 開發用設定缺少有限值檢查與上限（M1 H1／H2／H7 只修了一部分） | 是（上限值） | 修正 #130 |
| [AI-8](#ai-8曲面退化沒算進幾何變化m1-b6-只修了一部分) | P2 | 曲面退化沒算進幾何變化（M1 B6 只修了一部分） | 否 | 修正 #117 |
| [WB-1](#wb-1找最佳流程結論頁換執行時暫時顯示上一次執行) | P2 | 找最佳流程結論頁：換執行時暫時顯示上一次執行 | 否 | 修正 #123 |
| [WB-2](#wb-2診斷檢視換圖時沿用舊影像的結果) | P2 | 診斷檢視換圖時沿用舊影像的結果 | 否 | 修正 #123 |
| [WB-3](#wb-3前端自行計算比例標示讀取頁可能顯示-nan) | P2 | 前端自行計算比例；標示讀取頁可能顯示 NaN% | 否 | 修正 #124；比例推算列為例外 #134 |
| [WB-4](#wb-4圖片批次命名的預覽查詢沒有傳-signal) | P2 | 圖片批次命名的預覽查詢沒有傳 `signal` | 否 | 修正 #124 |
| [WB-5](#wb-5m1-d13-缺少防護測試) | P2 | M1 D13 缺少防護測試 | 否 | 修正 #124 |
| [GO-1](#go-1要上線的路由在-5xx-時回傳內部錯誤原文) | P2 | 要上線的路由在 5xx 時回傳內部錯誤原文 | 是（推翻 M1 D9 的決定） | 修正 #135 |
| [GO-2](#go-2multipart-跨站請求沒有被擋下) | P2 | multipart 跨站請求沒有被擋下 | 是（安全說明） | 修正 #136 |
| [GO-3](#go-3if-match-是選填) | P2 | `If-Match` 是選填 | 是（規格） | 修正 #144（規格變更，待 Rick 審） |
| [GO-4](#go-4http-伺服器只設了-readheadertimeout) | P2 | HTTP 伺服器只設了 `ReadHeaderTimeout` | 否 | 修正 #122 |
| [GO-5](#go-5coldstart-核心套件-import-了-nethttp) | P2 | `coldstart` 核心套件 import 了 `net/http` | 否 | 修正 #120 |
| [GO-6](#go-6nutrition-套件接受-naninf) | P2 | `nutrition` 套件接受 NaN／Inf | 否 | 修正 #122 |
| [SPEC-1](#spec-1規格與實作不一致) | P2 | 規格與實作不一致 | 是（規格） | 修正 #137（規格） |
| [Q-1](#q-1規則-2-的資料庫層防線尚未建立) | 需確認 | 規則 2 的資料庫層防線尚未建立 | 是（migration） | 維持：等 Python 需要讀 DB 時再新增 migration；說明更正 #138 |
| [Q-2](#q-2含測試集的-e1-執行仍可逐張檢視失敗明細) | 需確認 | 含測試集的 E1 執行仍可逐張檢視失敗明細 | 是（研究方法） | 修正 #139 |
| [Q-3](#q-3從瀏覽器上傳可繞過測試集鎖定) | 需確認 | 從瀏覽器上傳可繞過測試集鎖定 | 是（研究方法） | 修正 #140 |
| [Q-4](#q-4adaptivepy-可在測試集結果上反覆試門檻) | 需確認 | `adaptive.py` 可在測試集結果上反覆試門檻 | 是（研究方法） | 修正 #141 |
| [Q-5](#q-5草稿沒有記錄欄位來源) | 需確認 | 草稿沒有記錄欄位來源 | 是 | 修正 #146、#147（規格變更，待 Rick 審） |
| [Q-6](#q-6冷啟動可建立店內碼產品) | 需確認 | 冷啟動可建立店內碼產品 | 是 | 修正 #142 |
| [Q-7](#q-7正式路徑回傳沒人使用的-png) | 需確認 | 正式路徑回傳沒人使用的 PNG | 是（proto） | 修正 #143（冷啟動仍呼叫兩次，原因見 PR） |
| [Q-8](#q-8兩套規格的營養數值表示法不同) | 需確認 | 兩套規格的營養數值表示法不同 | 是（規格） | 維持：2026-10-16 已同意的設計，A2 修正後兩位小數內不失真 |

---

## 一、確定錯誤

### P1

#### CS-1　營養標示照片的預填值被前端自動儲存清掉

- **位置：**
  - 前端：[SubmissionPage.tsx:227](../../workbench/src/pages/SubmissionPage.tsx#L227)（上傳後的處理）、[:131](../../workbench/src/pages/SubmissionPage.tsx#L131)（`dirty` 的判定）。
  - 後端：[coldstart/service.go:216](../../api/internal/coldstart/service.go#L216)（`prefillFromLabel`）、[:251](../../api/internal/coldstart/service.go#L251)（`SaveDraft` 整份取代）。
- **證據（讀程式；兩個代理獨立發現，協調者複核）：**
  1. 上傳營養標示照片時，Go 會把讀到的值填進草稿的空欄位，包括營養素、`serving_size`、`servings_per_package`、`content_unit`。
  2. 前端執行 `setSaved(normalize(next.draft))`，所以 `saved` 含預填值；但表單 `form` 只合併了 `barcode`。
  3. 表單轉出的草稿和 `saved` 不同，`dirty` 變成 true。約 800 ms 後自動儲存送出整份 `PUT /draft`，內容不含預填值。後端整份取代，預填值因此被清掉。按「確認」或離開頁面時也會先走這條儲存路徑。
  - 測試沒抓到，因為 MSW 假後端（`workbench/src/test/coldstart.ts`）上傳標示照片時只模擬條碼預填。
- **影響：** commit `1fdabef` 加入的預填功能在前端完全沒有作用。介面顯示「讀到 N 格，已預填空欄位」，表單卻是空的。失敗方向是安全的：不會寫入錯誤數值。
- **建議：**
  - 上傳回應回來後，對本機表單仍為空的欄位，以 `draftToForm(next.draft)` 的值填入。語意與後端「只填空欄位」相同，使用者正在輸入的欄位不覆蓋。
  - 假後端上傳標示照片時也要預填營養數值。
  - 補 Vitest：上傳標示照片 → 表單顯示預填值 → 自動儲存送出的本文仍含這些值。
  - 注意：修好後 [Q-5](#q-5草稿沒有記錄欄位來源) 的問題才會實際出現，兩項宜一起討論。

#### CS-2　警告面板開著時改過的數字，「照原樣存入」時不再檢查

- **位置：** [SubmissionPage.tsx:273](../../workbench/src/pages/SubmissionPage.tsx#L273)（記下當時的請求）、[:541](../../workbench/src/pages/SubmissionPage.tsx#L541)（帶 `accept_warnings: true` 重送）；後端 [coldstart/service.go:384](../../api/internal/coldstart/service.go#L384)。
- **證據（讀程式）：**
  - 後端的 `accept_warnings` 會放行所有一致性問題，不綁定是哪些問題，也不綁定草稿版本。
  - 422 警告面板開著時，表單仍可編輯。按「照原樣存入」時，前端會先 `flush()` 存入**目前**的表單，再帶 `accept_warnings: true` 確認。
  - 重現步驟：
    1. 確認後收到 422（例如糖大於碳水）。
    2. 面板還開著時，修改每 100 公克的值，不小心造成另一個換算不符。
    3. 勾選「我已核對」，按「照原樣存入」。
    4. 新的錯誤數字沒有經過任何提示，就寫進產品資料庫。
- **影響：** 人核對的是一組數字，寫進資料庫的是另一組，違反規則 1「寫入的數字須經人確認」的精神。
- **建議：**
  - 表單一變動（`!sameDraft`）就清除 `inconsistent` 狀態，要求重新確認；或在面板開啟期間把表單設為唯讀。
  - 補測試：422 之後修改任一欄位，斷言「照原樣存入」消失，再次確認時送出 `accept_warnings: false`。
  - 若要後端只放行特定問題或特定版本，屬規格變更，需由人主導。

#### LB-1　OCR 誤讀被解析成錯誤數值，且沒有警告

- **位置：**
  - [label_parsing/fields.py:73](../../ai/src/dietai/label_parsing/fields.py#L73)：`_QUANTITY` 正規式沒有前方邊界。
  - [fields.py:54](../../ai/src/dietai/label_parsing/fields.py#L54)、[:57](../../ai/src/dietai/label_parsing/fields.py#L57)：`saturated_fat`、`sugar` 的關鍵字。
  - [fields.py:145](../../ai/src/dietai/label_parsing/fields.py#L145)：`_find_keywords` 以子字串比對。
- **證據（已重現，`parse_fields` 加 `assign_cells`）：**
  1. 數字前一個字元被誤讀時，結果會變成另一個數：
     - `"蛋白質 O.5公克 1.7公克"`（0 讀成 O）解析成蛋白質每份 **5 g**，沒有警告。
     - `".5公克"` 也變成 5 g，`"l2.0公克"` 變成 2 g。
  2. 關鍵字沒有前方邊界：
     - 「多元不飽和脂肪」裡含「飽和脂肪」，`Polyunsaturated Fat` 裡含 `saturatedfat`。真正的飽和脂肪那行沒讀到數值時，會改用多元不飽和脂肪的數值。
     - 單字「糖」同理，「糖醇」那行的數值會被當成糖。
  3. 千分位規則把 `"0,500"` 讀成 500。
- **影響：** 冷啟動會把這些讀值預填成候選值。0.5 → 5 這類錯誤，人工核對時很難看出來。這違反 `reader.py`「對不上的格一律留空並附警告，不猜」的原則。
- **建議：**
  - 數值前加 lookbehind，例如 `(?<![\d.a-z])`。數字前面緊接 `o`／`l`／`.` 時，該列不填並附警告。
  - 關鍵字比對加前方邊界，或先比對排除詞（`不飽和`、`unsaturated`、`糖醇` 等），讓這些詞不歸到任何欄位。
  - `,` 前面只有一個 `0` 時，一律當成小數點。
  - 補測試：`O.5`、`.5`、`l2`、單元／多元不飽和脂肪、`Polyunsaturated`、`糖醇`、`0,500`。
- **需人決策：** 是。新增警告代碼會出現在 proto 與 Go 的警告清單。只改正規式、沿用既有的 `LABEL_UNIT_MISMATCH` 則不需要。

#### LB-2　`LabelReadConfig` 接受 NaN／Inf，巢狀 `preprocess` 不經驗證

- **位置：** [label_parsing/config.py:66-73](../../ai/src/dietai/label_parsing/config.py#L66-L73)；直接建構巢狀物件的是 [:68](../../ai/src/dietai/label_parsing/config.py#L68)。
- **證據（已重現，`config_from_override(LabelReadConfig, …)`）：**
  - `{"atwater_abs_tol": NaN}`、`{"atwater_rel_tol": Infinity}`、`{"serving_rel_tol": NaN}` 都被接受。容許值為 NaN 時 Atwater 檢查永遠不通過，為 Infinity 時永遠通過，等於關掉營養數值的一致性檢查。
  - `{"preprocess": {"enable_rectify": "no"}}` 被接受。字串 `"no"` 視為真，結果反而**開啟**校正，與使用者的意圖相反。
  - `{"preprocess": {"clahe_tile": 8.5}}` 被 int 欄位接受；`{"preprocess": null}` 要到 `read_label` 才變成 `INTERNAL`。
- **影響：** 工作台 ReadLabel（#107）與 E2 走這條路徑。前端的 `JSON.stringify` 會把 NaN 變成 null，所以只有直接呼叫 API 或從設定檔讀入時才會發生；巢狀欄位的型別錯誤則前端也送得出來。這違反 `ai/CLAUDE.md`「設定一律經 `config_from_override` 驗證」。
- **建議：**
  - `__post_init__` 一開始呼叫 `check_finite(self)`。
  - 巢狀物件改用 `config_from_override(LabelConfig, …)`，錯誤欄位名稱帶 `preprocess.` 前綴；不是 Mapping 也不是 `LabelConfig` 時丟錯。
  - 補一個泛用的參數化測試：對 `SCHEMA_CLASSES` 每個 float 欄位送 NaN，斷言丟 `ConfigError` 且欄位名稱正確。這樣以後新增的設定類別也會自動受到保護（同時涵蓋 [AI-7](#ai-7開發用設定缺少有限值檢查與上限m1-h1h2h7-只修了一部分)）。

#### AI-1　PaddleOCR 子行程沒有逾時，也不會重啟

- **位置：** [adapters/ocr/paddle.py:73](../../ai/src/dietai/adapters/ocr/paddle.py#L73)（`readline()` 沒有逾時）、[paddle.py:64](../../ai/src/dietai/adapters/ocr/paddle.py#L64)（啟動握手）；`adapters/ocr/locked.py`（全域互斥鎖）；[server/rpc.py:123](../../ai/src/dietai/server/rpc.py#L123)（共用預設執行緒池）。
- **證據（讀程式；沒有真實 PaddleOCR 環境可以實測）：**
  - 工作行程卡住時，持有 OCR 鎖的執行緒會一直停在 `readline`。之後每個 `ParseLabel` 都佔用一條預設執行緒池的執行緒等鎖。Go 端逾時只會取消 `await`，執行緒照樣被佔用（`rpc.py:121` 的註解也寫明了）。執行緒池耗盡後，`PreprocessService` 一併停擺。
  - 工作行程結束後不會重啟。之後每次呼叫都得到 `INTERNAL`，健康檢查卻仍回報 `SERVING`。
  - 啟動時 `ocr_from_env`（[server/\_\_main\_\_.py:95](../../ai/src/dietai/server/__main__.py#L95)）同步等待握手，第一次執行還要下載模型。下載卡住時，整個 gRPC 服務都起不來。
- **影響：** 一次 OCR 卡住，就會讓 Python 服務的所有 RPC 停擺，直到重啟。
- **建議：**
  - `_receive` 加讀取逾時（selector 或讀取執行緒），逾時就終止並重啟工作行程，回 `UNAVAILABLE`。啟動握手也要有逾時。
  - OCR 改用獨立、有上限的執行緒池。
  - 補測試：以不回應的假工作行程，斷言逾時後的錯誤代碼，並確認其他 RPC 不受影響。
- **需人決策：** 是。逾時秒數，以及是否新增錯誤代碼。

#### SEC-1　開發工具沒有檢查 Host 標頭，可被 DNS rebinding 利用

- **位置：** [workbench/handler.go:117-131](../../api/internal/workbench/handler.go#L117-L131)（最外層只檢查開發工具開關、Content-Type、本文上限）、[cmd/server/main.go:137-142](../../api/cmd/server/main.go#L137-L142)（`listenAddr`）。在 `api/` 搜尋 `r.Host`、`Origin`，都沒有結果。
- **證據（已重現，以 overlay 測試偽造標頭）：** 帶 `Host: rebind.attacker.example:8080` 與同名的 `Origin`，送 `application/json` 到 `/workbench/v1/dev/quality`，回 200，請求確實送到 Python。
- **攻擊情境：**
  1. 開發者執行 `make workbench`，同時在瀏覽器開著惡意網頁。
  2. 該網域把 DNS 改指到 127.0.0.1 後，瀏覽器認為頁面與 `:8080` 同源，可以送 JSON 而且讀得到回應。
  3. 開發工具不需登入，攻擊者因此可以：
     - 用 `/dev/folders` 列出本機資料夾；
     - 用 `/dev/image-naming/apply` 改名本機檔案；
     - 用 `/dev/e1/runs?root=` 讀取任意路徑下的執行結果。
  - 新版 Chrome 的 Local Network Access 會擋下一部分，其他瀏覽器不保證。沒有在真實瀏覽器實測。
- **影響：** `api/CLAUDE.md` 說「開啟開發工具時只監聽 127.0.0.1」就足以保護不需登入的開發工具，這個前提不成立。
- **建議：**
  - 開啟開發工具時加 Host 白名單：`localhost`、`127.0.0.1`、`[::1]` 加上設定的埠，可用設定覆寫。不符就回 403。
  - 要確認 Vite 代理（`make workbench-dev`）轉送的 Host 仍然會通過。
  - 補測試：外來 Host 回 403；localhost 與 127.0.0.1 正常回應。
- **需人決策：** 是。這等於修訂 `api/CLAUDE.md` 描述的安全模型。

#### SEC-2　並行登入可繞過失敗次數上限

- **位置：** [auth/auth.go:96-116](../../api/internal/auth/auth.go#L96-L116)。
- **證據（已重現，協調者複核）：**
  - `locked()` 只在進入 `Login` 時檢查一次，失敗紀錄要等密碼雜湊比對（同時最多 4 個）結束後才寫入。
  - overlay 測試同時送出 60 個錯誤密碼，60 個全部做了雜湊比對，沒有一個被鎖。設計上限是 15 分鐘內 10 次。
  - 現有的 `TestLoginLocksAfterRepeatedFailures` 只測循序請求，所以沒抓到。
- **影響：** 同一帳號的猜測次數只受 argon2 的處理速度限制，可以做線上暴力破解。
- **建議：**
  - 取得雜湊名額後再檢查一次 `locked`；或進入時先記一次失敗，成功後再清除。
  - 補測試：並行 N 次錯誤登入，實際做雜湊比對的次數不超過上限。
  - 是否另加每個 IP 的限制，需要人決定。

#### SEC-3　登入帳號名稱不限長度，失敗紀錄可耗盡記憶體

- **位置：** [auth/auth.go:97-99](../../api/internal/auth/auth.go#L97-L99)（`Login` 不檢查格式）、[:205-215](../../api/internal/auth/auth.go#L205-L215)（`recordFailure` 以原始帳號名稱當 map 鍵；超過 10000 筆時只清掉過期的紀錄）；`openapi/workbench.yaml` 的 `LoginRequest` 沒有 `maxLength`。
- **證據（已重現，協調者複核）：**
  - `usernamePattern`（3–32 碼，[auth.go:38](../../api/internal/auth/auth.go#L38)）只在 `CreateUser` 檢查。
  - overlay 測試送出約 900 KB 的帳號名稱，照樣做雜湊比對並記下失敗。JSON 本文上限是 1 MB，所以每筆最多約 1 MB。
  - 15 分鐘內換不同的帳號名稱反覆送出，紀錄不會過期，記憶體可以累積到數十 GB。
- **影響：** 不必登入就能讓 Go 伺服器記憶體耗盡。
- **建議：**
  - `Login` 一開始先用 `usernamePattern` 檢查，不符直接回 `ErrInvalidCredentials`。這個格式本來就公開，不會洩漏帳號是否存在。
  - failures map 加硬上限。
  - 補測試：超長或格式不符的帳號名稱回 401，而且不留在 failures 裡。

#### SEC-4　APP API 沒有本文大小上限

- **位置：** [appapi/handler.go:33-58](../../api/internal/appapi/handler.go#L33-L58)（`Register` 沒有套用 `http.MaxBytesReader`）。產生的程式碼會先完整解碼 JSON 本文，才呼叫 handler。
- **證據（已重現；協調者以 grep 確認 `MaxBytesReader` 只出現在工作台的 `limitBody`）：** 對 `POST /invoices/parse` 送出 64 MiB 的 JSON，伺服器全部讀完才回 501。
- **影響：** 這個端點不需登入。關閉開發工具時（也就是正式設定）伺服器監聽所有網卡，任何人都能讓伺服器配置大量記憶體。M1 D10 只修了工作台路由，#105 新增 `appapi` 時沒有跟著加。
- **建議：**
  - 在 `Register` 對 APP 路由統一套用 `MaxBytesReader`（例如 64 KB），超過回 413。
  - 補測試：超過上限的本文回 413，而且伺服器不會讀完整個本文。

### P2

#### CS-3　`Round2` 的捨入方向不一致，也接受 -0.004

- **位置：** [coldstart/validate.go:38](../../api/internal/coldstart/validate.go#L38)（`Round2`）、[:110](../../api/internal/coldstart/validate.go#L110)（`inRange`）；前端 [lib/coldstart.ts:74](../../workbench/src/lib/coldstart.ts#L74)（`parseNumber` 不限小數位數）。
- **證據（已重現）：**

  | 輸入 | `Round2` | PostgreSQL `NUMERIC(10,2)` |
  | --- | --- | --- |
  | 1.005 | 1 | 1.01 |
  | 0.285 | 0.28 | 0.29 |
  | 2.675 | 2.68 | 2.68 |

  - 原因是 float64 的二進位表示誤差，捨入方向不固定。
  - `-0.004` 經 `Round2` 變成 -0，而 `-0 >= 0` 為真，所以會通過範圍檢查，最後存成 0。
  - 草稿以原值存進 JSONB 並顯示給組員，確認時才捨入，人看到的數字和寫入資料庫的不同，也沒有提示。
  - 兩位小數以內的數值不會失真：pgx 以最短十進位字串編碼 float64，讀回 `NUMERIC(10,2)` 時可以精確往返。
- **影響：** 台灣的營養標示多為一位小數，實際發生的機率低；但 OCR 預填或手動輸入時仍可能出現三位小數。
- **建議：**
  - 最小修正：`validateDraft` 拒絕超過兩位小數與負值（回 `INVALID_DRAFT`），前端同步檢查，讓人看到的就是要存的值。
  - 補表格驅動測試：1.005、0.285、2.675、-0.004、0.001。
  - 是否改成十進位字串、與 APP 規格的 `Decimal` 一致，屬規格變更，見 [Q-8](#q-8兩套規格的營養數值表示法不同)。

#### CS-4　單位不一致的營養數值可進入草稿與產品

- **位置：**
  - 預填：[coldstart/prefill.go:69](../../api/internal/coldstart/prefill.go#L69)（每 100 的預填只看讀取結果本身的單位）、[:90](../../api/internal/coldstart/prefill.go#L90)（只在草稿單位空白時才填單位）。
  - 修正營養數值：[coldstart/service.go:365](../../api/internal/coldstart/service.go#L365)（`revise_nutrition` 只比對條碼，不比對單位）。
- **證據（讀程式）：**
  - 預填：草稿已填 `ml`，標示卻是每 100 公克時，每 100 的數值仍照填，單位維持 ml。現有的 `TestPrefillFromLabelKeepsHumanInput` 正是這個情境，但沒有檢查每 100 的值。`serving_size` 也不比對單位。
  - revise：每 100 的基準由 `products.content_unit` 決定，草稿寫 ml、產品是 g 時照樣存入。`add_images` 也會靜默忽略草稿中與產品不同的欄位，例如品名、淨重。
  - `NutritionIssues` 不檢查單位，所以單位錯配不會被任何確定性規則擋下。
- **影響：** 營養數值的基準可能錯誤，只能靠人眼發現。
- **建議：**
  - 預填時，草稿已有單位且與標示不同，就不預填每 100 的數值與 `serving_size`。
  - revise 時，草稿單位與產品不同就回 400，例如新增 `UNIT_MISMATCH`，或列為 `NUTRITION_INCONSISTENT` 的一項。
  - 補測試：兩個情境各一。
- **需人決策：** 新增錯誤代碼屬規格變更。

#### CS-5　兩人同時修正同一產品的營養數值，後到者得到 500

- **位置：** [pgstore/coldstart.go:314-328](../../api/internal/pgstore/coldstart.go#L314-L328)（`AddNutrition` 先標記舊版，再新增）、[:280-285](../../api/internal/pgstore/coldstart.go#L280-L285)（`ProductByID` 沒有 `FOR UPDATE`）。
- **證據（推論，本機沒有 PostgreSQL 可以實測）：** 在 READ COMMITTED 下：
  1. 交易 B 的 UPDATE 會等交易 A 提交。
  2. A 提交後，B 重新評估時舊版已經不是有效版本，所以 B 沒有更新任何列。
  3. B 的 INSERT 撞上 `nutrition_facts_current_idx`（23505），被轉成 500 `INTERNAL`，並帶出原始 SQL 訊息。
- **影響：** 唯一索引保住了資料，沒有損壞；但使用者看到的是 500，而不是可以處理的 409。
- **建議：**
  - revise 與 add_images 讀產品時改用 `SELECT … FOR UPDATE`；或把這個唯一索引衝突轉成領域錯誤，回 409。
  - 補 pgstore 整合測試：兩個 goroutine 同時 revise 同一產品，一個成功，一個得到可辨識的錯誤，而且有效版本剛好一筆。

#### AI-2　解碼炸彈在解碼後才擋（M1 D5 只修了一部分）

- **位置：** [devtools/images.py:71-79](../../ai/src/dietai/devtools/images.py#L71-L79)；呼叫端 [server/images.py:33](../../ai/src/dietai/server/images.py#L33)。Go 的 [coldstart/service.go:457](../../api/internal/coldstart/service.go#L457) 已經讀出寬高，但沒有設上限。
- **證據（已重現；協調者以 grep 確認）：**
  - `MAX_DECODE_PIXELS` 是在 `cv2.imdecode` 之後才檢查。註解說解碼時的記憶體峰值由 `OPENCV_IO_MAX_IMAGE_PIXELS` 限制，但全 repo 都沒有設定這個變數，實際用的是 OpenCV 預設的 2^30 像素（BGR 約 3.2 GB）。
  - 一張 117 KB 的 PNG（12000×10000）會先完整解碼成約 360 MB 才被拒絕。
  - Python 的 gRPC 伺服器沒有設定 `maximum_concurrent_rpcs`。
- **影響與嚴重度：**
  - 能走到這條路徑的是已登入工作台組員的冷啟動上傳，以及開發工具。開發工具的上傳可被跨站觸發，見 [GO-2](#go-2multipart-跨站請求沒有被擋下)。
  - APP 目前沒有影像上傳端點，所以列為 P2。**APP 開放影像上傳時，應升為 P1。**
- **建議：**
  - 在 `server/__main__.py` import `cv2` 之前執行 `os.environ.setdefault("OPENCV_IO_MAX_IMAGE_PIXELS", …)`。
  - Go 的 `inspectImage` 依已讀出的寬高先拒絕過大的影像，這是成本最低的一道防線。
  - 補測試：以子行程確認環境變數已生效；Go 端對宣稱 20000×20000 的 PNG 回 400。

#### AI-3　空的影像位元組回 `INTERNAL`

- **位置：** [devtools/images.py:71](../../ai/src/dietai/devtools/images.py#L71)。
- **證據（已重現）：** `decode_image(b"")` 丟的是 `cv2.error`，不是 `ValueError`，所以不會對應到 `IMAGE_DECODE_FAILED`，而是 `INTERNAL` 並記下 traceback。`evaluation/manifest.read_image` 已處理這種情況，這裡沒有。Go 的冷啟動會先擋空檔，所以只有其他呼叫端會碰到。
- **建議：** 先檢查 `if not data: raise ValueError(...)`，或攔截 `cv2.error`。補測試。

#### AI-4　OCR 快取鍵不含轉接器程式版本

- **位置：** [adapters/ocr/cache.py:41](../../ai/src/dietai/adapters/ocr/cache.py#L41)、[adapters/ocr/tesseract.py:60](../../ai/src/dietai/adapters/ocr/tesseract.py#L60)。
- **證據（讀程式）：**
  - 快取鍵是 `CACHE_VERSION|引擎名稱|影像雜湊`。修改 Tesseract 的分行邏輯或 `paddle_worker.py` 的框轉換時，快取不會自動失效，只能靠人記得更新 `CACHE_VERSION`。
  - 沒有指定 tessdata 時，鍵寫成 `tessdata=default`，系統語言包更新後仍會命中舊快取。
- **影響：** 實驗可能拿到舊程式的 OCR 結果，影響可重現性（實驗設計 7.2 節）。
- **建議：** 把轉接器原始檔的雜湊加進引擎名稱；使用預設 tessdata 時，也解析實際路徑並計算雜湊。

#### AI-5　`serving_rel_tol` 是沒有作用的參數

- **位置：** [label_parsing/reader.py:240](../../ai/src/dietai/label_parsing/reader.py#L240)（`to_nutrition_label`）、[validation.py:38-44](../../ai/src/dietai/label_parsing/validation.py#L38-L44)。
- **證據（讀程式；協調者以 grep 確認沒有任何地方設定 `net_weight_g`）：** 淨重從來沒有被解析出來，所以「每份×份數 = 淨重」的檢查永遠回傳 None。`serving_rel_tol` 卻標為可校準（`calibrate=True`），也顯示在工作台表單上。
- **影響：** 組員可能以為這個參數在做檢查，甚至拿它校準。
- **建議：** 在表單上標註「尚未使用」或暫時移除，直到能解析淨重為止。
- **需人決策：** 是否保留。

#### AI-6　`rename_by_truth` 的檔名比對與路徑檢查

- **位置：** [devtools/rename_by_truth.py:88-92](../../ai/src/dietai/devtools/rename_by_truth.py#L88-L92)（`_find`）、[:143](../../ai/src/dietai/devtools/rename_by_truth.py#L143)（`src = found[0]` 沒有經過 `guard_path`）。
- **證據（已重現，在 repo 外的暫存資料夾）：**
  - 遞迴模式會找到 `splits/test/` 底下的檔案並改名。
  - `IMG[1].jpg` 被 `rglob` 當成字元類別，會對到 **`IMG1.jpg`**，也就是把另一張照片改成這個條碼的檔名。規則化檔名中的條碼之後會被當成人工確認的真值（`best_flow.names_truth`），等於污染真值。
  - 非遞迴模式下，名稱含 `../` 可以跳出指定的資料夾。
- **影響：** 只有 CLI（`research/experiments/e1_barcode/rename_by_truth.py`）會走到。模組文件寫「路徑一律經 guard_path」，與實作不符。
- **建議：**
  - `src = guard_path(found[0])`。
  - 遞迴時逐檔比對 `p.name == name`，不要把名稱當成 glob 樣式。
  - 拒絕含路徑分隔字元的 ID。
  - 三個情境各補一個測試。

#### AI-7　開發用設定缺少有限值檢查與上限（M1 H1／H2／H7 只修了一部分）

- **位置：**
  - [devtools/degradations.py:174](../../ai/src/dietai/devtools/degradations.py#L174)：`Degradation.__post_init__` 沒有呼叫 `check_finite`。
  - [preprocess/config.py:590](../../ai/src/dietai/preprocess/config.py#L590)：`LadderConfig.scales` 沒有上限；同一類別的 `denoise_ksize`（[:478](../../ai/src/dietai/preprocess/config.py#L478)）、`locate_max_width`（[:521](../../ai/src/dietai/preprocess/config.py#L521)）也沒有上限。
  - [preprocess/config.py:92](../../ai/src/dietai/preprocess/config.py#L92)：`QualityConfig.blur_short_side` 沒有上限。
- **證據（已重現）：**
  - `Degradation`：`{"rotate_deg": NaN}` 與 `{"blur_sigma": NaN}` 回 `INTERNAL`，`{"gain": Infinity}` 不報錯但輸出全白影像。
  - `LadderConfig`：`{"scales": [500]}`、`{"denoise_ksize": 99999}` 都被接受。
  - `QualityConfig`：`{"blur_short_side": 2000000}` 被接受，前處理會把影像放大到這個短邊，必然記憶體不足。
  - #85 只處理了 FoodConfig，#99 只處理了 LabelConfig。
- **影響：** 只有開發工具路由會轉送設定覆寫（正式路徑的 Go 只送空設定），但一個請求就能讓 Python 服務記憶體不足。
- **建議：**
  - `Degradation` 加 `check_finite`。
  - 比照 #85、#99，以表單上限作為驗證上限；`scales` 也加上限。
  - 補測試：`test_ladder_config_rejects_out_of_range` 與 QualityConfig 的對應案例。[LB-2](#lb-2labelreadconfig-接受-naninf巢狀-preprocess-不經驗證) 建議的泛用 NaN 測試可以一併涵蓋。
- **需人決策：** 上限值需要人決定。這是工程防護上限，不是校準門檻，不涉及規則 7。

#### AI-8　曲面退化沒算進幾何變化（M1 B6 只修了一部分）

- **位置：** [server/workbench.py:155](../../ai/src/dietai/server/workbench.py#L155)；曲面參數在 [devtools/degradations.py:43](../../ai/src/dietai/devtools/degradations.py#L43)。
- **證據（讀程式）：**
  - 判斷條件只有 `d.rotate_deg != 0 or d.scale != 1`。
  - `curvature` 同屬幾何退化，會改變輸出寬度並重新對應每個 x 座標。所以只開曲面時，`quad`、`plates`、`plate_boxes` 這些位置真值仍原樣保留。
  - 這個條件在 #96 之前就是如此，#96 修 B6 時沿用了不完整的條件。
- **影響：** 合成標示或餐盤加上曲面後，工作台顯示錯誤的四角誤差與真值疊圖，而且沒有任何提示。
- **建議：**
  - 在 `Degradation` 加 `moves_pixels()`，涵蓋旋轉、曲面、縮放。
  - 補測試：nutrition 場景加 `{"curvature": 0.3}` 後，斷言 `quad` 被拿掉、`facts` 保留。

#### WB-1　找最佳流程結論頁：換執行時暫時顯示上一次執行

- **位置：** [results/bestflow/ResultStep.tsx:88](../../workbench/src/pages/results/bestflow/ResultStep.tsx#L88)（`placeholderData: (prev) => prev`）。
- **證據（讀程式）：**
  - 註解說只想在換準則時沿用舊結果，但換執行時也照樣沿用。
  - 從「過去的執行」開啟另一次執行時，載入期間畫面顯示舊執行的內容，標題卻是新執行的名稱，也沒有淡化。
  - 真值分頁的候選按鈕在這段期間仍可以按，會送出 `PUT /best-flow/runs/{新執行}/truth`，但圖片 ID 屬於舊執行。兩次執行若有同名但不同內容的圖片（例如不同手機拍的 `IMG_0001.jpg`），人工真值會寫到別張圖上。
- **影響：** 違反 `workbench/CLAUDE.md`「結果要與來源配對」，而且可能寫錯研究用的真值。
- **建議：**
  - 只在查詢鍵中的 `runName` 相同時才沿用舊結果；或在 `run.data.name !== runName` 時不顯示可寫入的元件。
  - 補測試：讓執行 B 延遲回應，先開 A 再開 B，斷言載入期間看不到 A 的真值按鈕。

#### WB-2　診斷檢視換圖時沿用舊影像的結果

- **位置：** [hooks/useRenderView.ts:42](../../workbench/src/hooks/useRenderView.ts#L42)（只比對檢視名稱，不比對 `imageId`）。
- **證據（讀程式）：** 換圖後、新的診斷檢視回來之前，主檢視仍顯示舊圖的直方圖、邊緣圖或遮罩，讀數卻已經是新圖的。這些檢視不經 `AnalysisFrame` 配對。
- **影響：** 短暫把舊圖的診斷畫面當成新圖的；不會寫入錯誤數字。
- **建議：**
  - 沿用條件加上 `prevQuery?.queryKey[1] === imageId`。
  - 補測試：換圖時讓檢視查詢延遲回應，斷言不顯示舊圖的檢視。

#### WB-3　前端自行計算比例；標示讀取頁可能顯示 NaN%

- **位置：** [inspect/LabelReadTask.tsx:202](../../workbench/src/pages/inspect/LabelReadTask.tsx#L202)、[:205](../../workbench/src/pages/inspect/LabelReadTask.tsx#L205)；[multi/SweepMode.tsx:1183](../../workbench/src/pages/multi/SweepMode.tsx#L1183)。
- **證據（讀程式）：**
  - `LabelTruth.from_dict` 接受 `{"header": {}}`，此時 `total` 為 0。頁面會顯示「0 / 0」「NaN%」，而且因為 `correct === total` 而標成通過。這與 M1 D15 是同一類錯誤，出在 #109 的新程式。
  - 參數掃描的「找不到」比例由前端以 `1 - rate - off` 推算，後端沒有提供這個欄位。
- **影響：** 兩處在一般情況下數學正確，但違反 `workbench/CLAUDE.md`「比例取自 API」。
- **建議：**
  - `total > 0` 時才顯示百分比與通過／未通過，否則顯示「—」；補一個 `total: 0` 的 mock 測試。
  - 「找不到」比例改由後端提供（需要改規格），或在文件中列為允許的例外。

#### WB-4　圖片批次命名的預覽查詢沒有傳 `signal`

- **位置：** [tools/NamingPage.tsx:100](../../workbench/src/pages/tools/NamingPage.tsx#L100)。
- **證據（讀程式）：** `queryFn: () => preview(submitted!)` 沒有傳入 `signal`，違反 `workbench/CLAUDE.md`「查詢函式要傳入 signal」。
- **影響：** 舊的預覽請求不會被取消，影響很小。
- **建議：** 傳入 `signal`。

#### WB-5　M1 D13 缺少防護測試

- **位置：** [inspect/BarcodeTask.tsx:125-138](../../workbench/src/pages/inspect/BarcodeTask.tsx#L125-L138)。
- **證據（讀測試；沒有實際還原程式驗證）：** 把 `usePairedResult` 換回 `analysis.shown`，或拿掉 `Math.min` 夾值，現有測試很可能仍全部通過。
- **建議：** 補兩個頁面測試：
  - 選了第 N 次嘗試後，改參數讓嘗試數變少，斷言送出的 `index` 不超過嘗試數減一。
  - 讓新影像的結果延遲回來，斷言下拉選單仍對應舊影像。

#### GO-1　要上線的路由在 5xx 時回傳內部錯誤原文

- **位置：** [workbench/errors.go:84](../../api/internal/workbench/errors.go#L84)。
- **證據（讀程式）：**
  - 未預期的錯誤會把 `err.Error()` 原樣回給前端，例如含主機與 DB 帳號名稱的 pgx 連線錯誤，或 [CS-5](#cs-5兩人同時修正同一產品的營養數值後到者得到-500) 的唯一索引訊息。
  - M1 的 D9 當時決定「開發工具方便除錯，等路由上線再改」。但 `/auth/*`、`/coldstart/*` 不受開發模式影響，也已有 `WORKBENCH_SECURE_COOKIE` 這類 HTTPS 部署設定，前提已經改變。
- **建議：**
  - 非 `/dev/` 路由改回固定訊息加 `request_id`，原文只寫進日誌（日誌已帶 `request_id`）。
  - 補測試：非開發路由遇到未預期錯誤時，本文不含原始錯誤字串。
- **需人決策：** 是。D9 當初由 Rick 決定，是否推翻需要再決定。

#### GO-2　multipart 跨站請求沒有被擋下

- **位置：** [workbench/handler.go:137-145](../../api/internal/workbench/handler.go#L137-L145)（`allowedBodyType`）。
- **證據（已重現）：**
  - 帶 `Origin: https://evil.example` 送 multipart 到 `/workbench/v1/dev/images`，回 201，影像已暫存到 Python。
  - `multipart/form-data` 和 `text/plain` 一樣是不經預檢的簡單請求，任何網頁都能送出。
  - JSON 路由不受影響：瀏覽器表單送出的 multipart 本文不是合法 JSON，會回 400。
- **影響：**
  - 開發工具的上傳可被任何網頁觸發，可以填滿暫存空間；結合 [AI-2](#ai-2解碼炸彈在解碼後才擋m1-d5-只修了一部分)，也能造成記憶體尖峰。
  - 冷啟動上傳需要 Cookie，SameSite=Lax 能擋住跨站請求；但同站的其他來源（localhost 的其他埠、正式部署的兄弟子網域）只要知道 submission UUID，就能替換照片。UUID 難以猜中，實際風險低。
- **建議：**
  - 有本文的寫入請求檢查 `Origin` 或 `Sec-Fetch-Site`，不是同源就拒絕；或要求自訂標頭。
  - 同時更正 `api/CLAUDE.md` 的說明。
  - 補測試：帶跨站 Origin 的 multipart 請求回 403。
- **需人決策：** 是（安全說明）。

#### GO-3　`If-Match` 是選填

- **位置：** `openapi/workbench.yaml` 的 `If-Match` 參數（`required: false`）；後端 [coldstart/service.go:293](../../api/internal/coldstart/service.go#L293) 的 `Confirm`。
- **證據（讀程式）：** 沒帶 `If-Match` 時，確認會直接寫入目前的草稿，而這份草稿可能已被他人修改。前端目前每次都有帶，所以只是縱深防禦的缺口。
- **建議：** `confirm` 與 `reject` 要求 `If-Match`，沒帶時回 428。
- **需人決策：** 是（規格變更）。

#### GO-4　HTTP 伺服器只設了 `ReadHeaderTimeout`

- **位置：** [cmd/server/main.go:79-83](../../api/cmd/server/main.go#L79-L83)。
- **影響：** 沒有 `ReadTimeout`／`IdleTimeout`，不需登入的登入端點與 APP API 可以被慢速傳送本文的連線長時間佔住。SSE 不能設 `WriteTimeout`，但另外兩個可以設。
- **建議：** 設定 `ReadTimeout` 與 `IdleTimeout`；若擔心大型上傳，可只對 multipart 路由放寬。

#### GO-5　`coldstart` 核心套件 import 了 `net/http`

- **位置：** [coldstart/service.go:14](../../api/internal/coldstart/service.go#L14)、[:453](../../api/internal/coldstart/service.go#L453)（只用到 `http.DetectContentType`）。
- **證據：** 套件文件寫「本套件不 import 資料庫、HTTP、gRPC」，根目錄 `CLAUDE.md` 也規定核心邏輯不得 import HTTP。
- **建議：** 改用檢查開頭位元組，或使用 `image.DecodeConfig` 回傳的格式名稱判斷。

#### GO-6　`nutrition` 套件接受 NaN／Inf

- **位置：** [nutrition/nutrition.go:54](../../api/internal/nutrition/nutrition.go#L54)、[:62](../../api/internal/nutrition/nutrition.go#L62)。
- **證據（讀程式）：** `grams < 0` 對 NaN 為 false，所以 NaN 會一路傳下去。這個套件目前沒有被任何程式 import。
- **建議：** 改成 `!(grams >= 0) || math.IsInf(grams, 0)`，並補測試。

#### SPEC-1　規格與實作不一致

- **位置與內容（讀程式）：**
  - `openapi/openapi.yaml`：
    - `/invoices/parse` 只列 200、400，實作一律回 501（[appapi/handler.go:71-73](../../api/internal/appapi/handler.go#L71-L73)）；規格列出的 `INVOICE_*` 錯誤代碼目前都不會產生。
    - 兩個端點都沒有記載實際會回的 503 `DB_UNAVAILABLE`、500 `INTERNAL`。
  - `openapi/workbench.yaml`：
    - 上傳照片的說明沒有提到讀取結果會預填草稿。
    - `TooLarge` 寫「超過 32 MB」，實作上限是 31 MB（[coldstart/service.go:70](../../api/internal/coldstart/service.go#L70)）。
- **建議：** 由規格負責人修訂規格，或決定讓實作配合規格。
- **需人決策：** 是（規格）。

---

## 二、需確認設計意圖

#### Q-1　規則 2 的資料庫層防線尚未建立

- **位置：** [db/migrations/000001_init.up.sql:16](../../db/migrations/000001_init.up.sql#L16)（仍是 TODO）、[deploy/docker-compose.yml:55](../../deploy/docker-compose.yml#L55)、`.env.example` 的 `AI_DB_USER`。
- **現況：**
  - 沒有任何 migration 建立 `diet_ai_readonly` 角色或供 Python 讀取的 view；但 docker-compose 已用這個帳號組出 Python 的 `DATABASE_URL`。
  - `.env.example` 寫「由 migration 建立 view 權限」，與事實不符。
  - `ai/src` 目前沒有任何 DB 程式，所以**現況沒有違規**。
- **待決定：** Python 開始讀 DB 之前，由人主導新增 migration，建立唯讀角色與 view。

#### Q-2　含測試集的 E1 執行仍可逐張檢視失敗明細

- **位置：** [results/E1Results.tsx:652-718](../../workbench/src/pages/results/E1Results.tsx#L652-L718)。
- **現況：** 加了 `include_test` 的正式執行，只鎖住影像本身。檔名、真值、解出內容、在哪一階成功、每一階的嘗試紀錄都可以逐張檢視。
- **疑點：** 逐張的失敗型態，正是調整階梯順序與門檻的直接依據。規則 7 只禁止看影像，還是也禁止看逐張明細？
- **可能做法：** 含測試集時只顯示彙整；逐張明細只列 dev 列，或整段鎖住。

#### Q-3　從瀏覽器上傳可繞過測試集鎖定

- **位置：** `workbench/src/hooks/useImagePipeline.ts` 的 `uploadImage`；`ai/src/dietai/devtools/images.py` 的 `guard_path`（只看路徑）。
- **現況：** 測試集鎖定只依路徑判斷。組員可以把 `data/splits/test` 裡的照片直接拖進「找最佳流程」上傳，選出推薦流程，後端無從得知來源。
- **可能做法：** Python 端以測試集影像的雜湊比對上傳內容；或至少在上傳步驟提示。

#### Q-4　`adaptive.py` 可在測試集結果上反覆試門檻

- **位置：** [research/experiments/e1_barcode/adaptive.py:101-106](../../research/experiments/e1_barcode/adaptive.py#L101-L106)（`--order`、`--gate` 可重複指定）、[:205-211](../../research/experiments/e1_barcode/adaptive.py#L205-L211)（輸出各量測值分組的成功率）。
- **現況：** `--tune` 遇到測試集會拒絕，但 `--gate "blur<100"`、`--order …` 可以在含測試集的結果上反覆嘗試，等於手動調參。文件只寫「測試集用凍結的順序」，程式沒有強制。
- **可能做法：** 含測試集時，`--gate` 與 `--order` 只接受策略檔或凍結檔；或在執行紀錄中記下每次評估。

#### Q-5　草稿沒有記錄欄位來源

- **現況：**
  - 草稿分不出哪些欄位是人輸入的、哪些是 OCR 預填的。
  - 「只填空欄位」的規則，會讓第一張（可能模糊或拍錯的）標示照片的讀值，在重傳較好的照片後仍然留著。
  - 品質檢查未通過時照樣預填（`api/internal/workbench/preprocessor.go`）。
- **疑點：** 規則 1 目前完全依賴人在介面上核對。[CS-1](#cs-1營養標示照片的預填值被前端自動儲存清掉) 修好後這個問題才會實際出現。
- **可能做法：** 草稿加預填來源標記；或重傳時，以新讀值取代「仍等於舊預填值」的欄位。

#### Q-6　冷啟動可建立店內碼產品

- **位置：** [coldstart/service.go:340](../../api/internal/coldstart/service.go#L340)（確認時只呼叫 `NormalizeGTIN`）；對照 [barcode/store.go](../../api/internal/barcode/store.go) 的 `ParseScan`。
- **現況：** 冷啟動可以建立店內碼（GS1 限定流通碼）產品，但 APP 查詢用 `ParseScan`，會擋掉店內碼，所以這類產品永遠查不到。店內碼在不同店家會重複使用，寫進全域的 GTIN 唯一表也會互相衝突。
- **可能做法：** 確認時改用 `ParseScan`，遇到店內碼回 400 `BARCODE_STORE_CODE`；或保留作為店家層級資料的預留。

#### Q-7　正式路徑回傳沒人使用的 PNG

- **位置：** [server/label.py:64](../../ai/src/dietai/server/label.py#L64)、[server/preprocess.py:86](../../ai/src/dietai/server/preprocess.py#L86)。
- **現況：**
  - 非開發模式下，回應一律附上處理後影像的 PNG；找不到表格時，這張影像是原圖解析度。
  - Go 冷啟動完全不使用這張影像。
  - 高解析度照片的 PNG 可能超過 32 MB 的 gRPC 上限，整個 RPC 失敗，預填也跟著失敗。沒有用實際照片量測，屬推測。
  - 冷啟動對同一張圖會先呼叫 `PreprocessLabel`，再呼叫 `ParseLabel`，前處理跑了兩次。
- **可能做法：** 請求加「不附影像」的旗標，或正式模式不附影像（涉及 proto）；冷啟動只呼叫 `ParseLabel` 一次。

#### Q-8　兩套規格的營養數值表示法不同

- **現況：** 工作台冷啟動 API 用 `number/double`，APP API 用十進位字串（`Decimal`）。這是 2026-10-16 已同意的設計。兩位小數以內不會失真（見 [CS-3](#cs-3round2-的捨入方向不一致也接受--0004)）。
- **待決定：** 是否統一；統一屬規格變更。

---

## 三、確認沒有問題的部分

- **產生碼：** oapi-codegen、openapi-typescript、buf 都實際重新產生到 repo 外再比對，與 `gen/` 完全一致；Python 的 `v1/` 只有工作目錄的 CRLF 差異。沒有手改的跡象。
- **proto 與 migration：** proto 歷史沒有刪除或重用欄位編號；migration 合併後未被修改。
- **APP 條碼查詢（#101–#106）：** NUMERIC 一律以 `::text` 讀出，不經浮點數；404 帶 `gtin`；只回傳有效版本；GTIN 校驗碼與店內碼判斷符合 GS1 規則。
- **冷啟動寫入路徑：**
  - 營養數值只在 `Confirm` 寫入，條件是已登入、鎖列、版本檢查，以及完整性與一致性檢查（或明確帶 `accept_warnings`）。
  - 舊版會標上 `superseded_at`，並有唯一索引保護；建立產品時以 savepoint 處理 GTIN 衝突。
  - 照片物件的取代與刪除順序正確。
- **認證：**
  - 密碼用 argon2id，以常數時間比較；帳號不存在時用假雜湊，回應時間不洩漏帳號是否存在。
  - token 是 32 bytes 的 CSPRNG，DB 只存 SHA-256；Cookie 為 HttpOnly、SameSite=Lax。
  - 改密碼會刪除該帳號的所有工作階段。
- **Python：**
  - 依賴方向正確，核心套件沒有 import adapters、grpc、DB 或 LLM 套件。
  - 開發模式閘門必須明確設為 `"1"`。
  - `guard_path` 擋得住 `TEST`、`test.`、NTFS 串流名稱等變形。
  - 十進位數全程不經 float；Wilson、McNemar、Holm、集群 bootstrap 與置換檢定的公式正確。
- **工作台：**
  - 沒有 `dangerouslySetInnerHTML`、`innerHTML`、`eval`；架構圖匯入經白名單驗證。
  - `useAnalysis`、`usePairedResult`、`AnalysisFrame` 的配對正確。
  - 冷啟動的數字解析不會把全形數字或逗號小數靜默轉換。
- **research：** 只 import `dietai` 與標準函式庫；所有隨機性都有 `--seed`。

## 四、無法檢查

- **Flutter APP（`app/`）：** 尚未建立，只有 `CLAUDE.md`。
- **DB 整合測試與並行情境：** 本機沒有 PostgreSQL，`TEST_DATABASE_URL` 未設定。[CS-5](#cs-5兩人同時修正同一產品的營養數值後到者得到-500) 只能推論。
- **工作台頁面層測試：** 本機 Node 24 與 msw／react-router 的 AbortSignal 不相容，頁面層 Vitest 有 53 項失敗（`main` 上也一樣，屬環境問題）。附錄 A 中頁面層的防護測試（C4、C5、D11、D12、D14、E8、E11、E15）存在，但這次沒有實際看到它們通過，請以 CI（Node 22）的結果為準。E2E 需要真實服務，也沒有執行。
- **真實 OCR 環境：** 沒有 PaddleOCR／Tesseract 環境，[AI-1](#ai-1paddleocr-子行程沒有逾時也不會重啟) 只能讀程式判斷。
- **真實瀏覽器：** [SEC-1](#sec-1開發工具沒有檢查-host-標頭可被-dns-rebinding-利用) 只用偽造標頭的單元測試驗證，各瀏覽器的實際攔截程度沒有測試。
- **其他：** `glmm.py`（混合 logit）只看了結構，沒有驗證數值正確性；測試集的影像沒有逐一檢查是否以複本或符號連結出現在其他資料夾。

**實際執行的測試（全部在 `abd8542`）：**

- `go test ./...`、`go vet ./...`：通過；DB 整合測試被略過。
- `pytest -m "not slow"`：全部通過，1 項略過。`mypy src` 沒有問題。
- research 的 `test_e1_scripts.py`：10 項通過。
- workbench 的 lib、components、scripts 測試：通過。

---

## 附錄 A：M1 修正回歸對照

逐項核對 [module1-code-review.md](module1-code-review.md) 記為「已修正」的項目在 `abd8542` 是否仍成立。

**仍成立，且有防護測試（或只改文件、註解）：**
A1–A6、B2、B3／F1／F2、B5、B7、B10、C1–C6、D1–D4、D6–D8、D10–D12、D14–D18、D20、D21、E1–E16、F3、F7–F9、G1–G5、H2–H6、I1–I10、J1–J8。

- D8、D10 的保護是在最外層的包裝，#108 新增的 ReadLabel 一併受到保護。
- C5 的「通過與否取自後端」，新的標示讀取頁也照做。

**照當時的決定維持：** B1、B4、B8、B9、D9、D19（部分修正）、F4–F6、G6。D9 的前提已經改變，見 [GO-1](#go-1要上線的路由在-5xx-時回傳內部錯誤原文)。

**只修了一部分，或缺少防護測試：**

| M1 ID | 現況 | 併入本清單 |
| --- | --- | --- |
| B6 | 旋轉、縮放已處理，曲面沒有 | [AI-8](#ai-8曲面退化沒算進幾何變化m1-b6-只修了一部分) |
| D5 | 只在解碼後檢查，解碼當下的峰值沒有限制 | [AI-2](#ai-2解碼炸彈在解碼後才擋m1-d5-只修了一部分) |
| H1 | 前處理的 5 個設定類別已處理，`Degradation`、`LabelReadConfig` 沒有 | [AI-7](#ai-7開發用設定缺少有限值檢查與上限m1-h1h2h7-只修了一部分)、[LB-2](#lb-2labelreadconfig-接受-naninf巢狀-preprocess-不經驗證) |
| H2／H7 | FoodConfig、LabelConfig 已加上限，LadderConfig、QualityConfig 沒有 | [AI-7](#ai-7開發用設定缺少有限值檢查與上限m1-h1h2h7-只修了一部分) |
| D13 | 修正仍在，但沒有防護測試 | [WB-5](#wb-5m1-d13-缺少防護測試) |
| D15 | 修正仍在；#109 的新頁面出現同類錯誤 | [WB-3](#wb-3前端自行計算比例標示讀取頁可能顯示-nan) |
