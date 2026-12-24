// 介面文字：工作台標籤只寫中文；代碼維持英文，在這裡對應中文。
// 對照表的鍵為後端回傳的代碼；新增代碼時在這裡補上中文，沒補時畫面會直接顯示英文代碼（見檔尾的查詢函式）。

/** 前處理警告（PreprocessWarning）。APP 端另有自己的對照，不共用。 */
export const WARNING_TEXT: Record<string, string> = {
  TOO_BLURRY: '過於模糊',
  TOO_DARK: '過暗',
  TOO_BRIGHT: '過亮',
  LOW_RESOLUTION: '解析度不足',
  BARCODE_NOT_FOUND: '找不到條碼',
  BARCODE_UNCONFIRMED: '條碼結果未經確認',
  INVOICE_QR_PARTIAL: '只找到一個發票 QR',
  INVOICE_QR_NOT_FOUND: '找不到發票 QR',
  LABEL_NOT_LOCATED: '找不到標示表格框',
  GLARE_RETAKE: '反光過大，請重拍',
  DISH_NOT_FOUND: '切不出任何一道菜',
  // 營養標示讀取（label_parsing.reader.LabelReadWarning）
  LABEL_NO_FIELDS: '沒有讀到任何欄位',
  LABEL_BASIS_UNKNOWN: '判斷不出每份／每 100 公克欄，營養素未預填',
  LABEL_COLUMN_MISMATCH: '部分營養素的欄數不符，未預填',
  LABEL_UNIT_MISMATCH: '部分數值單位不符，未預填',
  LABEL_VALUE_SUSPECT: '部分數值疑似 OCR 誤讀（例如 O.5），未預填',
}

/** 後端錯誤代碼（Error.code）。 */
export const ERROR_TEXT: Record<string, string> = {
  INVALID_CONFIG: '參數不合法',
  INVALID_PARAMS: '參數不合法',
  INVALID_REQUEST: '請求格式錯誤',
  IMAGE_NOT_FOUND: '找不到暫存影像，正在重新上傳',
  IMAGE_DECODE_FAILED: '無法讀取影像，請確認檔案格式',
  IMAGE_REQUIRED: '請先選擇影像',
  IMAGE_TOO_LARGE: '影像太大（檔案上限 31 MB、像素上限 1 億）',
  SPLIT_LOCKED: '測試集已鎖定，不得讀取',
  CROSS_SITE_REQUEST: '不接受來自其他網站的寫入請求，請從工作台頁面操作',
  HOST_NOT_ALLOWED: '開發工具只接受從 localhost 開啟；其他主機名稱請設定 WORKBENCH_ALLOWED_HOSTS',
  AI_UNAVAILABLE: 'Python 服務沒有回應，請確認已用 make workbench 啟動',
  AI_TIMEOUT: 'Python 服務處理逾時',
  OCR_UNAVAILABLE: 'OCR 引擎無法使用',
  API_UNAVAILABLE: 'Go 主伺服器沒有回應，請確認已用 make workbench 啟動',
  NOT_IMPLEMENTED: '此功能尚未實作',
  NOT_FOUND: '找不到資源（開發工具可能未啟用）',
  DEV_TOOLS_DISABLED: '開發工具未啟用',
  NETWORK: '網路連線失敗',
  PATH_NOT_FOUND: '找不到路徑',
  INTERNAL: '伺服器內部錯誤',
  HTTP_ERROR: '請求失敗',
  // 登入與冷啟動上傳
  INVALID_CREDENTIALS: '帳號或密碼錯誤',
  UNAUTHORIZED: '尚未登入或登入已過期，請重新登入',
  DB_UNAVAILABLE: '資料庫或物件儲存未設定或無法連線',
  PRECONDITION_FAILED: '這筆上傳已被其他人修改，請重新載入',
  PRECONDITION_REQUIRED: '缺少版本資訊，請重新載入後再送出',
  SUBMISSION_CLOSED: '這筆上傳已確認或已退回，不能再修改',
  BARCODE_EXISTS: '此條碼的產品已存在',
  DRAFT_INCOMPLETE: '欄位尚未填完',
  NUTRITION_INCONSISTENT: '營養數值不一致',
  INVALID_BARCODE: '條碼不正確（須為 8、12、13 或 14 位數字且校驗碼正確）',
  BARCODE_STORE_CODE: '店內碼（GS1 限定流通碼）只在單一店家有意義，不能建立全域產品',
  BARCODE_MISMATCH: '草稿的條碼與指定的產品不同',
  UNIT_MISMATCH: '草稿的單位與產品不同，每 100 的數值基準不一致',
  TOO_MANY_ATTEMPTS: '登入失敗次數過多，請 15 分鐘後再試',
  INVALID_DRAFT: '輸入的欄位不合法',
  UNSUPPORTED_IMAGE: '不支援的影像格式（請用 JPEG 或 PNG）',
  // 產品資料庫（模組三 Phase 5）
  ALIAS_EXISTS: '這個品項已經有相同的別名',
  ALIAS_NOT_FOUND: '找不到這個別名',
  ALIAS_NOT_MANUAL: '食藥署匯入的俗名別名不可刪除，只能刪除手動別名',
  INVALID_ALIAS: '別名不可為空',
  AI_NOT_DEV_MODE: 'Python 服務未以開發模式啟動（WORKBENCH_DEV_TOOLS=1）',
}

