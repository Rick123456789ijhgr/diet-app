import '../domain/diary_entry.dart';

/// 測試與離線預覽用的記憶體飲食紀錄儲存庫。
class FakeDiaryRepository implements DiaryRepository {
  FakeDiaryRepository([List<DiaryEntry>? initial])
    : _entries = List<DiaryEntry>.of(initial ?? _defaultEntries);

  final List<DiaryEntry> _entries;

  static final List<DiaryEntry> _defaultEntries = [
    DiaryEntry(
      id: 'demo-1',
      eatenAt: DateTime(2026, 12, 29, 8, 15),
      mealType: MealType.breakfast,
      createdAt: DateTime(2026, 12, 29, 8, 16),
      items: const [
        DiaryEntryItem(
          id: 'demo-item-1',
          itemKind: 'product',
          itemId: '00000000-0000-4000-8000-000000000001',
          displayName: '無糖高纖豆漿',
          confirmedGrams: '400',
          energyKcal: '148.00',
          proteinG: '16.00',
          fatG: '6.80',
          saturatedFatG: '1.00',
          transFatG: '0.00',
          carbohydrateG: '10.40',
          sugarG: '2.08',
          sodiumMg: '90.00',
        ),
      ],
    ),
  ];

  @override
  Future<List<DiaryEntry>> listEntries({
    DateTime? from,
    DateTime? to,
    int limit = 50,
  }) async {
    return List<DiaryEntry>.unmodifiable(_entries.take(limit));
  }

  @override
  Future<DiaryEntry> createEntry(CreateDiaryEntryInput input) async {
    final now = DateTime.now();
    final created = DiaryEntry(
      id: 'fake-${_entries.length + 1}',
      eatenAt: input.eatenAt ?? now,
      mealType: input.mealType,
      note: input.note,
      jobId: input.jobId,
      createdAt: now,
      items: [
        for (var i = 0; i < input.items.length; i++)
          DiaryEntryItem(
            id: 'fake-item-${_entries.length + 1}-$i',
            itemKind: input.items[i].itemKind,
            itemId: input.items[i].itemId,
            displayName: input.items[i].displayName,
            predictedGrams: input.items[i].predictedGrams,
            confirmedGrams: input.items[i].confirmedGrams,
          ),
      ],
    );
    _entries.insert(0, created);
    return created;
  }

  @override
  Future<DiaryEntry> updateEntry(
    String entryId,
    UpdateDiaryEntryInput input,
  ) async {
    final idx = _entries.indexWhere((e) => e.id == entryId);
    if (idx < 0) {
      throw StateError('找不到指定的飲食紀錄：$entryId');
    }
    final prev = _entries[idx];
    final updated = DiaryEntry(
      id: prev.id,
      eatenAt: input.eatenAt ?? prev.eatenAt,
      mealType: input.mealType ?? prev.mealType,
      note: input.note ?? prev.note,
      jobId: prev.jobId,
      createdAt: prev.createdAt,
      items: [
        for (var i = 0; i < input.items.length; i++)
          DiaryEntryItem(
            id: 'fake-item-$entryId-$i',
            itemKind: input.items[i].itemKind,
            itemId: input.items[i].itemId,
            displayName: input.items[i].displayName,
            predictedGrams: input.items[i].predictedGrams,
            confirmedGrams: input.items[i].confirmedGrams,
          ),
      ],
    );
    _entries[idx] = updated;
    return updated;
  }

  @override
  Future<void> deleteEntry(String entryId) async {
    _entries.removeWhere((e) => e.id == entryId);
  }
}
