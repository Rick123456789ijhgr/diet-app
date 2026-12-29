import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/api/api_exception.dart';
import '../../../core/auth/auth_state.dart';
import '../../scan/presentation/food_recognition_page.dart';
import '../data/http_diary_repository.dart';
import '../domain/diary_entry.dart';

class DiaryPage extends ConsumerWidget {
  const DiaryPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final auth = ref.watch(authStateProvider);
    final filter = ref.watch(diaryDateFilterProvider);
    final entriesAsync = ref.watch(diaryEntriesProvider);
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Scaffold(
      appBar: AppBar(
        title: const Text('紀錄 · Diary'),
        actions: [
          if (auth.isAuthenticated)
            IconButton(
              tooltip: '重新整理 · Refresh',
              onPressed: () => ref.invalidate(diaryEntriesProvider),
              icon: const Icon(Icons.refresh),
            ),
        ],
      ),
      floatingActionButton: auth.isAuthenticated
          ? FloatingActionButton.extended(
              key: const Key('diary_add_recognition_fab'),
              onPressed: () => Navigator.of(context).push(
                MaterialPageRoute<void>(
                  builder: (_) => const FoodRecognitionPage(),
                ),
              ),
              icon: const Icon(Icons.camera_alt_outlined),
              label: const Text('拍照辨識 · Recognize'),
            )
          : null,
      body: !auth.isAuthenticated
          ? ListView(
              padding: const EdgeInsets.fromLTRB(16, 16, 16, 24),
              children: [
                Card(
                  key: const Key('diary_login_prompt_card'),
                  child: Padding(
                    padding: const EdgeInsets.all(20),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            Icon(Icons.lock_outline, color: colors.primary),
                            const SizedBox(width: 8),
                            Text(
                              '登入以檢視飲食紀錄 · Sign In',
                              style: theme.textTheme.titleMedium,
                            ),
                          ],
                        ),
                        const SizedBox(height: 8),
                        Text(
                          '飲食紀錄依使用者帳號隔離儲存。請先至「我的 · Profile」分頁登入後，即可查詢與新增紀錄。',
                          style: theme.textTheme.bodyMedium?.copyWith(
                            color: colors.onSurfaceVariant,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
            )
          : Column(
              children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
                  child: SizedBox(
                    width: double.infinity,
                    child: SegmentedButton<DiaryDateFilter>(
                      key: const Key('diary_date_filter'),
                      segments: [
                        for (final f in DiaryDateFilter.values)
                          ButtonSegment<DiaryDateFilter>(
                            value: f,
                            label: Text(f.label),
                          ),
                      ],
                      selected: {filter},
                      onSelectionChanged: (selection) {
                        ref
                            .read(diaryDateFilterProvider.notifier)
                            .select(selection.first);
                      },
                    ),
                  ),
                ),
                Expanded(
                  child: entriesAsync.when(
                    loading: () =>
                        const Center(child: CircularProgressIndicator()),
                    error: (err, _) => Center(
                      child: Padding(
                        padding: const EdgeInsets.all(24),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text('載入飲食紀錄失敗：$err', textAlign: TextAlign.center),
                            const SizedBox(height: 12),
                            FilledButton.tonal(
                              onPressed: () =>
                                  ref.invalidate(diaryEntriesProvider),
                              child: const Text('重試 · Retry'),
                            ),
                          ],
                        ),
                      ),
                    ),
                    data: (entries) {
                      if (entries.isEmpty) {
                        return ListView(
                          padding: const EdgeInsets.fromLTRB(16, 24, 16, 24),
                          children: [
                            Card(
                              key: const Key('diary_empty_card'),
                              child: Padding(
                                padding: const EdgeInsets.all(20),
                                child: Column(
                                  children: [
                                    Icon(
                                      Icons.restaurant_menu_outlined,
                                      size: 36,
                                      color: colors.outline,
                                    ),
                                    const SizedBox(height: 10),
                                    Text(
                                      '尚無飲食紀錄 · No Entries Yet',
                                      style: theme.textTheme.titleMedium,
                                    ),
                                    const SizedBox(height: 6),
                                    Text(
                                      '點擊右下角「拍照辨識」開始記錄你的餐點。',
                                      style: theme.textTheme.bodySmall
                                          ?.copyWith(
                                            color: colors.onSurfaceVariant,
                                          ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                          ],
                        );
                      }
                      return RefreshIndicator(
                        onRefresh: () =>
                            ref.refresh(diaryEntriesProvider.future),
                        child: ListView.separated(
                          padding: const EdgeInsets.fromLTRB(16, 8, 16, 88),
                          itemCount: entries.length,
                          separatorBuilder: (_, _) =>
                              const SizedBox(height: 12),
                          itemBuilder: (_, index) =>
                              _DiaryEntryCard(entry: entries[index]),
                        ),
                      );
                    },
                  ),
                ),
              ],
            ),
    );
  }
}

class _DiaryEntryCard extends ConsumerWidget {
  const _DiaryEntryCard({required this.entry});

  final DiaryEntry entry;

  String _formatTime(DateTime dt) {
    final local = dt.toLocal();
    final m = local.month.toString().padLeft(2, '0');
    final d = local.day.toString().padLeft(2, '0');
    final hh = local.hour.toString().padLeft(2, '0');
    final mm = local.minute.toString().padLeft(2, '0');
    return '$m/$d $hh:$mm';
  }

  Future<void> _confirmDelete(BuildContext context, WidgetRef ref) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: const Text('刪除飲食紀錄 · Delete Entry'),
        content: const Text('確定要刪除此筆飲食紀錄嗎？刪除後無法復原。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: const Text('取消 · Cancel'),
          ),
          FilledButton(
            key: const Key('confirm_delete_diary_button'),
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: const Text('刪除 · Delete'),
          ),
        ],
      ),
    );
    if (ok != true || !context.mounted) return;
    try {
      await ref.read(diaryRepositoryProvider).deleteEntry(entry.id);
      if (!context.mounted) return;
      ref.invalidate(diaryEntriesProvider);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('已刪除飲食紀錄')));
    } on ApiException catch (e) {
      if (!context.mounted) return;
      if (e.statusCode == 401) {
        ref.read(authStateProvider.notifier).clearExpiredSession(e.message);
      }
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('刪除失敗：${e.message}')));
    } on Exception {
      if (!context.mounted) return;
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('刪除失敗，請稍後再試')));
    }
  }

  Future<void> _openEditDialog(BuildContext context, WidgetRef ref) async {
    final input = await showDialog<UpdateDiaryEntryInput>(
      context: context,
      builder: (_) => _EditDiaryEntryDialog(entry: entry),
    );
    if (input == null || !context.mounted) return;
    try {
      await ref.read(diaryRepositoryProvider).updateEntry(entry.id, input);
      if (!context.mounted) return;
      ref.invalidate(diaryEntriesProvider);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('已更新飲食紀錄，營養素已重新計算')));
    } on ApiException catch (e) {
      if (!context.mounted) return;
      if (e.statusCode == 401) {
        ref.read(authStateProvider.notifier).clearExpiredSession(e.message);
      }
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('更新失敗：${e.message}')));
    } on Exception {
      if (!context.mounted) return;
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('更新失敗，請稍後再試')));
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Text(
                  '${entry.mealType.displayLabel} · ${_formatTime(entry.eatenAt)}',
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: colors.onSurfaceVariant,
                  ),
                ),
                const Spacer(),
                if (entry.jobId != null && entry.jobId!.isNotEmpty)
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 8,
                      vertical: 2,
                    ),
                    decoration: BoxDecoration(
                      color: colors.primaryContainer,
                      borderRadius: BorderRadius.circular(999),
                    ),
                    child: Text(
                      '影像辨識 · AI',
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: colors.onPrimaryContainer,
                      ),
                    ),
                  ),
                IconButton(
                  key: Key('edit_diary_entry_${entry.id}'),
                  tooltip: '編輯紀錄 · Edit',
                  onPressed: () => _openEditDialog(context, ref),
                  icon: const Icon(Icons.edit_outlined, size: 20),
                  visualDensity: VisualDensity.compact,
                ),
                IconButton(
                  key: Key('delete_diary_entry_${entry.id}'),
                  tooltip: '刪除紀錄 · Delete',
                  onPressed: () => _confirmDelete(context, ref),
                  icon: const Icon(Icons.delete_outline, size: 20),
                  visualDensity: VisualDensity.compact,
                ),
              ],
            ),
            const SizedBox(height: 10),
            for (var i = 0; i < entry.items.length; i++) ...[
              if (i > 0) const Divider(height: 16),
              _DiaryItemRow(item: entry.items[i]),
            ],
            if (entry.note != null && entry.note!.isNotEmpty) ...[
              const SizedBox(height: 10),
              Text(
                '備註：${entry.note}',
                style: theme.textTheme.bodySmall?.copyWith(
                  color: colors.onSurfaceVariant,
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _DiaryItemRow extends StatelessWidget {
  const _DiaryItemRow({required this.item});

  final DiaryEntryItem item;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Expanded(
              child: Text(item.displayName, style: theme.textTheme.titleMedium),
            ),
            Text(
              '${item.confirmedGrams} g',
              style: theme.textTheme.bodyMedium?.copyWith(
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
          ],
        ),
        if (item.predictedGrams != null && item.predictedGrams!.isNotEmpty)
          Text(
            'AI 原估 ${item.predictedGrams} g → 確認 ${item.confirmedGrams} g',
            style: theme.textTheme.bodySmall?.copyWith(
              color: colors.onSurfaceVariant,
            ),
          ),
        const SizedBox(height: 6),
        Wrap(
          spacing: 12,
          runSpacing: 4,
          children: [
            Text(
              item.energyKcal != null ? '${item.energyKcal} kcal' : '熱量 缺值',
              style: theme.textTheme.titleSmall?.copyWith(
                color: colors.primary,
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
            Text(
              '蛋白質 ${item.proteinG ?? '缺值'} g',
              style: theme.textTheme.bodySmall,
            ),
            Text(
              '碳水 ${item.carbohydrateG ?? '缺值'} g',
              style: theme.textTheme.bodySmall,
            ),
            Text('脂肪 ${item.fatG ?? '缺值'} g', style: theme.textTheme.bodySmall),
            Text(
              '鈉 ${item.sodiumMg ?? '缺值'} mg',
              style: theme.textTheme.bodySmall,
            ),
          ],
        ),
      ],
    );
  }
}

class _EditDiaryEntryDialog extends StatefulWidget {
  const _EditDiaryEntryDialog({required this.entry});

  final DiaryEntry entry;

  @override
  State<_EditDiaryEntryDialog> createState() => _EditDiaryEntryDialogState();
}

class _EditDiaryEntryDialogState extends State<_EditDiaryEntryDialog> {
  static final RegExp _positiveDecimalPattern = RegExp(r'^[0-9]+(\.[0-9]+)?$');

  late MealType _mealType;
  late final TextEditingController _noteController;
  late final List<TextEditingController> _nameControllers;
  late final List<TextEditingController> _gramsControllers;
  String? _error;

  @override
  void initState() {
    super.initState();
    _mealType = widget.entry.mealType;
    _noteController = TextEditingController(text: widget.entry.note ?? '');
    _nameControllers = [
      for (final it in widget.entry.items)
        TextEditingController(text: it.displayName),
    ];
    _gramsControllers = [
      for (final it in widget.entry.items)
        TextEditingController(text: it.confirmedGrams),
    ];
  }

  @override
  void dispose() {
    _noteController.dispose();
    for (final c in _nameControllers) {
      c.dispose();
    }
    for (final c in _gramsControllers) {
      c.dispose();
    }
    super.dispose();
  }

  void _submit() {
    final items = <CreateDiaryItemInput>[];
    for (var i = 0; i < widget.entry.items.length; i++) {
      final orig = widget.entry.items[i];
      final name = _nameControllers[i].text.trim();
      final grams = _gramsControllers[i].text.trim();
      if (name.isEmpty) {
        setState(() => _error = '第 ${i + 1} 項品名不可為空');
        return;
      }
      final parsed = double.tryParse(grams);
      if (!_positiveDecimalPattern.hasMatch(grams) ||
          parsed == null ||
          parsed <= 0) {
        setState(() => _error = '第 ${i + 1} 項確認克數須為大於 0 的數字');
        return;
      }
      final keepBinding = name == orig.displayName.trim();
      items.add(
        CreateDiaryItemInput(
          itemKind: keepBinding ? orig.itemKind : null,
          itemId: keepBinding ? orig.itemId : null,
          displayName: name,
          predictedGrams: keepBinding ? orig.predictedGrams : null,
          confirmedGrams: grams,
        ),
      );
    }
    Navigator.of(context).pop(
      UpdateDiaryEntryInput(
        mealType: _mealType,
        note: _noteController.text.trim(),
        items: items,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('編輯飲食紀錄 · Edit Entry'),
      content: SizedBox(
        width: 340,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              DropdownButtonFormField<MealType>(
                key: const Key('edit_diary_meal_type'),
                initialValue: _mealType,
                decoration: const InputDecoration(labelText: '餐別 · Meal Type'),
                items: [
                  for (final mt in MealType.values)
                    DropdownMenuItem(value: mt, child: Text(mt.displayLabel)),
                ],
                onChanged: (v) {
                  if (v != null) setState(() => _mealType = v);
                },
              ),
              const SizedBox(height: 12),
              for (var i = 0; i < widget.entry.items.length; i++) ...[
                TextField(
                  key: Key('edit_diary_name_$i'),
                  controller: _nameControllers[i],
                  decoration: const InputDecoration(labelText: '品名 · Name'),
                ),
                const SizedBox(height: 8),
                TextField(
                  key: Key('edit_diary_grams_$i'),
                  controller: _gramsControllers[i],
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(
                    labelText: '確認克數 (g) · Confirmed Grams',
                  ),
                ),
                const SizedBox(height: 12),
              ],
              TextField(
                key: const Key('edit_diary_note'),
                controller: _noteController,
                decoration: const InputDecoration(labelText: '備註 · Note'),
              ),
              if (_error != null) ...[
                const SizedBox(height: 8),
                Text(
                  _error!,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('取消 · Cancel'),
        ),
        FilledButton(
          key: const Key('confirm_edit_diary_button'),
          onPressed: _submit,
          child: const Text('儲存 · Save'),
        ),
      ],
    );
  }
}
