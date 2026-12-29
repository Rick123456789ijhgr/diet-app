/// 產品與食藥署食物目錄搜尋結果項目（對應 `CatalogSearchItem`）。
class CatalogSearchItem {
  const CatalogSearchItem({
    required this.kind,
    required this.id,
    required this.name,
    required this.unit,
    this.brand,
    this.category,
    this.servingSize,
    this.per100Source,
    this.energyKcal,
    this.proteinG,
  });

  final String kind; // product / food
  final String id;
  final String name;
  final String? brand;
  final String? category;
  final String unit; // g / ml
  final String? servingSize;
  final String? per100Source;
  final String? energyKcal;
  final String? proteinG;
}

abstract interface class CatalogRepository {
  Future<List<CatalogSearchItem>> search({
    String query = '',
    String? kind,
    int limit = 20,
  });
}
