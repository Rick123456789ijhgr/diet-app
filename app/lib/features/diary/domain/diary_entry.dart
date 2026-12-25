enum DiarySource {
  barcode,
  label,
  photoEstimate;

  String get displayLabel => switch (this) {
    DiarySource.barcode => '條碼 · Barcode',
    DiarySource.label => '標示 · Label',
    DiarySource.photoEstimate => '影像 · Photo',
  };
}

/// 單筆飲食紀錄的展示模型（數值由後端回傳，此處為假資料示範）。
class DiaryEntry {
  const DiaryEntry({
    required this.id,
    required this.mealLabel,
    required this.timeText,
    required this.foodName,
    required this.portionText,
    required this.energyKcal,
    required this.proteinG,
    required this.source,
    required this.confirmed,
  });

  final String id;
  final String mealLabel;
  final String timeText;
  final String foodName;
  final String portionText;
  final String energyKcal;
  final String proteinG;
  final DiarySource source;
  final bool confirmed;
}

abstract interface class DiaryRepository {
  Future<List<DiaryEntry>> fetchTodayEntries();
}
