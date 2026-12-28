import 'dart:convert';

import 'package:diet_app/core/api/api_client.dart';
import 'package:diet_app/features/scan/data/http_product_repository.dart';
import 'package:diet_app/features/scan/domain/product.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  HttpProductRepository createRepo(
    Future<http.Response> Function(http.Request request) handler,
  ) {
    final client = ApiClient(
      baseUrl: 'http://example.test:8080',
      httpClient: MockClient(handler),
    );
    return HttpProductRepository(client);
  }

  group('HttpProductRepository.checkHealth', () {
    test('returns true when /healthz replies ok', () async {
      final repo = createRepo((req) async {
        expect(req.url.path, '/healthz');
        return http.Response('ok', 200);
      });
      expect(await repo.checkHealth(), isTrue);
    });

    test('returns false on non-2xx or client exception', () async {
      final repo500 = createRepo((_) async => http.Response('fail', 500));
      expect(await repo500.checkHealth(), isFalse);

      final repoErr = createRepo((_) async {
        throw http.ClientException('offline');
      });
      expect(await repoErr.checkHealth(), isFalse);
    });
  });

  group('HttpProductRepository.lookupByBarcode', () {
    test('parses product JSON and preserves exact decimal strings', () async {
      final repo = createRepo((req) async {
        expect(req.url.path, '/products/by-barcode/4710088431234');
        return http.Response(
          jsonEncode({
            'id': '00000000-0000-0000-0000-000000000001',
            'gtin': '04710088431234',
            'barcode': '4710088431234',
            'name': '無糖高纖豆漿',
            'brand': '示範品牌',
            'net_content': '400',
            'content_unit': 'ml',
            'serving_size': '200',
            'servings_per_package': '2',
            'nutrition': [
              {
                'basis': 'per_serving',
                'energy_kcal': '74.0',
                'protein_g': '8.00',
                'fat_g': '3.4',
                'saturated_fat_g': '0.5',
                'trans_fat_g': '0.00',
                'carbohydrate_g': '5.2',
                'sugar_g': '1.05',
                'sodium_mg': '45',
              },
              {
                'basis': 'per_100',
                'energy_kcal': '37.0',
                'protein_g': '4.00',
                'fat_g': '1.7',
                'saturated_fat_g': '0.25',
                'trans_fat_g': '0',
                'carbohydrate_g': '2.6',
                'sugar_g': '0.52',
                'sodium_mg': '22.5',
              },
            ],
          }),
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      });

      final result = await repo.lookupByBarcode(' 4710-0884-31234 ');
      expect(result, isA<BarcodeFound>());
      final product = (result as BarcodeFound).product;
      expect(product.name, '無糖高纖豆漿');
      expect(product.contentUnit, 'ml');
      expect(product.nutrition, hasLength(2));
      expect(product.nutrition[0].energyKcal, '74.0');
      expect(product.nutrition[0].proteinG, '8.00');
      expect(product.nutrition[0].sugarG, '1.05');
      expect(product.nutrition[1].basis, NutritionBasis.per100);
      expect(product.nutrition[1].sodiumMg, '22.5');
    });

    test('rejects invalid input before calling backend', () async {
      var called = false;
      final repo = createRepo((_) async {
        called = true;
        return http.Response('', 200);
      });

      final result = await repo.lookupByBarcode('abc123');
      expect(called, isFalse);
      expect(result, isA<BarcodeFailure>());
      expect((result as BarcodeFailure).code, 'INVALID_BARCODE');
    });

    test('maps 404 PRODUCT_NOT_FOUND with normalized gtin', () async {
      final repo = createRepo((_) async {
        return http.Response(
          jsonEncode({
            'code': 'PRODUCT_NOT_FOUND',
            'message': '找不到產品',
            'field': 'gtin',
            'gtin': '04710088431234',
          }),
          404,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      });

      final result = await repo.lookupByBarcode('4710088431234');
      expect(result, isA<BarcodeNotFound>());
      final notFound = result as BarcodeNotFound;
      expect(notFound.gtin, '04710088431234');
    });

    test('maps 400 BARCODE_STORE_CODE and 503 DB_UNAVAILABLE', () async {
      final storeRepo = createRepo((_) async {
        return http.Response(
          jsonEncode({'code': 'BARCODE_STORE_CODE', 'message': '店內碼不查全域資料庫'}),
          400,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      });
      final storeResult = await storeRepo.lookupByBarcode('2000000000008');
      expect(storeResult, isA<BarcodeFailure>());
      expect((storeResult as BarcodeFailure).code, 'BARCODE_STORE_CODE');

      final dbRepo = createRepo((_) async {
        return http.Response(
          jsonEncode({'code': 'DB_UNAVAILABLE', 'message': '資料庫無法連線'}),
          503,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      });
      final dbResult = await dbRepo.lookupByBarcode('4710088431234');
      expect(dbResult, isA<BarcodeFailure>());
      expect((dbResult as BarcodeFailure).code, 'DB_UNAVAILABLE');
    });

    test('returns INVALID_RESPONSE when JSON payload is malformed', () async {
      final repo = createRepo((_) async => http.Response('not-json', 200));
      final result = await repo.lookupByBarcode('4710088431234');
      expect(result, isA<BarcodeFailure>());
      expect((result as BarcodeFailure).code, 'INVALID_RESPONSE');
    });

    test('returns false on invalid UTF-8 bytes from /healthz', () async {
      final repo = createRepo(
        (_) async => http.Response.bytes(const [0xff, 0xfe], 200),
      );
      expect(await repo.checkHealth(), isFalse);
    });

    test('rejects unknown content_unit or empty required fields', () async {
      final repo = createRepo(
        (_) async => http.Response(
          jsonEncode({
            'id': '00000000-0000-0000-0000-000000000001',
            'gtin': '04710088431234',
            'barcode': '4710088431234',
            'name': '示範產品',
            'content_unit': 'oz',
            'nutrition': [],
          }),
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      );
      final result = await repo.lookupByBarcode('4710088431234');
      expect(result, isA<BarcodeFailure>());
      expect((result as BarcodeFailure).code, 'INVALID_RESPONSE');
    });
  });
}
