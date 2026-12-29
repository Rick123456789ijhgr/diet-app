import 'package:diet_app/app.dart';
import 'package:diet_app/core/api/api_config.dart';
import 'package:diet_app/features/scan/data/http_product_repository.dart';
import 'package:diet_app/features/scan/domain/product.dart';
import 'package:diet_app/features/scan/presentation/barcode_scanner_page.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';

class _FakeProductRepository implements ProductRepository {
  _FakeProductRepository({required this.health, required this.responses});

  final bool health;
  final Map<String, BarcodeLookupResult> responses;

  @override
  Future<bool> checkHealth() async => health;

  @override
  Future<BarcodeLookupResult> lookupByBarcode(String code) async {
    return responses[code] ??
        const BarcodeFailure(code: 'INVALID_BARCODE', message: '測試無此條碼');
  }
}

void main() {
  final sampleProduct = Product(
    id: '00000000-0000-0000-0000-000000000001',
    gtin: '04710088431234',
    barcode: '4710088431234',
    name: '測試豆漿',
    brand: '測試品牌',
    netContent: '400',
    contentUnit: 'ml',
    servingSize: '200',
    servingsPerPackage: '2',
    nutrition: const [
      NutritionFacts(
        basis: NutritionBasis.perServing,
        energyKcal: '74.0',
        proteinG: '8.0',
        fatG: '3.4',
        saturatedFatG: '0.5',
        transFatG: '0',
        carbohydrateG: '5.2',
        sugarG: '1.05',
        sodiumMg: '45',
      ),
      NutritionFacts(
        basis: NutritionBasis.per100,
        energyKcal: '37.0',
        proteinG: '4.0',
        fatG: '1.7',
        saturatedFatG: '0.25',
        transFatG: '0',
        carbohydrateG: '2.6',
        sugarG: '0.52',
        sodiumMg: '22.5',
      ),
    ],
  );

  Widget buildApp({
    required ProductRepository repo,
    BarcodeScannerLauncher? scannerLauncher,
  }) {
    return ProviderScope(
      overrides: [
        productRepositoryProvider.overrideWithValue(repo),
        if (scannerLauncher != null)
          barcodeScannerLauncherProvider.overrideWithValue(scannerLauncher),
      ],
      child: const DietApp(),
    );
  }

  testWidgets('navigates between all four bilingual tabs', (tester) async {
    final repo = _FakeProductRepository(health: true, responses: const {});
    await tester.pumpWidget(buildApp(repo: repo));
    await tester.pumpAndSettle();

    expect(find.text('掃描 · Scan'), findsWidgets);
    expect(find.text('API 正常'), findsOneWidget);

    await tester.tap(find.text('紀錄 · Diary'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('diary_login_prompt_card')), findsOneWidget);

    await tester.tap(find.text('總覽 · Insights'));
    await tester.pumpAndSettle();
    expect(find.text('三大營養素與鈉 · Key Nutrients'), findsOneWidget);

    await tester.tap(find.text('我的 · Profile'));
    await tester.pumpAndSettle();
    final endpointHeading = find.text('開發連線設定 · API Endpoint');
    await tester.dragUntilVisible(
      endpointHeading,
      find.byType(ListView),
      const Offset(0, -200),
    );
    await tester.ensureVisible(endpointHeading);
    await tester.pumpAndSettle();
    expect(endpointHeading, findsOneWidget);
  });

  testWidgets('looks up barcode and toggles nutrition basis', (tester) async {
    final repo = _FakeProductRepository(
      health: true,
      responses: {
        '4710088431234': BarcodeFound(sampleProduct),
        '4710000000000': const BarcodeNotFound(
          gtin: '04710000000000',
          message: '找不到產品',
        ),
        '2000000000008': const BarcodeFailure(
          code: 'BARCODE_STORE_CODE',
          message: '店內碼不查詢全域資料庫',
        ),
      },
    );

    await tester.pumpWidget(buildApp(repo: repo));
    await tester.pumpAndSettle();

    await tester.enterText(
      find.byKey(const Key('barcode_input')),
      '4710088431234',
    );
    await tester.tap(find.byKey(const Key('barcode_submit_button')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('product_result_card')), findsOneWidget);
    expect(find.text('測試豆漿'), findsOneWidget);
    expect(find.text('74.0 kcal'), findsOneWidget);

    final per100Tab = find.text('每 100 毫升 · Per 100 ml');
    await tester.ensureVisible(per100Tab);
    await tester.pumpAndSettle();
    await tester.tap(per100Tab);
    await tester.pumpAndSettle();
    expect(find.text('37.0 kcal'), findsOneWidget);

    await tester.dragUntilVisible(
      find.byKey(const Key('barcode_input')),
      find.byType(ListView),
      const Offset(0, 200),
    );
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const Key('barcode_input')),
      '4710000000000',
    );
    await tester.tap(find.byKey(const Key('barcode_submit_button')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('product_not_found_card')), findsOneWidget);
    expect(find.text('正規化 GTIN：04710000000000'), findsOneWidget);

    await tester.enterText(
      find.byKey(const Key('barcode_input')),
      '2000000000008',
    );
    await tester.tap(find.byKey(const Key('barcode_submit_button')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('barcode_error_card')), findsOneWidget);
    expect(find.text('BARCODE_STORE_CODE'), findsOneWidget);
  });

  testWidgets('validates and updates API base URL in profile tab', (
    tester,
  ) async {
    final repo = _FakeProductRepository(health: false, responses: const {});
    await tester.pumpWidget(buildApp(repo: repo));
    await tester.pumpAndSettle();

    await tester.tap(find.text('我的 · Profile'));
    await tester.pumpAndSettle();

    final urlInput = find.byKey(const Key('api_base_url_input'));
    final urlSave = find.byKey(const Key('api_base_url_save'));
    await tester.dragUntilVisible(
      urlSave,
      find.byType(ListView),
      const Offset(0, -200),
    );
    await tester.ensureVisible(urlInput);
    await tester.pumpAndSettle();

    await tester.enterText(urlInput, 'not-a-url');
    await tester.ensureVisible(urlSave);
    await tester.pumpAndSettle();
    await tester.tap(urlSave);
    await tester.pumpAndSettle();
    expect(find.text('請輸入合法的 http:// 或 https:// 網址'), findsOneWidget);

    await tester.ensureVisible(urlInput);
    await tester.pumpAndSettle();
    await tester.enterText(urlInput, 'http://localhost:8080/');
    await tester.ensureVisible(urlSave);
    await tester.pumpAndSettle();
    await tester.tap(urlSave);
    await tester.pumpAndSettle();
    expect(find.text('已更新 API 位址'), findsOneWidget);

    final container = ProviderScope.containerOf(
      tester.element(find.byType(DietApp)),
    );
    expect(container.read(apiBaseUrlProvider), 'http://localhost:8080');
  });

  testWidgets('camera scan populates barcode and triggers lookup', (
    tester,
  ) async {
    final repo = _FakeProductRepository(
      health: true,
      responses: {'4710088431234': BarcodeFound(sampleProduct)},
    );

    String? nextResult = '4710088431234';
    await tester.pumpWidget(
      buildApp(repo: repo, scannerLauncher: (_) async => nextResult),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('barcode_scan_button')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('product_result_card')), findsOneWidget);
    expect(find.text('測試豆漿'), findsOneWidget);

    // 取消掃描時不覆蓋原本輸入框文字。
    nextResult = null;
    await tester.tap(find.byKey(const Key('barcode_scan_button')));
    await tester.pumpAndSettle();
    final input = tester.widget<TextField>(
      find.byKey(const Key('barcode_input')),
    );
    expect(input.controller?.text, '4710088431234');
  });
}
