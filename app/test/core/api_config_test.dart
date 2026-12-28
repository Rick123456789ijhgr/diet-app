import 'package:diet_app/core/api/api_config.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  group('api_config', () {
    test('normalizeBaseUrl strips whitespace and trailing slashes', () {
      expect(
        normalizeBaseUrl('  http://localhost:8080///  '),
        'http://localhost:8080',
      );
      expect(
        normalizeBaseUrl('https://api.example.com'),
        'https://api.example.com',
      );
    });

    test('isValidApiBaseUrl accepts http and https with host', () {
      expect(isValidApiBaseUrl('http://10.0.2.2:8080'), isTrue);
      expect(isValidApiBaseUrl('https://diet.example.com/api'), isTrue);
      expect(isValidApiBaseUrl('ftp://example.com'), isFalse);
      expect(isValidApiBaseUrl('localhost:8080'), isFalse);
      expect(isValidApiBaseUrl('https://api.example.com?x=1'), isFalse);
      expect(isValidApiBaseUrl('https://api.example.com#frag'), isFalse);
      expect(isValidApiBaseUrl('https://user:pass@api.example.com'), isFalse);
      expect(isValidApiBaseUrl(''), isFalse);
    });
  });
}
