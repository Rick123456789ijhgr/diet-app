import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../data/fake_coldstart_repository.dart';
import '../domain/coldstart.dart';

/// 營養標示拍照與冷啟動建檔送審 UI 骨架。
/// 僅透過 [ColdStartRepository] 互動；API 未上線前使用假資料，不會寫入資料庫。
class ColdStartPage extends ConsumerStatefulWidget {
  const ColdStartPage({super.key, this.initialGtin});

  final String? initialGtin;

  @override
  ConsumerState<ColdStartPage> createState() => _ColdStartPageState();
}

class _ColdStartPageState extends ConsumerState<ColdStartPage> {
  final _gtinController = TextEditingController();
  final _nameController = TextEditingController();
  final _brandController = TextEditingController();
  final _servingSizeController = TextEditingController();
  final Map<String, TextEditingController> _nutrientControllers = {
    for (final (key, _, _) in kColdStartNutrientFields)
      key: TextEditingController(),
  };

  final Set<ColdStartPhotoKind> _attachedPhotos = {};
  final Set<String> _prefilledFields = {};
  final Map<String, String?> _fieldErrors = {};

  String _contentUnit = 'g';
  bool _contentUnitManuallySet = false;
  bool _isParsing = false;
  bool _isSubmitting = false;
  List<ColdStartCheckResult> _checks = const [];
  List<String> _warnings = const [];
  String? _ocrEngine;
  ColdStartSubmission? _submission;

  @override
  void initState() {
    super.initState();
    if (widget.initialGtin != null && widget.initialGtin!.isNotEmpty) {
      _gtinController.text = widget.initialGtin!;
    }
  }

  @override
  void dispose() {
    _gtinController.dispose();
    _nameController.dispose();
    _brandController.dispose();
    _servingSizeController.dispose();
    for (final controller in _nutrientControllers.values) {
      controller.dispose();
    }
    super.dispose();
  }

  void _toggleMockPhoto(ColdStartPhotoKind kind) {
    setState(() {
      if (_attachedPhotos.contains(kind)) {
        _attachedPhotos.remove(kind);
      } else {
        _attachedPhotos.add(kind);
      }
      _submission = null;
    });
  }

  void _markFieldEdited(String key) {
    if (_prefilledFields.contains(key) || _fieldErrors.containsKey(key)) {
      setState(() {
        _prefilledFields.remove(key);
        _fieldErrors.remove(key);
      });
    }
  }

