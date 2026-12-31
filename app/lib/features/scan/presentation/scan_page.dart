import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/api/api_config.dart';
import '../../../core/api/api_exception.dart';
import '../../../core/auth/auth_state.dart';
import '../../diary/data/http_diary_repository.dart';
import '../../diary/domain/diary_entry.dart';
import '../domain/product.dart';
import 'barcode_scanner_page.dart';
import 'coldstart_page.dart';
import 'food_recognition_page.dart';
import 'scan_providers.dart';

class ScanPage extends ConsumerStatefulWidget {
  const ScanPage({super.key});

  @override
  ConsumerState<ScanPage> createState() => _ScanPageState();
}

class _ScanPageState extends ConsumerState<ScanPage> {
  final TextEditingController _barcodeController = TextEditingController();

  @override
  void dispose() {
    _barcodeController.dispose();
    super.dispose();
  }

  void _submit() {
    FocusScope.of(context).unfocus();
    ref.read(barcodeLookupProvider.notifier).lookup(_barcodeController.text);
  }

  void _clear() {
    _barcodeController.clear();
    ref.read(barcodeLookupProvider.notifier).clear();
  }

  Future<void> _openScanner() async {
    FocusScope.of(context).unfocus();
    final launchScanner = ref.read(barcodeScannerLauncherProvider);
    final scanned = await launchScanner(context);
    if (!mounted || scanned == null || scanned.trim().isEmpty) {
      return;
    }
    _barcodeController.text = scanned.trim();
    await ref.read(barcodeLookupProvider.notifier).lookup(scanned);
  }

  @override
  Widget build(BuildContext context) {
    final lookupState = ref.watch(barcodeLookupProvider);
    final baseUrl = ref.watch(apiBaseUrlProvider);

    return Scaffold(
      appBar: AppBar(
        title: const Text('掃描 · Scan'),
        actions: const [
          Padding(
            padding: EdgeInsets.only(right: 16),
            child: _ApiHealthBadge(),
          ),
        ],
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          _BarcodeLookupCard(
            controller: _barcodeController,
            isLoading: lookupState.isLoading,
            baseUrl: baseUrl,
            onScan: _openScanner,
            onSubmit: _submit,
            onClear: _clear,
          ),
          const SizedBox(height: 16),
          if (lookupState.isLoading)
            const Card(
              child: Padding(
                padding: EdgeInsets.all(24),
                child: Row(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                    SizedBox(width: 12),
                    Text('查詢產品中 · Looking up...'),
                  ],
                ),
              ),
            )
          else if (lookupState.result != null)
            _LookupResultSection(result: lookupState.result!),
          const SizedBox(height: 24),
          Text(
            '更多掃描功能 · More Tools',
            style: Theme.of(context).textTheme.titleMedium,
          ),
          const SizedBox(height: 12),
          _UpcomingActionCard(
            key: const Key('open_food_recognition_card'),
            icon: Icons.restaurant_outlined,
            title: '食物照片辨識 · Food Recognition',
            subtitle: '上傳餐點照片執行 RAG、自我一致性與份量校正，確認後寫入紀錄',
            badge: '模組四',
            onTap: () => Navigator.of(context).push(
              MaterialPageRoute<void>(
                builder: (_) => const FoodRecognitionPage(),
              ),
            ),
          ),
          const SizedBox(height: 10),
          _UpcomingActionCard(
            key: const Key('open_coldstart_card'),
            icon: Icons.document_scanner_outlined,
            title: '拍攝營養標示 · Nutrition Label',
            subtitle: '拍照後預填候選數值，確認後送審建檔（UI 骨架）',
            badge: '示範流程',
            onTap: () => Navigator.of(context).push(
              MaterialPageRoute<void>(builder: (_) => const ColdStartPage()),
            ),
          ),
          const SizedBox(height: 10),
          const _UpcomingActionCard(
            icon: Icons.receipt_long_outlined,
            title: '電子發票 QR · Invoice QR',
            subtitle: '保留左右雙 QR 原始位元組送後端解碼',
            badge: 'Phase 3 暫緩',
          ),
        ],
      ),
    );
  }
}

