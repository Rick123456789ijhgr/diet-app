import 'package:diet_app/features/scan/presentation/barcode_scanner_page.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  group('extractFirstBarcodeValue', () {
    test('returns first trimmed non-empty barcode', () {
      expect(
        extractFirstBarcodeValue([null, '', '   ', ' 4710088431234 ', '1234']),
        '4710088431234',
      );
    });

    test('returns null when no valid barcode exists', () {
      expect(extractFirstBarcodeValue([null, '', '   ']), isNull);
      expect(extractFirstBarcodeValue(const []), isNull);
    });
  });
}
