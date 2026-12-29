/// 餐別（對應 `openapi/openapi.yaml` 的 `meal_type`）。
enum MealType {
  breakfast('breakfast', '早餐 · Breakfast'),
  lunch('lunch', '午餐 · Lunch'),
  dinner('dinner', '晚餐 · Dinner'),
  snack('snack', '點心 · Snack'),
  unspecified('unspecified', '未指定 · Other');

  const MealType(this.apiValue, this.displayLabel);

  final String apiValue;
  final String displayLabel;

  static MealType fromApi(String? raw) {
    for (final v in values) {
      if (v.apiValue == raw) {
        return v;
      }
    }
    return MealType.unspecified;
  }
}

/// 一餐中的單一食物項目（營養數值皆為後端 Go 計算後的十進位字串；null 表示資料庫缺值，非 0）。
class DiaryEntryItem {
  const DiaryEntryItem({
    required this.id,
    required this.displayName,
    required this.confirmedGrams,
    this.itemKind,
    this.itemId,
    this.predictedGrams,
    this.energyKcal,
    this.proteinG,
    this.fatG,
    this.saturatedFatG,
    this.transFatG,
    this.carbohydrateG,
    this.sugarG,
    this.sodiumMg,
  });

  final String id;
  final String? itemKind; // product / food
  final String? itemId;
  final String displayName;
  final String? predictedGrams;
  final String confirmedGrams;
  final String? energyKcal;
  final String? proteinG;
  final String? fatG;
  final String? saturatedFatG;
  final String? transFatG;
  final String? carbohydrateG;
  final String? sugarG;
  final String? sodiumMg;
}

/// 一餐的完整飲食紀錄（對應 `DiaryEntry`）。
class DiaryEntry {
  const DiaryEntry({
    required this.id,
    required this.eatenAt,
    required this.mealType,
    required this.items,
    required this.createdAt,
    this.note,
    this.jobId,
  });

  final String id;
  final DateTime eatenAt;
  final MealType mealType;
  final String? note;
  final String? jobId;
  final List<DiaryEntryItem> items;
  final DateTime createdAt;
}

/// 建立飲食紀錄時的單一食物輸入（只送品項與確認克數，營養素一律由後端計算）。
class CreateDiaryItemInput {
  const CreateDiaryItemInput({
    required this.displayName,
    required this.confirmedGrams,
    this.itemKind,
    this.itemId,
    this.predictedGrams,
  });

  final String? itemKind;
  final String? itemId;
  final String displayName;
  final String? predictedGrams;
  final String confirmedGrams;
}

/// 建立飲食紀錄請求輸入（對應 `CreateDiaryEntryRequest`）。
class CreateDiaryEntryInput {
  const CreateDiaryEntryInput({
    required this.mealType,
    required this.items,
    this.eatenAt,
    this.note,
    this.jobId,
    this.rawRecognitionJson,
  });

  final DateTime? eatenAt;
  final MealType mealType;
  final String? note;
  final String? jobId;
  final Map<String, dynamic>? rawRecognitionJson;
  final List<CreateDiaryItemInput> items;
}

/// 修改飲食紀錄請求輸入（對應 `UpdateDiaryEntryRequest`）。
class UpdateDiaryEntryInput {
  const UpdateDiaryEntryInput({
    required this.items,
    this.eatenAt,
    this.mealType,
    this.note,
  });

  final DateTime? eatenAt;
  final MealType? mealType;
  final String? note;
  final List<CreateDiaryItemInput> items;
}

abstract interface class DiaryRepository {
  Future<List<DiaryEntry>> listEntries({
    DateTime? from,
    DateTime? to,
    int limit = 50,
  });

  Future<DiaryEntry> createEntry(CreateDiaryEntryInput input);

  Future<DiaryEntry> updateEntry(String entryId, UpdateDiaryEntryInput input);

  Future<void> deleteEntry(String entryId);
}