class _ApiHealthBadge extends ConsumerWidget {
  const _ApiHealthBadge();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final health = ref.watch(healthCheckProvider);
    final colors = Theme.of(context).colorScheme;

    final (label, color, icon) = health.when(
      data: (ok) => ok
          ? ('API 正常', colors.primary, Icons.check_circle_outline)
          : ('API 離線', colors.error, Icons.cloud_off_outlined),
      loading: () => ('檢查中', colors.outline, Icons.sync),
      error: (_, _) => ('API 離線', colors.error, Icons.cloud_off_outlined),
    );

    return ActionChip(
      avatar: Icon(icon, size: 16, color: color),
      label: Text(label, style: TextStyle(color: color, fontSize: 12)),
      visualDensity: VisualDensity.compact,
      tooltip: '點擊重新檢查 /healthz',
      onPressed: () => ref.invalidate(healthCheckProvider),
    );
  }
}

class _BarcodeLookupCard extends StatelessWidget {
  const _BarcodeLookupCard({
    required this.controller,
    required this.isLoading,
    required this.baseUrl,
    required this.onScan,
    required this.onSubmit,
    required this.onClear,
  });

  final TextEditingController controller;
  final bool isLoading;
  final String baseUrl;
  final VoidCallback onScan;
  final VoidCallback onSubmit;
  final VoidCallback onClear;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Icon(Icons.qr_code_scanner, color: colors.primary),
                const SizedBox(width: 8),
                Text(
                  '條碼查詢 · Barcode Lookup',
                  style: theme.textTheme.titleMedium,
                ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              '輸入包裝條碼，即時呼叫 GET /products/by-barcode/{code}',
              style: theme.textTheme.bodySmall?.copyWith(
                color: colors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 12),
            TextField(
              key: const Key('barcode_input'),
              controller: controller,
              keyboardType: TextInputType.number,
              textInputAction: TextInputAction.search,
              onSubmitted: isLoading ? null : (_) => onSubmit(),
              decoration: InputDecoration(
                labelText: '條碼數字 · Barcode',
                hintText: '例如 4710088431234',
                prefixIcon: const Icon(Icons.barcode_reader),
                suffixIcon: IconButton(
                  tooltip: '清除 · Clear',
                  onPressed: onClear,
                  icon: const Icon(Icons.close),
                ),
              ),
            ),
            const SizedBox(height: 12),
            FilledButton.icon(
              key: const Key('barcode_scan_button'),
              onPressed: isLoading ? null : onScan,
              icon: const Icon(Icons.camera_alt_outlined),
              label: const Text('相機掃描 · Camera Scan'),
            ),
            const SizedBox(height: 8),
            FilledButton.tonalIcon(
              key: const Key('barcode_submit_button'),
              onPressed: isLoading ? null : onSubmit,
              icon: const Icon(Icons.search),
              label: const Text('查詢輸入條碼 · Lookup'),
            ),
            const SizedBox(height: 8),
            Text(
              '連線位址 · API：$baseUrl（可於「我的 · Profile」調整）',
              style: theme.textTheme.labelSmall?.copyWith(
                color: colors.onSurfaceVariant,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _LookupResultSection extends StatelessWidget {
  const _LookupResultSection({required this.result});

  final BarcodeLookupResult result;

  @override
  Widget build(BuildContext context) {
    return switch (result) {
      BarcodeFound(:final product) => _ProductResultCard(product: product),
      BarcodeNotFound(:final gtin, :final message) => _NotFoundCard(
        gtin: gtin,
        message: message,
      ),
      BarcodeFailure(:final code, :final message) => _ErrorCard(
        code: code,
        message: message,
      ),
    };
  }
}

class _ProductResultCard extends ConsumerStatefulWidget {
  const _ProductResultCard({required this.product});

  final Product product;

  @override
  ConsumerState<_ProductResultCard> createState() => _ProductResultCardState();
}

class _ProductResultCardState extends ConsumerState<_ProductResultCard> {
  int _selectedIndex = 0;
  bool _isLogging = false;

  @override
  void didUpdateWidget(covariant _ProductResultCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.product.id != widget.product.id) {
      _selectedIndex = 0;
    }
  }

  Future<void> _openLogToDiaryDialog() async {
    final product = widget.product;
    try {
      final confirmed = await showDialog<(MealType, String, String)>(
        context: context,
        builder: (_) => _LogToDiaryDialog(product: product),
      );
      if (!mounted || confirmed == null) return;

      setState(() => _isLogging = true);
      final entry = await ref
          .read(diaryRepositoryProvider)
          .createEntry(
            CreateDiaryEntryInput(
              mealType: confirmed.$1,
              note: confirmed.$3,
              items: [
                CreateDiaryItemInput(
                  itemKind: 'product',
                  itemId: product.id,
                  displayName: product.name,
                  confirmedGrams: confirmed.$2,
                ),
              ],
            ),
          );
      if (!mounted) return;
      ref.invalidate(diaryEntriesProvider);
      final kcal = entry.items.isNotEmpty ? entry.items.first.energyKcal : null;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(kcal != null ? '已加入飲食紀錄（伺服器計算：$kcal kcal）' : '已加入飲食紀錄'),
        ),
      );
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.statusCode == 401) {
        ref.read(authStateProvider.notifier).clearExpiredSession(e.message);
      }
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('寫入紀錄失敗：${e.message}')));
    } on Exception {
      if (!mounted) return;
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('寫入紀錄失敗，請稍後再試')));
    } finally {
      if (mounted) {
        setState(() => _isLogging = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final product = widget.product;
    final hasNutrition = product.nutrition.isNotEmpty;
    final safeIndex = _selectedIndex < product.nutrition.length
        ? _selectedIndex
        : 0;

    return Card(
      key: const Key('product_result_card'),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(Icons.verified_outlined, color: colors.primary),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(product.name, style: theme.textTheme.titleLarge),
                ),
              ],
            ),
            if (product.brand != null) ...[
              const SizedBox(height: 4),
              Text(
                product.brand!,
                style: theme.textTheme.bodyMedium?.copyWith(
                  color: colors.onSurfaceVariant,
                ),
              ),
            ],
            const SizedBox(height: 12),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                _MetaChip(label: '條碼 ${product.barcode}'),
                _MetaChip(label: 'GTIN ${product.gtin}'),
                if (product.netContent != null)
                  _MetaChip(
                    label: '內容量 ${product.netContent} ${product.contentUnit}',
                  ),
                if (product.servingSize != null)
                  _MetaChip(
                    label: '每份 ${product.servingSize} ${product.contentUnit}',
                  ),
                if (product.servingsPerPackage != null)
                  _MetaChip(label: '共 ${product.servingsPerPackage} 份'),
              ],
            ),
            const SizedBox(height: 16),
            if (!hasNutrition)
              Text(
                '目前尚無有效的營養標示資料。',
                style: theme.textTheme.bodyMedium?.copyWith(
                  color: colors.onSurfaceVariant,
                ),
              )
            else ...[
              if (product.nutrition.length > 1) ...[
                SegmentedButton<int>(
                  segments: [
                    for (var i = 0; i < product.nutrition.length; i++)
                      ButtonSegment<int>(
                        value: i,
                        label: Text(
                          product.nutrition[i].basis.labelForUnit(
                            product.contentUnit,
                          ),
                        ),
                      ),
                  ],
                  selected: {safeIndex},
                  onSelectionChanged: (selection) {
                    setState(() => _selectedIndex = selection.first);
                  },
                ),
                const SizedBox(height: 12),
              ] else ...[
                Text(
                  product.nutrition.first.basis.labelForUnit(
                    product.contentUnit,
                  ),
                  style: theme.textTheme.titleSmall?.copyWith(
                    color: colors.primary,
                  ),
                ),
                const SizedBox(height: 8),
              ],
              _NutritionTable(facts: product.nutrition[safeIndex]),
            ],
            const SizedBox(height: 16),
            Builder(
              builder: (context) {
                final isAuthenticated = ref.watch(
                  authStateProvider.select((s) => s.isAuthenticated),
                );
                return SizedBox(
                  width: double.infinity,
                  child: FilledButton.icon(
                    key: const Key('barcode_log_to_diary_button'),
                    onPressed: (!isAuthenticated || _isLogging)
                        ? null
                        : _openLogToDiaryDialog,
                    icon: const Icon(Icons.playlist_add_check_outlined),
                    label: Text(
                      !isAuthenticated
                          ? '請先登入以加入飲食紀錄 · Sign In to Log'
                          : _isLogging
                          ? '寫入中...'
                          : '加入飲食紀錄 · Log to Diary',
                    ),
                  ),
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}

class _NutritionTable extends StatelessWidget {
  const _NutritionTable({required this.facts});

  final NutritionFacts facts;

  @override
  Widget build(BuildContext context) {
    final rows = <(String, String, String)>[
      ('熱量 · Energy', facts.energyKcal, 'kcal'),
      ('蛋白質 · Protein', facts.proteinG, 'g'),
      ('脂肪 · Fat', facts.fatG, 'g'),
      ('飽和脂肪 · Saturated Fat', facts.saturatedFatG, 'g'),
      ('反式脂肪 · Trans Fat', facts.transFatG, 'g'),
      ('碳水化合物 · Carbohydrate', facts.carbohydrateG, 'g'),
      ('糖 · Sugar', facts.sugarG, 'g'),
      ('鈉 · Sodium', facts.sodiumMg, 'mg'),
    ];
    final colors = Theme.of(context).colorScheme;

    return Container(
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: colors.outlineVariant),
      ),
      child: Column(
        children: [
          for (var i = 0; i < rows.length; i++) ...[
            if (i > 0) Divider(height: 1, color: colors.outlineVariant),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
              child: Row(
                children: [
                  Expanded(child: Text(rows[i].$1)),
                  Text(
                    '${rows[i].$2} ${rows[i].$3}',
                    style: const TextStyle(
                      fontWeight: FontWeight.w600,
                      fontFeatures: [FontFeature.tabularFigures()],
                    ),
                  ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _NotFoundCard extends StatelessWidget {
  const _NotFoundCard({required this.gtin, required this.message});

  final String gtin;
  final String message;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Card(
      key: const Key('product_not_found_card'),
      color: colors.secondaryContainer.withValues(alpha: 0.45),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(Icons.search_off, color: colors.onSecondaryContainer),
                const SizedBox(width: 8),
                Text('查無產品 · Not Found', style: theme.textTheme.titleMedium),
              ],
            ),
            const SizedBox(height: 8),
            Text('正規化 GTIN：$gtin'),
            const SizedBox(height: 4),
            Text(
              message,
              style: theme.textTheme.bodySmall?.copyWith(
                color: colors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 10),
            FilledButton.tonalIcon(
              key: const Key('not_found_add_product_button'),
              onPressed: () => Navigator.of(context).push(
                MaterialPageRoute<void>(
                  builder: (_) => ColdStartPage(initialGtin: gtin),
                ),
              ),
              icon: const Icon(Icons.add_a_photo_outlined),
              label: const Text('新增此產品 · Add Product'),
            ),
          ],
        ),
      ),
    );
  }
}

class _ErrorCard extends StatelessWidget {
  const _ErrorCard({required this.code, required this.message});

  final String code;
  final String message;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    final title = switch (code) {
      'BARCODE_STORE_CODE' => '店內碼不查詢 · Store Code',
      'INVALID_BARCODE' => '條碼格式錯誤 · Invalid Barcode',
      'DB_UNAVAILABLE' => '資料庫暫無法連線 · DB Unavailable',
      'NETWORK_TIMEOUT' || 'NETWORK_ERROR' => '無法連線至 API · Network Error',
      _ => '查詢失敗 · Error',
    };

    return Card(
      key: const Key('barcode_error_card'),
      color: colors.errorContainer.withValues(alpha: 0.55),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(Icons.error_outline, color: colors.onErrorContainer),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(title, style: theme.textTheme.titleMedium),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
              decoration: BoxDecoration(
                color: colors.error.withValues(alpha: 0.12),
                borderRadius: BorderRadius.circular(6),
              ),
              child: Text(
                code,
                style: theme.textTheme.labelSmall?.copyWith(
                  color: colors.onErrorContainer,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
            const SizedBox(height: 8),
            Text(message),
          ],
        ),
      ),
    );
  }
}

class _MetaChip extends StatelessWidget {
  const _MetaChip({required this.label});

  final String label;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(
        color: colors.surfaceContainerHighest,
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(label, style: Theme.of(context).textTheme.labelMedium),
    );
  }
}

class _UpcomingActionCard extends StatelessWidget {
  const _UpcomingActionCard({
    super.key,
    required this.icon,
    required this.title,
    required this.subtitle,
    required this.badge,
    this.onTap,
  });

  final IconData icon;
  final String title;
  final String subtitle;
  final String badge;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Card(
      child: ListTile(
        leading: Icon(icon, color: colors.primary),
        title: Text(title),
        subtitle: Text(subtitle),
        onTap: onTap,
        trailing: Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
          decoration: BoxDecoration(
            color: colors.surfaceContainerHighest,
            borderRadius: BorderRadius.circular(8),
          ),
          child: Text(
            badge,
            style: theme.textTheme.labelSmall?.copyWith(
              color: colors.onSurfaceVariant,
            ),
          ),
        ),
      ),
    );
  }
}

