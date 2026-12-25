/// 營養素進度列展示模型（進度比例與顯示文字均由後端提供，APP 不自行計算）。
class NutrientMetric {
  const NutrientMetric({
    required this.label,
    required this.currentText,
    required this.targetText,
    required this.ratio,
  });

  final String label;
  final String currentText;
  final String targetText;
  final double ratio;
}

class InsightSuggestion {
  const InsightSuggestion({
    required this.title,
    required this.description,
    required this.tag,
  });

  final String title;
  final String description;
  final String tag;
}

class DailyOverview {
  const DailyOverview({
    required this.dateText,
    required this.energyText,
    required this.energyTargetText,
    required this.energyRatio,
    required this.metrics,
    required this.suggestions,
  });

  final String dateText;
  final String energyText;
  final String energyTargetText;
  final double energyRatio;
  final List<NutrientMetric> metrics;
  final List<InsightSuggestion> suggestions;
}

abstract interface class InsightsRepository {
  Future<DailyOverview> fetchDailyOverview();
}
