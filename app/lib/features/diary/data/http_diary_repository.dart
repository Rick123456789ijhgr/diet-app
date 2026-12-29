import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/api/api_client.dart';
import '../../../core/auth/auth_state.dart';
import '../domain/diary_entry.dart';

/// 透過 Go API（`GET /diary/entries`、`POST /diary/entries`）讀寫飲食紀錄。
/// 所有營養素數值皆直接映射後端回傳結果，APP 端不做計算（規則 1）。
class HttpDiaryRepository implements DiaryRepository {
  const HttpDiaryRepository(this._client);

  final ApiClient _client;

  @override
  Future<List<DiaryEntry>> listEntries({
    DateTime? from,
    DateTime? to,
    int limit = 50,
  }) async {
    final query = <String, String>{'limit': limit.toString()};
    if (from != null) {
      query['from'] = from.toUtc().toIso8601String();
    }
    if (to != null) {
      query['to'] = to.toUtc().toIso8601String();
    }
    final list = await _client.getJsonList(
      '/diary/entries',
      queryParameters: query,
    );
    return [
      for (final raw in list)
        if (raw is Map<String, dynamic>) _parseEntry(raw),
    ];
  }

  @override
  Future<DiaryEntry> createEntry(CreateDiaryEntryInput input) async {
    final body = <String, dynamic>{
      'meal_type': input.mealType.apiValue,
      'items': [
        for (final item in input.items)
          <String, dynamic>{
            'display_name': item.displayName.trim(),
            'confirmed_grams': item.confirmedGrams.trim(),
            if (item.itemKind != null && item.itemId != null) ...{
              'item_kind': item.itemKind,
              'item_id': item.itemId,
            },
            if (item.predictedGrams != null &&
                item.predictedGrams!.trim().isNotEmpty)
              'predicted_grams': item.predictedGrams!.trim(),
          },
      ],
    };
    if (input.eatenAt != null) {
      body['eaten_at'] = input.eatenAt!.toUtc().toIso8601String();
    }
    if (input.note != null && input.note!.trim().isNotEmpty) {
      body['note'] = input.note!.trim();
    }
    if (input.jobId != null && input.jobId!.trim().isNotEmpty) {
      body['job_id'] = input.jobId!.trim();
    }
    if (input.rawRecognitionJson != null) {
      body['raw_recognition_json'] = input.rawRecognitionJson;
    }

    final json = await _client.postJson('/diary/entries', body);
    return _parseEntry(json);
  }

  @override
  Future<DiaryEntry> updateEntry(
    String entryId,
    UpdateDiaryEntryInput input,
  ) async {
    final body = <String, dynamic>{
      'items': [
        for (final item in input.items)
          <String, dynamic>{
            'display_name': item.displayName.trim(),
            'confirmed_grams': item.confirmedGrams.trim(),
            if (item.itemKind != null && item.itemId != null) ...{
              'item_kind': item.itemKind,
              'item_id': item.itemId,
            },
            if (item.predictedGrams != null &&
                item.predictedGrams!.trim().isNotEmpty)
              'predicted_grams': item.predictedGrams!.trim(),
          },
      ],
    };
    if (input.eatenAt != null) {
      body['eaten_at'] = input.eatenAt!.toUtc().toIso8601String();
    }
    if (input.mealType != null) {
      body['meal_type'] = input.mealType!.apiValue;
    }
    if (input.note != null) {
      body['note'] = input.note!.trim();
    }
    final json = await _client.patchJson(
      '/diary/entries/${Uri.encodeComponent(entryId)}',
      body,
    );
    return _parseEntry(json);
  }

  @override
  Future<void> deleteEntry(String entryId) async {
    await _client.deleteNoContent(
      '/diary/entries/${Uri.encodeComponent(entryId)}',
    );
  }

  DiaryEntry _parseEntry(Map<String, dynamic> json) {
    final rawItems = json['items'] as List<dynamic>? ?? const [];
    return DiaryEntry(
      id: json['id'] as String? ?? '',
      eatenAt:
          DateTime.tryParse(json['eaten_at'] as String? ?? '') ??
          DateTime.now(),
      mealType: MealType.fromApi(json['meal_type'] as String?),
      note: json['note'] as String?,
      jobId: json['job_id'] as String?,
      createdAt:
          DateTime.tryParse(json['created_at'] as String? ?? '') ??
          DateTime.now(),
      items: [
        for (final raw in rawItems)
          if (raw is Map<String, dynamic>) _parseItem(raw),
      ],
    );
  }

  DiaryEntryItem _parseItem(Map<String, dynamic> json) {
    return DiaryEntryItem(
      id: json['id'] as String? ?? '',
      itemKind: json['item_kind'] as String?,
      itemId: json['item_id'] as String?,
      displayName: json['display_name'] as String? ?? '',
      predictedGrams: json['predicted_grams'] as String?,
      confirmedGrams: json['confirmed_grams'] as String? ?? '',
      energyKcal: json['energy_kcal'] as String?,
      proteinG: json['protein_g'] as String?,
      fatG: json['fat_g'] as String?,
      saturatedFatG: json['saturated_fat_g'] as String?,
      transFatG: json['trans_fat_g'] as String?,
      carbohydrateG: json['carbohydrate_g'] as String?,
      sugarG: json['sugar_g'] as String?,
      sodiumMg: json['sodium_mg'] as String?,
    );
  }
}

/// 飲食紀錄的時間篩選範圍（對應 `GET /diary/entries?from=...&to=...`）。
enum DiaryDateFilter {
  today('今日 · Today'),
  last7Days('近 7 天 · 7d'),
  all('全部 · All');

  const DiaryDateFilter(this.label);

  final String label;
}

class DiaryDateFilterNotifier extends Notifier<DiaryDateFilter> {
  @override
  DiaryDateFilter build() => DiaryDateFilter.all;

  void select(DiaryDateFilter filter) {
    state = filter;
  }
}

final diaryDateFilterProvider =
    NotifierProvider<DiaryDateFilterNotifier, DiaryDateFilter>(
      DiaryDateFilterNotifier.new,
    );

final diaryRepositoryProvider = Provider<DiaryRepository>((ref) {
  return HttpDiaryRepository(ref.watch(apiClientProvider));
});

/// 取得目前登入者的飲食紀錄列表；未登入時回傳空清單而不發送請求。
final diaryEntriesProvider = FutureProvider<List<DiaryEntry>>((ref) async {
  final auth = ref.watch(authStateProvider);
  if (!auth.isAuthenticated) {
    return const [];
  }
  final filter = ref.watch(diaryDateFilterProvider);
  final now = DateTime.now();
  final todayStart = DateTime(now.year, now.month, now.day);
  final (from, to) = switch (filter) {
    DiaryDateFilter.today => (
      todayStart,
      todayStart.add(const Duration(days: 1)),
    ),
    DiaryDateFilter.last7Days => (
      todayStart.subtract(const Duration(days: 6)),
      todayStart.add(const Duration(days: 1)),
    ),
    DiaryDateFilter.all => (null, null),
  };
  return ref.watch(diaryRepositoryProvider).listEntries(from: from, to: to);
});