/// 獨立 StatefulWidget 對話框，確保 `TextEditingController` 於退場動畫結束後由 `State.dispose()` 釋放。
class _LogToDiaryDialog extends StatefulWidget {
  const _LogToDiaryDialog({required this.product});

  final Product product;

  @override
  State<_LogToDiaryDialog> createState() => _LogToDiaryDialogState();
}

class _LogToDiaryDialogState extends State<_LogToDiaryDialog> {
  static final RegExp _positiveDecimalPattern = RegExp(r'^[0-9]+(\.[0-9]+)?$');

  late final TextEditingController _gramsController;
  final TextEditingController _noteController = TextEditingController();
  MealType _selectedMeal = MealType.lunch;
  String? _error;

  @override
  void initState() {
    super.initState();
    final defaultAmount =
        widget.product.servingSize ?? widget.product.netContent ?? '100';
    _gramsController = TextEditingController(text: defaultAmount);
  }

  @override
  void dispose() {
    _gramsController.dispose();
    _noteController.dispose();
    super.dispose();
  }

  void _submit() {
    final raw = _gramsController.text.trim();
    final parsed = double.tryParse(raw);
    if (!_positiveDecimalPattern.hasMatch(raw) ||
        parsed == null ||
        parsed <= 0) {
      setState(() => _error = '請輸入大於 0 的數字');
      return;
    }
    Navigator.of(
      context,
    ).pop((_selectedMeal, raw, _noteController.text.trim()));
  }

