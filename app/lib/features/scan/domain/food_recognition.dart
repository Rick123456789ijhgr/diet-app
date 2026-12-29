import 'dart:typed_data';

import 'package:material_ui/material_ui.dart';

/// 非同步任務狀態（對應 `Job.status`）。
enum RecognitionJobStatus {
  queued('queued', '排隊中 · Queued'),
  running('running', '辨識中 · Running'),
  succeeded('succeeded', '辨識完成 · Completed'),
  failed('failed', '辨識失敗 · Failed');

  const RecognitionJobStatus(this.apiValue, this.displayLabel);

  final String apiValue;
  final String displayLabel;

  bool get isTerminal => this == succeeded || this == failed;

  static RecognitionJobStatus fromApi(String? raw) {
    for (final v in values) {
      if (v.apiValue == raw) {
        return v;
      }
    }
    return RecognitionJobStatus.queued;
  }
}

/// 單筆食物的後端預覽營養素（十進位字串；null 表示資料庫缺值，非 0）。
class RecognitionNutrients {
  const RecognitionNutrients({
    this.energyKcal,
    this.proteinG,
    this.fatG,
    this.saturatedFatG,
    this.transFatG,
    this.carbohydrateG,
    this.sugarG,
    this.sodiumMg,
    this.missingFields = const [],
  });

  final String? energyKcal;
  final String? proteinG;
  final String? fatG;
  final String? saturatedFatG;
  final String? transFatG;
  final String? carbohydrateG;
  final String? sugarG;
  final String? sodiumMg;
  final List<String> missingFields;
}

/// 份量統計校正資訊（對應 `CalibrationInfo`）。
class CalibrationInfo {
  const CalibrationInfo({
    required this.factor,
    required this.level,
    required this.sampleCount,
  });

  final String factor;
  final String level; // item / category / global / none
  final int sampleCount;

  bool get isApplied => level != 'none' && level.isNotEmpty;
}

/// 辨識與校正後的單一候選食物項目（對應 `GroundedFoodItem`）。
class RecognizedFoodItem {
  const RecognizedFoodItem({
    required this.detectedName,
    this.matchedKind,
    this.matchedId,
    this.matchedName,
    this.matchReason,
    this.matchScore = 0.0,
    this.rawEstimatedGrams,
    this.calibratedGrams,
    this.calibration,
    this.nutrients,
    this.agreementRatio = 0.0,
    this.combinedConfidence = 0.0,
    this.warnings = const [],
    this.notes,
  });

  final String detectedName;
  final String? matchedKind; // product / food
  final String? matchedId;
  final String? matchedName;
  final String? matchReason;
  final double matchScore;
  final String? rawEstimatedGrams;
  final String? calibratedGrams;
  final CalibrationInfo? calibration;
  final RecognitionNutrients? nutrients;
  final double agreementRatio;
  final double combinedConfidence;
  final List<String> warnings;
  final String? notes;

  bool get isMatched =>
      matchedKind != null &&
      matchedKind!.isNotEmpty &&
      matchedId != null &&
      matchedId!.isNotEmpty;

  String get preferredName => (matchedName != null && matchedName!.isNotEmpty)
      ? matchedName!
      : detectedName;

  String get preferredGrams =>
      (calibratedGrams != null && calibratedGrams!.isNotEmpty)
      ? calibratedGrams!
      : (rawEstimatedGrams ?? '');
}

/// 辨識任務成功後的完整結果（對應 `RecognizeFoodResponse`）。
class RecognitionOutput {
  const RecognitionOutput({
    required this.items,
    required this.warnings,
    required this.promptVersion,
    required this.model,
    required this.sampleCount,
    required this.rawJson,
  });

  final List<RecognizedFoodItem> items;
  final List<String> warnings;
  final String promptVersion;
  final String model;
  final int sampleCount;
  final Map<String, dynamic> rawJson;
}

/// 非同步辨識任務（對應 `Job`）。
class RecognitionJob {
  const RecognitionJob({
    required this.id,
    required this.kind,
    required this.status,
    required this.createdAt,
    required this.updatedAt,
    this.result,
    this.error,
  });

  final String id;
  final String kind;
  final RecognitionJobStatus status;
  final RecognitionOutput? result;
  final String? error;
  final DateTime createdAt;
  final DateTime updatedAt;
}

/// 選取或拍攝後的食物照片位元組資料。
class PickedFoodPhoto {
  const PickedFoodPhoto({required this.bytes, required this.label});

  final Uint8List bytes;
  final String label;
}

typedef FoodPhotoPicker =
    Future<PickedFoodPhoto?> Function(BuildContext context);

abstract interface class FoodRecognitionRepository {
  Future<RecognitionJob> submitFoodPhoto({
    required Uint8List imageBytes,
    String? hint,
  });

  Future<RecognitionJob> getJob(String jobId);

  /// 透過 SSE（`GET /jobs/{id}/events`）即時接收任務更新；若連線中斷由呼叫端退回 `getJob` 輪詢。
  Stream<RecognitionJob> watchJobEvents(String jobId);
}

/// 將模組四英文警告代碼轉成雙語說明。
String recognitionWarningLabel(String code) {
  return switch (code) {
    'NO_FOOD_DETECTED' => '未偵測到食物 · No Food',
    'LOW_CONFIDENCE' => '低信心請確認 · Low Confidence',
    'UNMATCHED_FOOD' => '未對齊資料庫 · Unmatched',
    'MISSING_NUTRIENTS' => '部分營養素缺值 · Missing Data',
    'PORTION_UNCERTAIN' => '份量估計波動大 · Portion Uncertain',
    _ => code,
  };
}
