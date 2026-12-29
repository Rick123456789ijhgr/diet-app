import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/api/api_client.dart';
import '../domain/catalog_item.dart';

/// 透過 Go API（`GET /catalog/items`）搜尋包裝產品與食藥署食物清單。
class HttpCatalogRepository implements CatalogRepository {
  const HttpCatalogRepository(this._client);

  final ApiClient _client;

  @override
  Future<List<CatalogSearchItem>> search({
    String query = '',
    String? kind,
    int limit = 20,
  }) async {
    final params = <String, String>{'limit': limit.toString()};
    final trimmed = query.trim();
    if (trimmed.isNotEmpty) {
      params['q'] = trimmed;
    }
    if (kind != null && kind.isNotEmpty) {
      params['kind'] = kind;
    }
    final json = await _client.getJson(
      '/catalog/items',
      queryParameters: params,
    );
    final rawItems = json['items'] as List<dynamic>? ?? const [];
    return [
      for (final raw in rawItems)
        if (raw is Map<String, dynamic>) _parseItem(raw),
    ];
  }

  CatalogSearchItem _parseItem(Map<String, dynamic> json) {
    return CatalogSearchItem(
      kind: json['kind'] as String? ?? 'food',
      id: json['id'] as String? ?? '',
      name: json['name'] as String? ?? '',
      brand: _nonEmpty(json['brand']),
      category: _nonEmpty(json['category']),
      unit: json['unit'] as String? ?? 'g',
      servingSize: _nonEmpty(json['serving_size']),
      per100Source: _nonEmpty(json['per_100_source']),
      energyKcal: _nonEmpty(json['energy_kcal']),
      proteinG: _nonEmpty(json['protein_g']),
    );
  }

  String? _nonEmpty(Object? value) {
    if (value is String) {
      final t = value.trim();
      return t.isEmpty ? null : t;
    }
    return null;
  }
}

final catalogRepositoryProvider = Provider<CatalogRepository>((ref) {
  return HttpCatalogRepository(ref.watch(apiClientProvider));
});
