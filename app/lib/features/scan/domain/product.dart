/// 營養標示基準，對應 OpenAPI `NutritionFacts.basis`。
enum NutritionBasis {
  perServing,
  per100;

  String labelForUnit(String contentUnit) => switch (this) {
    NutritionBasis.perServing => '每份 · Per Serving',
    NutritionBasis.per100 =>
      contentUnit == 'ml' ? '每 100 毫升 · Per 100 ml' : '每 100 公克 · Per 100 g',
  };
}

/// 營養素數值一律保存後端回傳的十進位字串，APP 只顯示、不轉浮點或自行計算。
class NutritionFacts {
  const NutritionFacts({
    required this.basis,
    required this.energyKcal,
    required this.proteinG,
    required this.fatG,
    required this.saturatedFatG,
    required this.transFatG,
    required this.carbohydrateG,
    required this.sugarG,
    required this.sodiumMg,
  });

  final NutritionBasis basis;
  final String energyKcal;
  final String proteinG;
  final String fatG;
  final String saturatedFatG;
  final String transFatG;
  final String carbohydrateG;
  final String sugarG;
  final String sodiumMg;
}

/// 產品基本資料與目前有效的營養標示。
class Product {
  const Product({
    required this.id,
    required this.gtin,
    required this.barcode,
    required this.name,
    required this.contentUnit,
    required this.nutrition,
    this.brand,
    this.netContent,
    this.servingSize,
    this.servingsPerPackage,
  });

  final String id;
  final String gtin;
  final String barcode;
  final String name;
  final String? brand;
  final String? netContent;
  final String contentUnit;
  final String? servingSize;
  final String? servingsPerPackage;
  final List<NutritionFacts> nutrition;
}

/// 條碼查詢結果（以 sealed class 明確區分成功、查無此品與各類錯誤）。
sealed class BarcodeLookupResult {
  const BarcodeLookupResult();
}

final class BarcodeFound extends BarcodeLookupResult {
  const BarcodeFound(this.product);

  final Product product;
}

final class BarcodeNotFound extends BarcodeLookupResult {
  const BarcodeNotFound({required this.gtin, required this.message});

  final String gtin;
  final String message;
}

final class BarcodeFailure extends BarcodeLookupResult {
  const BarcodeFailure({required this.code, required this.message});

  final String code;
  final String message;
}

/// 產品查詢介面，供 `scan` 功能依賴；實作可在 HTTP 與未來的 `gen/` 客戶端間切換。
abstract interface class ProductRepository {
  /// 檢查 Go API `/healthz` 是否可用。
  Future<bool> checkHealth();

  /// 以掃描或輸入的條碼查詢產品。
  Future<BarcodeLookupResult> lookupByBarcode(String code);
}
