import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/api/api_client.dart';
import '../../../core/api/api_exception.dart';
import '../domain/product.dart';

/// 透過 `ApiClient` 呼叫 Go API `/healthz` 與 `/products/by-barcode/{code}`。
class HttpProductRepository implements ProductRepository {
  HttpProductRepository(this._client);

  final ApiClient _client;

  static final RegExp _barcodePattern = RegExp(r'^[0-9]{8,14}$');

  @override
  Future<bool> checkHealth() async {
    try {
      final text = await _client.getText('/healthz');
      return text.toLowerCase() == 'ok';
    } on ApiException {
      return false;
    }
  }

  @override
  Future<BarcodeLookupResult> lookupByBarcode(String code) async {
    final cleaned = code.replaceAll(RegExp(r'[\s-]'), '');
    if (!_barcodePattern.hasMatch(cleaned)) {
      return const BarcodeFailure(
        code: 'INVALID_BARCODE',
        message: '請輸入 8 至 14 碼數字條碼（EAN-8、UPC-A、EAN-13、GTIN-14）。',
      );
    }

    try {
      final json = await _client.getJson('/products/by-barcode/$cleaned');
      final product = parseProductJson(json);
      return BarcodeFound(product);
    } on ApiException catch (e) {
      if (e.code == 'PRODUCT_NOT_FOUND') {
        return BarcodeNotFound(
          gtin: e.gtin ?? cleaned.padLeft(14, '0'),
          message: e.message,
        );
      }
      return BarcodeFailure(code: e.code, message: e.message);
    } on FormatException catch (e) {
      return BarcodeFailure(
        code: 'INVALID_RESPONSE',
        message: '產品資料格式錯誤：${e.message}',
      );
    }
  }
}

/// 將 OpenAPI `Product` JSON 轉成 domain 模型（所有數值保持十進位字串）。
Product parseProductJson(Map<String, dynamic> json) {
  final nutritionRaw = json['nutrition'];
  if (nutritionRaw is! List) {
    throw const FormatException('缺少 nutrition 陣列');
  }

  final nutrition = nutritionRaw
      .map((entry) {
        if (entry is! Map<String, dynamic>) {
          throw const FormatException('nutrition 項目不是物件');
        }
        final basis = switch (entry['basis']) {
          'per_serving' => NutritionBasis.perServing,
          'per_100' => NutritionBasis.per100,
          final other => throw FormatException('未知的營養基準：$other'),
        };
        return NutritionFacts(
          basis: basis,
          energyKcal: _requireString(entry, 'energy_kcal'),
          proteinG: _requireString(entry, 'protein_g'),
          fatG: _requireString(entry, 'fat_g'),
          saturatedFatG: _requireString(entry, 'saturated_fat_g'),
          transFatG: _requireString(entry, 'trans_fat_g'),
          carbohydrateG: _requireString(entry, 'carbohydrate_g'),
          sugarG: _requireString(entry, 'sugar_g'),
          sodiumMg: _requireString(entry, 'sodium_mg'),
        );
      })
      .toList(growable: false);

  final contentUnit = _requireString(json, 'content_unit');
  if (contentUnit != 'g' && contentUnit != 'ml') {
    throw FormatException('未知的容量單位：$contentUnit');
  }

  return Product(
    id: _requireString(json, 'id'),
    gtin: _requireString(json, 'gtin'),
    barcode: _requireString(json, 'barcode'),
    name: _requireString(json, 'name'),
    brand: _optionalString(json, 'brand'),
    netContent: _optionalString(json, 'net_content'),
    contentUnit: contentUnit,
    servingSize: _optionalString(json, 'serving_size'),
    servingsPerPackage: _optionalString(json, 'servings_per_package'),
    nutrition: nutrition,
  );
}

String _requireString(Map<String, dynamic> json, String key) {
  final value = json[key];
  if (value is String && value.isNotEmpty) {
    return value;
  }
  throw FormatException('欄位 $key 須為非空字串');
}

String? _optionalString(Map<String, dynamic> json, String key) {
  final value = json[key];
  if (value == null) {
    return null;
  }
  if (value is String && value.isNotEmpty) {
    return value;
  }
  return null;
}

final productRepositoryProvider = Provider<ProductRepository>((ref) {
  final client = ref.watch(apiClientProvider);
  return HttpProductRepository(client);
});
