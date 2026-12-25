/// 冷啟動上傳需要的三類包裝照片。
enum ColdStartPhotoKind {
  front,
  barcode,
  label;

  String get displayLabel => switch (this) {
    ColdStartPhotoKind.front => '正面包裝 · Front',
    ColdStartPhotoKind.barcode => '條碼特寫 · Barcode',
    ColdStartPhotoKind.label => '營養標示 · Label',
  };

  String get hint => switch (this) {
    ColdStartPhotoKind.front => '拍清楚品名與品牌',
    ColdStartPhotoKind.barcode => '確認條碼數字完整清晰',
    ColdStartPhotoKind.label => '平拍表格、避開反光',
  };
}

/// 八項法定營養素欄位（與 OpenAPI `NutritionFacts` 對齊）。
const List<(String key, String label, String unit)> kColdStartNutrientFields = [
  ('energy_kcal', '熱量 · Energy', 'kcal'),
  ('protein_g', '蛋白質 · Protein', 'g'),
  ('fat_g', '脂肪 · Fat', 'g'),
  ('saturated_fat_g', '飽和脂肪 · Saturated Fat', 'g'),
  ('trans_fat_g', '反式脂肪 · Trans Fat', 'g'),
  ('carbohydrate_g', '碳水化合物 · Carbohydrate', 'g'),
  ('sugar_g', '糖 · Sugar', 'g'),
  ('sodium_mg', '鈉 · Sodium', 'mg'),
];

/// 驗證非負十進位字串且小數最多兩位（對齊第二輪審查 A2 / CS-3）。
final RegExp _decimal2Pattern = RegExp(r'^[0-9]+(\.[0-9]{1,2})?$');

bool isValidNonNegativeDecimal2(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) {
    return false;
  }
  return _decimal2Pattern.hasMatch(trimmed);
}

/// 後端一致性驗證結果（如 `atwater`、`sugar_le_carb`），APP 只顯示不自行計算。
class ColdStartCheckResult {
  const ColdStartCheckResult({
    required this.rule,
    required this.passed,
    required this.detail,
  });

  final String rule;
  final bool passed;
  final String detail;
}

/// 模擬／未來的 `/labels/parse` 回傳候選預填值。
class LabelPrefillResult {
  const LabelPrefillResult({
    required this.contentUnit,
    required this.servingSize,
    required this.per100,
    required this.checks,
    required this.warnings,
    required this.ocrEngine,
  });

  final String? contentUnit;
  final String? servingSize;

  /// key 為 `kColdStartNutrientFields` 的 key，value 為十進位字串。
  final Map<String, String> per100;
  final List<ColdStartCheckResult> checks;
  final List<String> warnings;
  final String ocrEngine;
}

/// 冷啟動草稿模型（所有數值保持十進位字串）。
class ColdStartDraft {
  const ColdStartDraft({
    required this.gtin,
    required this.name,
    required this.brand,
    required this.contentUnit,
    required this.servingSize,
    required this.servingsPerPackage,
    required this.netContent,
    required this.per100,
    required this.attachedPhotos,
    required this.prefilledFields,
  });

  final String gtin;
  final String name;
  final String brand;
  final String contentUnit;
  final String servingSize;
  final String servingsPerPackage;
  final String netContent;
  final Map<String, String> per100;
  final Set<ColdStartPhotoKind> attachedPhotos;

  /// 記錄仍為 OCR 預填且未經人工修改的欄位（對齊第二輪審查 C5 / Q-5）。
  final Set<String> prefilledFields;
}

/// 送審結果摘要。
class ColdStartSubmission {
  const ColdStartSubmission({
    required this.id,
    required this.statusLabel,
    required this.gtin,
    required this.productName,
  });

  final String id;
  final String statusLabel;
  final String gtin;
  final String productName;
}

/// 判斷某個欄位在重跑 OCR 預填時是否允許被新讀值覆蓋：
/// 空值或「仍為上次預填、尚未人工編輯」時才覆蓋（對齊 Q-5）。
bool shouldApplyPrefill({
  required String currentValue,
  required String fieldKey,
  required Set<String> prefilledFields,
}) {
  return currentValue.trim().isEmpty || prefilledFields.contains(fieldKey);
}

/// 冷啟動儲存庫介面；待 `/labels/parse` 與冷啟動 API 定案後替換為 HTTP 實作。
abstract interface class ColdStartRepository {
  Future<LabelPrefillResult> parseLabelPreview({required String gtin});

  Future<ColdStartSubmission> submitDraft(ColdStartDraft draft);
}
