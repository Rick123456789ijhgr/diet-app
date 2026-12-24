// Package fda 解析衛生福利部食品藥物管理署「食品營養成分資料集」並整理成可寫入 foods 與 food_aliases 的結構。
//
// 本套件只做純解析與驗證，不碰資料庫或網路（依賴方向見根目錄 CLAUDE.md）；
// PostgreSQL 寫入由 internal/pgstore 實作 Store 介面，命令列入口在 cmd/fdaimport。
//
// # 資料來源與授權
//
//   - 資料集：政府資料開放平臺「食品營養成分資料集（8543）」
//     https://data.gov.tw/dataset/8543
//   - 提供機關：衛生福利部食品藥物管理署（每 3 個月更新）
//   - 下載網址：https://data.fda.gov.tw/data/opendata/export/20/csv
//     （下載為 ZIP，約 3.1 MB，內含 20_2.csv，約 66 MB，UTF-8 含 BOM）
//   - 授權條款：政府資料開放授權條款第 1 版（OGDL-Taiwan-1.0）
//   - 參考版本：檔案日期 2026-10-05，ZIP SHA-256 為
//     9aeb0cdbefad3f82be9b4089f044c8d0bc087a6b7453ba96832d126ff6ea3aa1
//   - 管理方式：原始檔案不進 git（任務書 docs/tasks/m3-product-db.md M3-D1），由匯入指令從本機讀取並記錄版本與 SHA-256。
//
// # 資料格式與欄位對照
//
// 20_2.csv 為長表格式：每一列代表「一個食物 × 一個分析項」。
// 匯入時依「整合編號」合併成一筆食物（同時納入「樣品基本資料」與「樣品平均值」兩種資料類別，2026-12-24 決議）：
//
//   - 整合編號     → Food.SourceCode（foods.source_code）
//   - 資料類別     → Food.DataCategory（foods.data_category：樣品基本資料 → sample_basic、樣品平均值 → sample_average）
//   - 樣品名稱     → Food.Name（foods.name）
//   - 樣品英文名稱 → Food.NameEn（foods.name_en，空值存 NULL）
//   - 食品分類     → Food.Category（foods.category，空值存 NULL）
//   - 內容物描述   → Food.Description（foods.description，空值存 NULL）
//   - 廢棄率       → Food.RefuseRate（foods.refuse_rate，0–100 百分比，空值存 NULL）
//   - 俗名         → Food.CommonNames（以逗號分隔，寫入 food_aliases，source = 'fda_common_name'）
//
// # 每 100 公克八大營養素對照
//
// 依「分析項」與「含量單位」對應到 product.Per100（數值皆以精確十進位字串處理，不經 float64，不捨入）：
//
//   - 修正熱量（kcal）       → Per100.EnergyKcal（2026-12-24 決議採「修正熱量」，扣除膳食纖維後更貼近人體實際吸收）
//   - 粗蛋白（g）            → Per100.ProteinG
//   - 粗脂肪（g）            → Per100.FatG
//   - 飽和脂肪（g）          → Per100.SaturatedFatG
//   - 反式脂肪（mg → ÷1000） → Per100.TransFatG（原檔為 mg，以純字串十進位換算成 g；若原檔已是 g 則原樣保留）
//   - 總碳水化合物（g）      → Per100.CarbohydrateG
//   - 糖質總量（g）          → Per100.SugarG
//   - 鈉（mg）               → Per100.SodiumMg
//
// # 非數值寫法處理規則（任務書 M3-D3）
//
// 所有數值欄位先去除頭尾空白（含全形空白）再判斷：
//
//   - 視為缺值（空字串／SQL NULL，不發警告）：""（空白）、"-"、"—"、"--"、"N/A"（不分大小寫）
//   - 視為 "0"（明確表示含量極低，不發警告）："未檢出"、"微量"、"ND"、"N.D."、"Tr"、"Tr."、"trace"（不分大小寫）
//   - 其餘非合法非負十進位數字（或超出範圍，例如負數、廢棄率 > 100）：記錄 Warning 並存為缺值（空字串／NULL），不猜測。
//
// # 版本與下架規則
//
//   - 版本格式一律須為合法的 YYYY-MM-DD 日期（例如 2026-10-05，見 ValidateVersion），
//     以便依字典序正確比較版本新舊。
//   - 匯入版本不可早於資料庫現有的有效版本（避免誤匯舊檔蓋掉新版）。
//   - 指定 ImportOptions.RetireMissing（命令列 --retire-missing）時，會把未出現在本次新檔中的舊版食物標記失效。
//
// （註：2026-10-05 版原檔的缺值僅出現空白；上述常見寫法一併列出以防後續更新版出現。）
package fda
