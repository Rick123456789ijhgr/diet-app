import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../domain/daily_overview.dart';

/// 模組五尚未提供 API 前使用的假資料儲存庫。
class FakeInsightsRepository implements InsightsRepository {
  const FakeInsightsRepository();

  @override
  Future<DailyOverview> fetchDailyOverview() async {
    return const DailyOverview(
      dateText: '今日 · Today（示範）',
      energyText: '880',
      energyTargetText: '2000',
      energyRatio: 0.44,
      metrics: [
        NutrientMetric(
          label: '蛋白質 · Protein',
          currentText: '61.7 g',
          targetText: '90 g',
          ratio: 0.69,
        ),
        NutrientMetric(
          label: '碳水化合物 · Carbs',
          currentText: '98.0 g',
          targetText: '250 g',
          ratio: 0.39,
        ),
        NutrientMetric(
          label: '脂肪 · Fat',
          currentText: '26.4 g',
          targetText: '65 g',
          ratio: 0.41,
        ),
        NutrientMetric(
          label: '鈉 · Sodium',
          currentText: '1120 mg',
          targetText: '2000 mg',
          ratio: 0.56,
        ),
      ],
      suggestions: [
        InsightSuggestion(
          title: '晚餐可補足蛋白質與蔬果',
          description: '示意：未來由模組五依後端缺口偵測產生個人化建議。',
          tag: '缺口提醒 · Gap',
        ),
      ],
    );
  }
}

final insightsRepositoryProvider = Provider<InsightsRepository>(
  (_) => const FakeInsightsRepository(),
);

final dailyOverviewProvider = FutureProvider<DailyOverview>((ref) {
  return ref.watch(insightsRepositoryProvider).fetchDailyOverview();
});
