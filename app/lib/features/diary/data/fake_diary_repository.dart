import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../domain/diary_entry.dart';

/// 模組四尚未提供 API 前使用的假資料儲存庫。
class FakeDiaryRepository implements DiaryRepository {
  const FakeDiaryRepository();

  @override
  Future<List<DiaryEntry>> fetchTodayEntries() async {
    return const [
      DiaryEntry(
        id: 'demo-1',
        mealLabel: '早餐 · Breakfast',
        timeText: '08:15',
        foodName: '無糖高纖豆漿',
        portionText: '1 瓶（400 ml）',
        energyKcal: '148',
        proteinG: '16.0',
        source: DiarySource.barcode,
        confirmed: true,
      ),
      DiaryEntry(
        id: 'demo-2',
        mealLabel: '午餐 · Lunch',
        timeText: '12:30',
        foodName: '雞胸肉便當（示範）',
        portionText: '1 份',
        energyKcal: '620',
        proteinG: '38.5',
        source: DiarySource.photoEstimate,
        confirmed: false,
      ),
      DiaryEntry(
        id: 'demo-3',
        mealLabel: '點心 · Snack',
        timeText: '15:40',
        foodName: '原味無糖優格',
        portionText: '1 杯（180 g）',
        energyKcal: '112',
        proteinG: '7.2',
        source: DiarySource.label,
        confirmed: true,
      ),
    ];
  }
}

final diaryRepositoryProvider = Provider<DiaryRepository>(
  (_) => const FakeDiaryRepository(),
);

final todayDiaryEntriesProvider = FutureProvider<List<DiaryEntry>>((ref) {
  return ref.watch(diaryRepositoryProvider).fetchTodayEntries();
});