/** 條碼逐步升級的各階（Rung）。 */
export const RUNG_TEXT: Record<string, string> = {
  raw: '原圖',
  gray: '灰階',
  binarize: '自適應二值化',
  sharpen: '銳化',
  denoise: '去雜訊',
  deskew: '旋轉校正',
  multiscale: '多尺度',
  otsu: 'Otsu 二值化',
  clahe: 'CLAHE',
  rotate: '旋轉',
  locate: '定位條碼',
  pipeline: '疊加流程',
}

/** 自適應策略的品質量測值（dietai.preprocess.features.QualityFeatures）。 */
export const FEATURE_TEXT: Record<string, string> = {
  blur: '模糊分數',
  brightness: '亮度',
  dark_ratio: '過暗比例',
  bright_ratio: '過亮比例',
  contrast: '對比',
  noise: '雜訊',
  impulse_ratio: '椒鹽比例',
  illumination: '光線不均',
  skew: '傾斜角',
  short_side: '短邊',
  glare_ratio: '反光比例',
}

/** E1 的判定結果（evaluation.Outcome）。 */
export const OUTCOME_TEXT: Record<string, string> = {
  correct: '正確',
  misread: '誤讀',
  missed: '漏讀',
  false_positive: '負樣本誤報',
  true_negative: '正確拒絕',
  error: '讀檔／處理錯誤',
}

/** 營養標示表格框的定位方法。 */
export const QUAD_METHOD_TEXT: Record<string, string> = {
  contour: '輪廓法',
  hough: '直線法',
}

/** 設定欄位分組（ParamInfo.group）。 */
export const GROUP_TEXT: Record<string, string> = {
  blur: '模糊',
  exposure: '曝光',
  resolution: '解析度',
  features: '量測值',
  binarize: '二值化',
  sharpen: '銳化',
  denoise: '去雜訊',
  deskew: '旋轉校正',
  barcode_locate: '條碼定位',
  verify: '驗證',
  zxing: '解碼器',
  label_steps: '步驟開關',
  locate: '表格定位',
  rectify: '透視校正',
  glare: '光斑',
  contrast: '對比增強',
  food_steps: '步驟開關',
  segment: '前景分割',
  dish_filter: '框過濾',
  plate: '盤緣橢圓',
  vlm: 'VLM 輸入',
  geometry: '幾何',
  optics: '光學',
  lighting: '光線',
  random: '隨機',
  label_read: '文字排版',
  label_checks: '邏輯驗證',
  // 未指定 group 的欄位
  '': '其他',
}

/** 照片種類（ImageKind）。 */
export const IMAGE_KIND_TEXT: Record<string, string> = {
  front: '包裝正面',
  barcode: '條碼',
  label: '營養標示',
}

/** 上傳狀態（SubmissionStatus）。 */
export const STATUS_TEXT: Record<string, string> = {
  draft: '草稿',
  confirmed: '已確認',
  rejected: '已退回',
}

/** 產品資料庫品項種類（CatalogItemKind）。 */
export const CATALOG_KIND_TEXT: Record<string, string> = {
  product: '包裝產品',
  food: '食藥署食物',
}

/** 產品資料庫每 100 數值來源（CatalogPer100Source）。 */
export const PER_100_SOURCE_TEXT: Record<string, string> = {
  label: '標示每 100',
  derived_from_serving: '由每份換算',
  fda_tw: '食藥署資料',
}

/** 食藥署食物資料類別（CatalogFoodDataCategory）。 */
export const FOOD_DATA_CATEGORY_TEXT: Record<string, string> = {
  sample_basic: '樣品基本資料',
  sample_average: '樣品平均值',
}

/** 營養素（Nutrients 的欄位）與單位。 */
export const NUTRIENT_TEXT: Record<string, string> = {
  energy_kcal: '熱量',
  protein_g: '蛋白質',
  fat_g: '脂肪',
  saturated_fat_g: '飽和脂肪',
  trans_fat_g: '反式脂肪',
  carbohydrate_g: '碳水化合物',
  sugar_g: '糖',
  sodium_mg: '鈉',
}
/** 營養素的單位，鍵與 NUTRIENT_TEXT 相同。 */
export const NUTRIENT_UNIT_TEXT: Record<string, string> = {
  energy_kcal: '大卡',
  protein_g: '公克',
  fat_g: '公克',
  saturated_fat_g: '公克',
  trans_fat_g: '公克',
  carbohydrate_g: '公克',
  sugar_g: '公克',
  sodium_mg: '毫克',
}

/** 草稿欄位（Draft 的欄位；確認時 missing 回傳的路徑）。 */
export const DRAFT_FIELD_TEXT: Record<string, string> = {
  barcode: '條碼',
  name: '品名',
  brand: '品牌',
  net_content: '淨重或容量',
  content_unit: '單位',
  serving_size: '每份份量',
  servings_per_package: '每包裝份數',
}

