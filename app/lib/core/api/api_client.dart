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
  }) : _http = httpClient ?? http.Client(),
       _ownsClient = httpClient == null;

  final String baseUrl;
  final http.Client _http;
  final bool _ownsClient;
  final Duration timeout;

  /// 若由 ApiClient 自行建立底層 http.Client，釋放其連線資源。
  void close() {
    if (_ownsClient) {
      _http.close();
    }
  }

  Uri _buildUri(String path) {
    final base = Uri.parse(baseUrl);
    final basePath = base.path.endsWith('/')
        ? base.path.substring(0, base.path.length - 1)
        : base.path;
    final relPath = path.startsWith('/') ? path : '/$path';
    return base.replace(path: '$basePath$relPath', query: null, fragment: null);
  }

  /// 取得純文字回應（例如 `GET /healthz`）。
  Future<String> getText(String path) async {
    final response = await _send(() => _http.get(_buildUri(path)));
    if (response.statusCode >= 200 && response.statusCode < 300) {
      try {
        return utf8.decode(response.bodyBytes).trim();
      } on FormatException {
        throw ApiException(
          code: 'INVALID_RESPONSE',
          message: '伺服器回傳非預期的文字編碼。',
          statusCode: response.statusCode,
        );
      }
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
    } on http.ClientException {
      throw const ApiException(
        code: 'NETWORK_ERROR',
        message: '無法連線至伺服器，請確認網路狀態或稍後再試。',
      );
    } on Exception {
      throw const ApiException(
        code: 'NETWORK_ERROR',
        message: '網路請求發生錯誤，請稍後再試。',
      );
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
