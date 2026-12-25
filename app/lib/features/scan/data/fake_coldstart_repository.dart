import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../domain/coldstart.dart';

/// 冷啟動 UI 骨架用的假資料儲存庫（不會寫入資料庫）。
class FakeColdStartRepository implements ColdStartRepository {
  const FakeColdStartRepository();

  @override
  Future<LabelPrefillResult> parseLabelPreview({required String gtin}) async {
    return const LabelPrefillResult(
      contentUnit: 'ml',
      servingSize: '200',
      per100: {
        'energy_kcal': '37.0',
        'protein_g': '4.0',
        'fat_g': '1.7',
        'saturated_fat_g': '0.25',
        'trans_fat_g': '0',
        'carbohydrate_g': '2.6',
        'sugar_g': '0.5',
        'sodium_mg': '22.5',
      },
      checks: [
        ColdStartCheckResult(
          rule: 'sugar_le_carb',
          passed: true,
          detail: '糖含量小於等於碳水化合物',
        ),
        ColdStartCheckResult(
          rule: 'atwater',
          passed: false,
          detail: '示範提示：熱量與三大營養素估算略有差距，請人工核對包裝（不阻擋送審）',
        ),
      ],
      warnings: ['LABEL_SIMULATED_PREVIEW'],
      ocrEngine: 'paddle:mobile (mock)',
    );
  }

  @override
  Future<ColdStartSubmission> submitDraft(ColdStartDraft draft) async {
    final suffix = draft.gtin.isNotEmpty
        ? draft.gtin.substring(
            draft.gtin.length >= 6 ? draft.gtin.length - 6 : 0,
          )
        : 'DRAFT1';
    return ColdStartSubmission(
      id: 'DEMO-$suffix',
      statusLabel: '待審核 · Pending Review（示範）',
      gtin: draft.gtin,
      productName: draft.name,
    );
  }
}

final coldStartRepositoryProvider = Provider<ColdStartRepository>(
  (_) => const FakeColdStartRepository(),
);
