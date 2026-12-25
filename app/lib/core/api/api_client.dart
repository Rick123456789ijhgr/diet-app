import 'dart:async';
import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:http/http.dart' as http;

import 'api_config.dart';
import 'api_exception.dart';

/// 輕量 HTTP 包裝層，目前對應 `openapi/openapi.yaml` 的 `/healthz` 與
/// `/products/by-barcode/{code}`。待 `openapi-generator` 接進 `Makefile` 後，
/// 只需替換 `data/` 層即可，不影響 `domain/` 與畫面層。
class ApiClient {
  ApiClient({
    required this.baseUrl,
    http.Client? httpClient,
    this.timeout = const Duration(seconds: 8),
  }) : _http = httpClient ?? http.Client();

  final String baseUrl;
  final http.Client _http;
  final Duration timeout;

  Uri _buildUri(String path) {
    final normalizedPath = path.startsWith('/') ? path : '/$path';
    return Uri.parse('$baseUrl$normalizedPath');
  }

  /// 取得純文字回應（例如 `GET /healthz`）。
  Future<String> getText(String path) async {
    final response = await _send(() => _http.get(_buildUri(path)));
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return utf8.decode(response.bodyBytes).trim();
    }
    throw _parseError(response);
  }

  /// 取得 JSON 物件回應（例如 `GET /products/by-barcode/{code}`）。
  Future<Map<String, dynamic>> getJson(String path) async {
    final response = await _send(
      () => _http.get(
        _buildUri(path),
        headers: const {'Accept': 'application/json'},
      ),
    );
    if (response.statusCode >= 200 && response.statusCode < 300) {
      try {
        final decoded = jsonDecode(utf8.decode(response.bodyBytes));
        if (decoded is Map<String, dynamic>) {
          return decoded;
        }
      } on FormatException {
        throw ApiException(
          code: 'INVALID_RESPONSE',
          message: '伺服器回傳非預期格式。',
          statusCode: response.statusCode,
        );
      }
      throw ApiException(
        code: 'INVALID_RESPONSE',
        message: '伺服器回傳的 JSON 不是物件。',
        statusCode: response.statusCode,
      );
    }
    throw _parseError(response);
  }

  Future<http.Response> _send(Future<http.Response> Function() request) async {
    try {
      return await request().timeout(timeout);
    } on TimeoutException {
      throw const ApiException(
        code: 'NETWORK_TIMEOUT',
        message: '連線逾時，請確認 Go API 是否已啟動。',
      );
    } on http.ClientException catch (e) {
      throw ApiException(code: 'NETWORK_ERROR', message: e.message);
    } on Exception catch (e) {
      throw ApiException(code: 'NETWORK_ERROR', message: e.toString());
    }
  }

  ApiException _parseError(http.Response response) {
    try {
      final raw = utf8.decode(response.bodyBytes);
      final decoded = jsonDecode(raw);
      if (decoded is Map<String, dynamic>) {
        final code = decoded['code'];
        final message = decoded['message'];
        final field = decoded['field'];
        final gtin = decoded['gtin'];
        return ApiException(
          code: code is String && code.isNotEmpty
              ? code
              : 'HTTP_${response.statusCode}',
          message: message is String && message.isNotEmpty
              ? message
              : '請求失敗（HTTP ${response.statusCode}）',
          statusCode: response.statusCode,
          field: field is String ? field : null,
          gtin: gtin is String ? gtin : null,
        );
      }
    } on FormatException {
      // 回傳非 JSON 時改用狀態碼建立錯誤。
    }
    return ApiException(
      code: 'HTTP_${response.statusCode}',
      message: '請求失敗（HTTP ${response.statusCode}）',
      statusCode: response.statusCode,
    );
  }
}

final httpClientProvider = Provider<http.Client>((ref) {
  final client = http.Client();
  ref.onDispose(client.close);
  return client;
});

final apiClientProvider = Provider<ApiClient>((ref) {
  final baseUrl = ref.watch(apiBaseUrlProvider);
  final client = ref.watch(httpClientProvider);
  return ApiClient(baseUrl: baseUrl, httpClient: client);
});