  @override
  Widget build(BuildContext context) {
    final product = widget.product;
    return AlertDialog(
      title: const Text('加入飲食紀錄 · Log to Diary'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(product.name, style: Theme.of(context).textTheme.titleSmall),
          const SizedBox(height: 12),
          DropdownButtonFormField<MealType>(
            key: const Key('barcode_log_meal_type'),
            initialValue: _selectedMeal,
            decoration: const InputDecoration(labelText: '餐別 · Meal Type'),
            items: [
              for (final mt in MealType.values)
                DropdownMenuItem(value: mt, child: Text(mt.displayLabel)),
            ],
            onChanged: (v) {
              if (v != null) {
                setState(() => _selectedMeal = v);
              }
            },
          ),
          const SizedBox(height: 10),
          TextField(
            key: const Key('barcode_log_grams_input'),
            controller: _gramsController,
            keyboardType: const TextInputType.numberWithOptions(decimal: true),
            decoration: InputDecoration(
              labelText: '份量 (${product.contentUnit}) · Amount',
              errorText: _error,
            ),
          ),
          const SizedBox(height: 10),
          TextField(
            key: const Key('barcode_log_note_input'),
            controller: _noteController,
            decoration: const InputDecoration(labelText: '備註（選填）· Note'),
          ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('取消 · Cancel'),
        ),
        FilledButton(
          key: const Key('barcode_log_confirm_button'),
          onPressed: _submit,
          child: const Text('儲存 · Save'),
        ),
      ],
    );
  }
}
