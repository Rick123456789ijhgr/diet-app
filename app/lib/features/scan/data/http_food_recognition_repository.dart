import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/api/api_client.dart';
import '../domain/food_recognition.dart';

/// 透過 Go API（`POST /recognition/food`、`GET /jobs/{id}`）執行模組四食物辨識。
class HttpFoodRecognitionRepository implements FoodRecognitionRepository {
  const HttpFoodRecognitionRepository(this._client);

  final ApiClient _client;

  @override
  Future<RecognitionJob> submitFoodPhoto({
    required Uint8List imageBytes,
    String? hint,
  }) async {
    final body = <String, dynamic>{
      'image_base64': base64Encode(imageBytes),
      if (hint != null && hint.trim().isNotEmpty) 'hint': hint.trim(),
    };
    final json = await _client.postJson(
      '/recognition/food',
      body,
      requestTimeout: const Duration(seconds: 30),
    );
    return _parseJob(json);
  }

  @override
  Future<RecognitionJob> getJob(String jobId) async {
    final json = await _client.getJson('/jobs/${Uri.encodeComponent(jobId)}');
    return _parseJob(json);
  }

  @override
  Stream<RecognitionJob> watchJobEvents(String jobId) async* {
    final path = '/jobs/${Uri.encodeComponent(jobId)}/events';
    await for (final data in _client.getSseDataEvents(path)) {
      final decoded = jsonDecode(data);
      if (decoded is Map<String, dynamic>) {
        yield _parseJob(decoded);
      }
    }
  }

  RecognitionJob _parseJob(Map<String, dynamic> json) {
    final rawResult = json['result'];
    return RecognitionJob(
      id: json['id'] as String? ?? '',
      kind: json['kind'] as String? ?? 'food_recognition',
      status: RecognitionJobStatus.fromApi(json['status'] as String?),
      result: rawResult is Map<String, dynamic>
          ? _parseOutput(rawResult)
          : null,
      error: _nonEmpty(json['error']),
      createdAt:
          DateTime.tryParse(json['created_at'] as String? ?? '') ??
          DateTime.now(),
      updatedAt:
          DateTime.tryParse(json['updated_at'] as String? ?? '') ??
          DateTime.now(),
    );
  }

  RecognitionOutput _parseOutput(Map<String, dynamic> json) {
    final rawItems = json['items'] as List<dynamic>? ?? const [];
    final rawWarnings = json['warnings'] as List<dynamic>? ?? const [];
    return RecognitionOutput(
      items: [
        for (final item in rawItems)
          if (item is Map<String, dynamic>) _parseItem(item),
      ],
      warnings: [
        for (final w in rawWarnings)
          if (w is String && w.isNotEmpty) w,
      ],
      promptVersion: json['prompt_version'] as String? ?? '',
      model: json['model'] as String? ?? '',
      sampleCount: (json['sample_count'] as num?)?.toInt() ?? 0,
      rawJson: Map<String, dynamic>.from(json),
    );
  }

  RecognizedFoodItem _parseItem(Map<String, dynamic> json) {
    final calMap = json['calibration'];
    final nutMap = json['nutrients'];
    final rawWarnings = json['warnings'] as List<dynamic>? ?? const [];
    return RecognizedFoodItem(
      detectedName: json['detected_name'] as String? ?? '',
      matchedKind: _nonEmpty(json['matched_kind']),
      matchedId: _nonEmpty(json['matched_id']),
      matchedName: _nonEmpty(json['matched_name']),
      matchReason: _nonEmpty(json['match_reason']),
      matchScore: (json['match_score'] as num?)?.toDouble() ?? 0.0,
      rawEstimatedGrams: _nonEmpty(json['raw_estimated_grams']),
      calibratedGrams: _nonEmpty(json['calibrated_grams']),
      calibration: calMap is Map<String, dynamic>
          ? CalibrationInfo(
              factor: _nonEmpty(calMap['factor']) ?? '1',
              level: _nonEmpty(calMap['level']) ?? 'none',
              sampleCount: (calMap['sample_count'] as num?)?.toInt() ?? 0,
            )
          : null,
      nutrients: nutMap is Map<String, dynamic>
          ? _parseNutrients(nutMap)
          : null,
      agreementRatio: (json['agreement_ratio'] as num?)?.toDouble() ?? 0.0,
      combinedConfidence:
          (json['combined_confidence'] as num?)?.toDouble() ?? 0.0,
      warnings: [
        for (final w in rawWarnings)
          if (w is String && w.isNotEmpty) w,
      ],
      notes: _nonEmpty(json['notes']),
    );
  }

  RecognitionNutrients _parseNutrients(Map<String, dynamic> json) {
    final rawMissing = json['missing_fields'] as List<dynamic>? ?? const [];
    return RecognitionNutrients(
      energyKcal: _nonEmpty(json['energy_kcal']),
      proteinG: _nonEmpty(json['protein_g']),
      fatG: _nonEmpty(json['fat_g']),
      saturatedFatG: _nonEmpty(json['saturated_fat_g']),
      transFatG: _nonEmpty(json['trans_fat_g']),
      carbohydrateG: _nonEmpty(json['carbohydrate_g']),
      sugarG: _nonEmpty(json['sugar_g']),
      sodiumMg: _nonEmpty(json['sodium_mg']),
      missingFields: [
        for (final f in rawMissing)
          if (f is String && f.isNotEmpty) f,
      ],
    );
  }

  String? _nonEmpty(Object? value) {
    if (value is String) {
      final trimmed = value.trim();
      return trimmed.isEmpty ? null : trimmed;
    }
    return null;
  }
}

final foodRecognitionRepositoryProvider = Provider<FoodRecognitionRepository>((
  ref,
) {
  return HttpFoodRecognitionRepository(ref.watch(apiClientProvider));
});