  Future<void> _previewPrefill() async {
    if (!_attachedPhotos.contains(ColdStartPhotoKind.label)) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('請先附上「營養標示」示意照片再讀取候選值')));
      return;
    }

    setState(() {
      _isParsing = true;
      _submission = null;
    });

    try {
      final repo = ref.read(coldStartRepositoryProvider);
      final result = await repo.parseLabelPreview(
        gtin: _gtinController.text.trim(),
      );

      if (!mounted) {
        return;
      }

      setState(() {
        _checks = result.checks;
        _warnings = result.warnings;
        _ocrEngine = result.ocrEngine;

        if (result.contentUnit != null && !_contentUnitManuallySet) {
          _contentUnit = result.contentUnit!;
          _prefilledFields.add('content_unit');
        }

        if (result.servingSize != null &&
            shouldApplyPrefill(
              currentValue: _servingSizeController.text,
              fieldKey: 'serving_size',
              prefilledFields: _prefilledFields,
            )) {
          _servingSizeController.text = result.servingSize!;
          _prefilledFields.add('serving_size');
        }

        for (final entry in result.per100.entries) {
          final controller = _nutrientControllers[entry.key];
          if (controller == null) {
            continue;
          }
          if (shouldApplyPrefill(
            currentValue: controller.text,
            fieldKey: entry.key,
            prefilledFields: _prefilledFields,
          )) {
            controller.text = entry.value;
            _prefilledFields.add(entry.key);
            _fieldErrors.remove(entry.key);
          }
        }
      });
    } on Exception {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('讀取營養標示失敗，請稍後再試')));
      }
    } finally {
      if (mounted) {
        setState(() => _isParsing = false);
      }
    }
  }

  Future<void> _submit() async {
    final errors = <String, String?>{};
    final name = _nameController.text.trim();
    if (name.isEmpty) {
      errors['name'] = '請輸入產品名稱';
    }

    for (final (key, _, _) in kColdStartNutrientFields) {
      final value = _nutrientControllers[key]!.text.trim();
      if (value.isNotEmpty && !isValidNonNegativeDecimal2(value)) {
        errors[key] = '請輸入非負數字（最多兩位小數）';
      }
    }

    final servingSize = _servingSizeController.text.trim();
    if (servingSize.isNotEmpty && !isValidNonNegativeDecimal2(servingSize)) {
      errors['serving_size'] = '請輸入非負數字（最多兩位小數）';
    }

    if (errors.isNotEmpty) {
      setState(
        () => _fieldErrors
          ..clear()
          ..addAll(errors),
      );
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('請修正標示紅字的欄位後再送審')));
      return;
    }

    setState(() {
      _isSubmitting = true;
      _fieldErrors.clear();
    });

    final draft = ColdStartDraft(
      gtin: _gtinController.text.trim(),
      name: name,
      brand: _brandController.text.trim(),
      contentUnit: _contentUnit,
      servingSize: servingSize,
      servingsPerPackage: '',
      netContent: '',
      per100: {
        for (final (key, _, _) in kColdStartNutrientFields)
          if (_nutrientControllers[key]!.text.trim().isNotEmpty)
            key: _nutrientControllers[key]!.text.trim(),
      },
      attachedPhotos: Set.of(_attachedPhotos),
      prefilledFields: Set.of(_prefilledFields),
    );

    try {
      final submission = await ref
          .read(coldStartRepositoryProvider)
          .submitDraft(draft);

      if (!mounted) {
        return;
      }

      setState(() {
        _submission = submission;
      });
    } on Exception {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('送出草稿失敗，請稍後再試')));
      }
    } finally {
      if (mounted) {
        setState(() => _isSubmitting = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Scaffold(
      appBar: AppBar(title: const Text('新增產品 · Cold Start')),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
        children: [
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
            decoration: BoxDecoration(
              color: colors.secondaryContainer.withValues(alpha: 0.6),
              borderRadius: BorderRadius.circular(12),
            ),
            child: Row(
              children: [
                Icon(
                  Icons.info_outline,
                  size: 18,
                  color: colors.onSecondaryContainer,
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '示範流程 · /labels/parse 與冷啟動上傳 API 尚未串接，送審資料不會寫入資料庫。',
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: colors.onSecondaryContainer,
                    ),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 16),
          if (_submission != null) ...[
            _SubmissionDoneCard(submission: _submission!),
            const SizedBox(height: 16),
          ],
          _StepHeader(step: '1', title: '拍攝三張照片 · Photos'),
          const SizedBox(height: 8),
          for (final kind in ColdStartPhotoKind.values) ...[
            _MockPhotoTile(
              kind: kind,
              attached: _attachedPhotos.contains(kind),
              onTap: () => _toggleMockPhoto(kind),
            ),
            const SizedBox(height: 8),
          ],
          const SizedBox(height: 8),
          FilledButton.tonalIcon(
            key: const Key('coldstart_prefill_button'),
            onPressed: _isParsing ? null : _previewPrefill,
            icon: _isParsing
                ? const SizedBox(
                    width: 16,
                    height: 16,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : const Icon(Icons.auto_fix_high_outlined),
            label: const Text('讀取標示候選值 · Preview Prefill'),
          ),
          if (_ocrEngine != null || _warnings.isNotEmpty) ...[
            const SizedBox(height: 8),
            Text(
              [
                if (_ocrEngine != null) '引擎：$_ocrEngine',
                if (_warnings.isNotEmpty) '警告：${_warnings.join(', ')}',
              ].join(' · '),
              style: theme.textTheme.labelSmall?.copyWith(
                color: colors.onSurfaceVariant,
              ),
            ),
          ],
          if (_checks.isNotEmpty) ...[
            const SizedBox(height: 12),
            _ChecksCard(checks: _checks),
          ],
          const SizedBox(height: 20),
          _StepHeader(step: '2', title: '產品基本資料 · Product Info'),
          const SizedBox(height: 10),
          TextField(
            key: const Key('coldstart_gtin_input'),
            controller: _gtinController,
            keyboardType: TextInputType.number,
            decoration: const InputDecoration(
              labelText: 'GTIN 條碼 · GTIN',
              hintText: '14 碼正規化條碼（可選填）',
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            key: const Key('coldstart_name_input'),
            controller: _nameController,
            onChanged: (_) => _markFieldEdited('name'),
            decoration: InputDecoration(
              labelText: '產品名稱 · Product Name *',
              errorText: _fieldErrors['name'],
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _brandController,
            decoration: const InputDecoration(labelText: '品牌 · Brand'),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              const Text('基準單位 · Unit'),
              if (_prefilledFields.contains('content_unit')) ...[
                const SizedBox(width: 8),
                const _PrefilledBadge(),
              ],
            ],
          ),
          const SizedBox(height: 8),
          SegmentedButton<String>(
            segments: const [
              ButtonSegment(value: 'g', label: Text('公克 · g')),
              ButtonSegment(value: 'ml', label: Text('毫升 · ml')),
            ],
            selected: {_contentUnit},
            onSelectionChanged: (selection) {
              setState(() {
                _contentUnit = selection.first;
                _contentUnitManuallySet = true;
                _prefilledFields.remove('content_unit');
              });
            },
          ),
          const SizedBox(height: 12),
          TextField(
            key: const Key('coldstart_serving_size_input'),
            controller: _servingSizeController,
            keyboardType: const TextInputType.numberWithOptions(decimal: true),
            onChanged: (_) => _markFieldEdited('serving_size'),
            decoration: InputDecoration(
              labelText: '每份量 · Serving Size ($_contentUnit)',
              suffixIcon: _prefilledFields.contains('serving_size')
                  ? const Padding(
                      padding: EdgeInsets.only(right: 12),
                      child: _PrefilledBadge(),
                    )
                  : null,
              suffixIconConstraints: const BoxConstraints(),
              errorText: _fieldErrors['serving_size'],
            ),
          ),
          const SizedBox(height: 20),
          _StepHeader(
            step: '3',
            title: _contentUnit == 'ml'
                ? '每 100 毫升營養素 · Per 100 ml'
                : '每 100 公克營養素 · Per 100 g',
          ),
          const SizedBox(height: 6),
          Text(
            '僅接受非負數字、最多兩位小數；預填欄位請人工核對包裝。',
            style: theme.textTheme.bodySmall?.copyWith(
              color: colors.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 12),
          for (final (key, label, unit) in kColdStartNutrientFields) ...[
            TextField(
              key: Key('coldstart_field_$key'),
              controller: _nutrientControllers[key],
              keyboardType: const TextInputType.numberWithOptions(
                decimal: true,
              ),
              onChanged: (_) => _markFieldEdited(key),
              decoration: InputDecoration(
                labelText: '$label ($unit)',
                errorText: _fieldErrors[key],
                suffixIcon: _prefilledFields.contains(key)
                    ? const Padding(
                        padding: EdgeInsets.only(right: 12),
                        child: _PrefilledBadge(),
                      )
                    : null,
                suffixIconConstraints: const BoxConstraints(),
              ),
            ),
            const SizedBox(height: 10),
          ],
          const SizedBox(height: 16),
          FilledButton.icon(
            key: const Key('coldstart_submit_button'),
            onPressed: _isSubmitting ? null : _submit,
            icon: _isSubmitting
                ? const SizedBox(
                    width: 16,
                    height: 16,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : const Icon(Icons.upload_outlined),
            label: const Text('送出審核 · Submit for Review'),
          ),
        ],
      ),
    );
  }
}

class _StepHeader extends StatelessWidget {
  const _StepHeader({required this.step, required this.title});

  final String step;
  final String title;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    return Row(
      children: [
        CircleAvatar(
          radius: 12,
          backgroundColor: colors.primary,
          foregroundColor: colors.onPrimary,
          child: Text(step, style: const TextStyle(fontSize: 12)),
        ),
        const SizedBox(width: 8),
        Expanded(child: Text(title, style: theme.textTheme.titleMedium)),
      ],
    );
  }
}

class _MockPhotoTile extends StatelessWidget {
  const _MockPhotoTile({
    required this.kind,
    required this.attached,
    required this.onTap,
  });

  final ColdStartPhotoKind kind;
  final bool attached;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Card(
      child: ListTile(
        key: Key('coldstart_photo_${kind.name}'),
        leading: Icon(
          attached ? Icons.check_circle : Icons.add_a_photo_outlined,
          color: attached ? colors.primary : colors.onSurfaceVariant,
        ),
        title: Text(kind.displayLabel),
        subtitle: Text(attached ? '已附上示意照片（點擊移除）' : kind.hint),
        trailing: Text(
          attached ? '已附' : '模擬拍照',
          style: TextStyle(
            color: attached ? colors.primary : colors.onSurfaceVariant,
            fontWeight: FontWeight.w600,
          ),
        ),
        onTap: onTap,
      ),
    );
  }
}

class _PrefilledBadge extends StatelessWidget {
  const _PrefilledBadge();

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: colors.tertiaryContainer,
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        '待核對 · Review',
        style: TextStyle(
          color: colors.onTertiaryContainer,
          fontSize: 11,
          fontWeight: FontWeight.w600,
        ),
      ),
    );
  }
}