/** 容量單位（ContentUnit）。 */
export const UNIT_TEXT: Record<string, string> = { g: '公克', ml: '毫升' }

/** 營養數值不一致的種類（NutritionIssue.code）。 */
export const ISSUE_TEXT: Record<string, string> = {
  BASIS_MISMATCH: '每份與每 100 的數值換算不符',
  FAT_PARTS_EXCEED_FAT: '飽和脂肪加反式脂肪大於脂肪',
  SUGAR_EXCEEDS_CARBOHYDRATE: '糖大於碳水化合物',
}

/** 營養標示的基準（NutritionIssue.basis）。 */
export const BASIS_TEXT: Record<string, string> = {
  per_serving: '每份',
  per_100: '每 100',
  both: '每份與每 100',
}

/** 營養標示讀取的欄位（label_parsing.fields：表頭欄位與營養素）。 */
export const LABEL_FIELD_TEXT: Record<string, string> = {
  serving_size: '每一份量',
  servings: '份數',
  energy: '熱量',
  protein: '蛋白質',
  fat: '脂肪',
  saturated_fat: '飽和脂肪',
  trans_fat: '反式脂肪',
  carbohydrate: '碳水化合物',
  sugar: '糖',
  sodium: '鈉',
}

/** 營養標示讀取的欄基準（label_parsing：每份、每 100 公克、每 100 毫升）。 */
export const LABEL_COLUMN_TEXT: Record<string, string> = {
  per_serving: '每份',
  per_100g: '每 100 公克',
  per_100ml: '每 100 毫升',
}

// 查詢函式：找不到對照時退回原始代碼，未知代碼至少看得到內容，不會變成空白
/** 營養標示邏輯驗證規則（label_parsing.validation）。 */
export const RULE_TEXT: Record<string, string> = {
  atwater: '熱量與三大營養素推算',
  fat_breakdown: '飽和＋反式脂肪 ≤ 脂肪',
  sugar_le_carb: '糖 ≤ 碳水化合物',
  serving_times_count: '每份 × 份數 ≈ 淨重',
}

export const warningText = (code: string) => WARNING_TEXT[code] ?? code
export const errorText = (code: string) => ERROR_TEXT[code] ?? code
export const groupText = (group: string) => GROUP_TEXT[group] ?? group
export const rungText = (rung: string) => RUNG_TEXT[rung] ?? rung
export const featureText = (f: string) => FEATURE_TEXT[f] ?? f
/**
 * 「每個方法都執行」的方法代碼（evaluation.method_id）：多尺度帶倍率（multiscale@2 → 多尺度 ×2）、
 * 旋轉帶角度（rotate@90 → 旋轉 90°），疊加流程列出各步驟（pipeline@denoise+binarize →
 * 疊加：去雜訊＋自適應二值化；pipeline@multiscale:0.5+rotate:90 → 疊加：縮放 ×0.5＋旋轉 90°）。
 */
export function methodText(id: string): string {
  const at = id.indexOf('@')
  if (at < 0) return rungText(id)
  const rung = id.slice(0, at)
  const param = id.slice(at + 1)
  if (rung === 'multiscale') return `${rungText(rung)} ×${param}`
  if (rung === 'rotate') return `${rungText(rung)} ${param}°`
  if (rung === 'pipeline') return `疊加：${param.split('+').map(stepText).join('＋')}`
  return `${rungText(rung)}（${param}）`
}

/** 疊加流程的一個步驟（preprocess.config.parse_pipeline_step）：multiscale:0.5 → 縮放 ×0.5。 */
export function stepText(token: string): string {
  const [step = '', arg] = token.split(':')
  if (arg === undefined) return rungText(step)
  if (step === 'multiscale') return `縮放 ×${arg}`
  if (step === 'rotate') return `旋轉 ${arg}°`
  if (step === 'locate') return `定位條碼（框 ×${arg}）`
  return `${rungText(step)}（${arg}）`
}
export const outcomeText = (o: string) => OUTCOME_TEXT[o] ?? o
export const imageKindText = (k: string) => IMAGE_KIND_TEXT[k] ?? k
export const statusText = (s: string) => STATUS_TEXT[s] ?? s
export const nutrientText = (n: string) => NUTRIENT_TEXT[n] ?? n
export const issueText = (c: string) => ISSUE_TEXT[c] ?? c
export const unitText = (u: string) => UNIT_TEXT[u] ?? u
export const ruleText = (r: string) => RULE_TEXT[r] ?? r
export const labelFieldText = (f: string) => LABEL_FIELD_TEXT[f] ?? f
export const labelColumnText = (c: string) => LABEL_COLUMN_TEXT[c] ?? c
export const catalogKindText = (k: string) => CATALOG_KIND_TEXT[k] ?? k
export const per100SourceText = (s: string) => PER_100_SOURCE_TEXT[s] ?? s
export const foodDataCategoryText = (c: string) => FOOD_DATA_CATEGORY_TEXT[c] ?? c
