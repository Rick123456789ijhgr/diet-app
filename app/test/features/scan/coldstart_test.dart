import 'package:diet_app/app.dart';
import 'package:diet_app/features/scan/data/http_product_repository.dart';
import 'package:diet_app/features/scan/domain/coldstart.dart';
import 'package:diet_app/features/scan/domain/product.dart';
import 'package:diet_app/features/scan/presentation/coldstart_page.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';

class _NotFoundRepo implements ProductRepository {
  @override
  Future<bool> checkHealth() async => true;

  @override
  Future<BarcodeLookupResult> lookupByBarcode(String code) async {
    return const BarcodeNotFound(gtin: '04710000000000', message: '找不到產品');
  }
}

void main() {
  group('coldstart helpers', () {
    test('isValidNonNegativeDecimal2 validates format strictly', () {
      expect(isValidNonNegativeDecimal2('0'), isTrue);
      expect(isValidNonNegativeDecimal2('12.5'), isTrue);
      expect(isValidNonNegativeDecimal2('2.10'), isTrue);
      expect(isValidNonNegativeDecimal2('-1'), isFalse);
      expect(isValidNonNegativeDecimal2('1.234'), isFalse);
      expect(isValidNonNegativeDecimal2('abc'), isFalse);
      expect(isValidNonNegativeDecimal2(''), isFalse);
    });

    test('shouldApplyPrefill protects manually edited fields', () {
      expect(
        shouldApplyPrefill(
          currentValue: '',
          fieldKey: 'energy_kcal',
          prefilledFields: const {},
        ),
        isTrue,
      );
      expect(
        shouldApplyPrefill(
          currentValue: '37.0',
          fieldKey: 'energy_kcal',
          prefilledFields: const {'energy_kcal'},
        ),
        isTrue,
      );
      expect(
        shouldApplyPrefill(
          currentValue: '50.0',
          fieldKey: 'energy_kcal',
          prefilledFields: const {},
        ),
        isFalse,
      );
    });
  });

  testWidgets('cold-start flow prefills, clears badge on edit, and submits', (
    tester,
  ) async {
    Future<void> reveal(Finder finder, {required double delta}) async {
      await tester.dragUntilVisible(
        finder,
        find.byType(ListView),
        Offset(0, delta),
      );
      await Scrollable.ensureVisible(tester.element(finder), alignment: 0.5);
      await tester.pumpAndSettle();
    }

    await tester.pumpWidget(
      const ProviderScope(
        child: MaterialApp(home: ColdStartPage(initialGtin: '04710000000000')),
      ),
    );
    await tester.pumpAndSettle();

    final gtinField = tester.widget<TextField>(
      find.byKey(const Key('coldstart_gtin_input')),
    );
    expect(gtinField.controller?.text, '04710000000000');

    // 附上營養標示示意照片並觸發預填。
    await tester.tap(find.byKey(const Key('coldstart_photo_label')));
    await tester.pumpAndSettle();
    await reveal(
      find.byKey(const Key('coldstart_prefill_button')),
      delta: -200,
    );
    await tester.tap(find.byKey(const Key('coldstart_prefill_button')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('coldstart_checks_card')), findsOneWidget);

    final energyFinder = find.byKey(const Key('coldstart_field_energy_kcal'));
    await reveal(energyFinder, delta: -250);
    expect(find.text('待核對 · Review'), findsWidgets);

    // 編輯產品名稱後再測試小數超過兩位會被擋下。
    final nameFinder = find.byKey(const Key('coldstart_name_input'));
    await reveal(nameFinder, delta: 250);
    await tester.enterText(nameFinder, '示範豆漿');

    await reveal(energyFinder, delta: -250);
    await tester.enterText(energyFinder, '37.123');
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: energyFinder, matching: find.text('待核對 · Review')),
      findsNothing,
    );

    final submitFinder = find.byKey(const Key('coldstart_submit_button'));
    await reveal(submitFinder, delta: -300);
    await tester.tap(submitFinder);
    await tester.pumpAndSettle();

    await reveal(energyFinder, delta: 250);
    expect(find.text('請輸入非負數字（最多兩位小數）'), findsOneWidget);
    expect(find.byKey(const Key('coldstart_submission_card')), findsNothing);

    // 修正為合法兩位小數並成功送審。
    await tester.enterText(energyFinder, '40.25');
    ScaffoldMessenger.of(tester.element(energyFinder)).clearSnackBars();
    await tester.pumpAndSettle();

    await reveal(submitFinder, delta: -300);
    await tester.tap(submitFinder);
    await tester.pumpAndSettle();

    await reveal(
      find.byKey(const Key('coldstart_submission_card')),
      delta: 400,
    );
    expect(find.byKey(const Key('coldstart_submission_card')), findsOneWidget);
    expect(find.text('產品：示範豆漿'), findsOneWidget);
  });

  testWidgets('navigates from PRODUCT_NOT_FOUND to ColdStartPage with GTIN', (
    tester,
  ) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          productRepositoryProvider.overrideWithValue(_NotFoundRepo()),
        ],
        child: const DietApp(),
      ),
    );
    await tester.pumpAndSettle();

    await tester.enterText(
      find.byKey(const Key('barcode_input')),
      '4710000000000',
    );
    await tester.tap(find.byKey(const Key('barcode_submit_button')));
    await tester.pumpAndSettle();

    final addButton = find.byKey(const Key('not_found_add_product_button'));
    await tester.dragUntilVisible(
      addButton,
      find.byType(ListView),
      const Offset(0, -250),
    );
    await tester.tap(addButton);
    await tester.pumpAndSettle();

    expect(find.byType(ColdStartPage), findsOneWidget);
    final gtinField = tester.widget<TextField>(
      find.byKey(const Key('coldstart_gtin_input')),
    );
    expect(gtinField.controller?.text, '04710000000000');
  });
}