class _ChecksCard extends StatelessWidget {
  const _ChecksCard({required this.checks});

  final List<ColdStartCheckResult> checks;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    return Card(
      key: const Key('coldstart_checks_card'),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text('邏輯驗證提示 · Validation', style: theme.textTheme.titleSmall),
            const SizedBox(height: 8),
            for (final check in checks) ...[
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Icon(
                    check.passed
                        ? Icons.check_circle_outline
                        : Icons.warning_amber_outlined,
                    size: 18,
                    color: check.passed ? colors.primary : colors.tertiary,
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      '${check.rule}：${check.detail}',
                      style: theme.textTheme.bodySmall,
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 6),
            ],
          ],
        ),
      ),
    );
  }
}

class _SubmissionDoneCard extends StatelessWidget {
  const _SubmissionDoneCard({required this.submission});

  final ColdStartSubmission submission;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    return Card(
      key: const Key('coldstart_submission_card'),
      color: colors.primaryContainer.withValues(alpha: 0.55),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(Icons.task_alt, color: colors.primary),
                const SizedBox(width: 8),
                Text('已建立送審單 · Submitted', style: theme.textTheme.titleMedium),
              ],
            ),
            const SizedBox(height: 8),
            Text('編號：${submission.id}'),
            Text('產品：${submission.productName}'),
            if (submission.gtin.isNotEmpty) Text('GTIN：${submission.gtin}'),
            Text('狀態：${submission.statusLabel}'),
          ],
        ),
      ),
    );
  }
}
