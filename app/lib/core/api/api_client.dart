import 'dart:async';
import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:http/http.dart' as http;

import '../auth/auth_token_provider.dart';
import 'api_config.dart';
import 'api_exception.dart';

/// 輕量 HTTP 包裝層，對應 `openapi/openapi.yaml` 的 REST API。
/// 待 `openapi-generator` 接進 `Makefile` 後，只需替換 `data/` 層即可，不影響 `domain/` 與畫面層。
class ApiClient {
  ApiClient({
    required this.baseUrl,
    http.Client? httpClient,
    this.timeout = const Duration(seconds: 15),
    this.sseReadTimeout = const Duration(seconds: 30),
    String? Function()? tokenGetter,
    void Function(String message)? onUnauthorized,
  }) : _http = httpClient ?? http.Client(),
       _ownsClient = httpClient == null,
       _tokenGetter = tokenGetter,
       _onUnauthorized = onUnauthorized;

  final String baseUrl;
  final http.Client _http;
  final bool _ownsClient;
  final Duration timeout;
  final Duration sseReadTimeout;
  final String? Function()? _tokenGetter;
  final void Function(String message)? _onUnauthorized;

  /// 若由 ApiClient 自行建立底層 http.Client，釋放其連線資源。
  void close() {
    if (_ownsClient) {
      _http.close();
    }
  }

  Uri _buildUri(String path, {Map<String, String>? queryParameters}) {
    final base = Uri.parse(baseUrl);
    final basePath = base.path.endsWith('/')
        ? base.path.substring(0, base.path.length - 1)
        : base.path;
    final relPath = path.startsWith('/') ? path : '/$path';
    final cleanQuery = queryParameters == null || queryParameters.isEmpty
        ? null
        : queryParameters;
    return base.replace(
      path: '$basePath$relPath',
      queryParameters: cleanQuery,
      fragment: null,
    );
  }

  Map<String, String> _headers({bool jsonBody = false}) {
    final headers = <String, String>{'Accept': 'application/json'};
    if (jsonBody) {
      headers['Content-Type'] = 'application/json; charset=utf-8';
    }
    final token = _tokenGetter?.call();
    if (token != null && token.isNotEmpty) {
      headers['Authorization'] = 'Bearer $token';
    }
    return headers;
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

  /// 取得 JSON 物件回應（例如 `GET /products/by-barcode/{code}`、`GET /jobs/{id}`）。
  Future<Map<String, dynamic>> getJson(
    String path, {
    Map<String, String>? queryParameters,
  }) async {
    final response = await _send(
      () => _http.get(
        _buildUri(path, queryParameters: queryParameters),
        headers: _headers(),
      ),
    );
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return _decodeJsonMap(response);
    }
    throw _parseError(response);
  }

  /// 取得 JSON 陣列回應（例如 `GET /diary/entries`）。
  Future<List<dynamic>> getJsonList(
    String path, {
    Map<String, String>? queryParameters,
  }) async {
    final response = await _send(
      () => _http.get(
        _buildUri(path, queryParameters: queryParameters),
        headers: _headers(),
      ),
    );
    if (response.statusCode >= 200 && response.statusCode < 300) {
      try {
        final decoded = jsonDecode(utf8.decode(response.bodyBytes));
        if (decoded is List<dynamic>) {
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
        message: '伺服器回傳的 JSON 不是陣列。',
        statusCode: response.statusCode,
      );
    }
    throw _parseError(response);
  }

  /// 送出 JSON 並取得 JSON 物件回應（例如 `POST /auth/login`、`POST /recognition/food`、`POST /diary/entries`）。
  Future<Map<String, dynamic>> postJson(
    String path,
    Map<String, dynamic> body, {
    Duration? requestTimeout,
  }) async {
    final response = await _send(
      () => _http.post(
        _buildUri(path),
        headers: _headers(jsonBody: true),
        body: jsonEncode(body),
      ),
      overrideTimeout: requestTimeout,
    );
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return _decodeJsonMap(response);
    }
    throw _parseError(response);
  }

  /// 送出無回應本文的 POST 請求（例如 `POST /auth/logout` 回傳 204）。
  Future<void> postNoContent(String path) async {
    final response = await _send(
      () => _http.post(_buildUri(path), headers: _headers()),
    );
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return;
    }
    throw _parseError(response);
  }

  /// 送出 PATCH JSON 並取得 JSON 物件回應（例如 `PATCH /diary/entries/{id}`）。
  Future<Map<String, dynamic>> patchJson(
    String path,
    Map<String, dynamic> body, {
    Duration? requestTimeout,
  }) async {
    final response = await _send(
      () => _http.patch(
        _buildUri(path),
        headers: _headers(jsonBody: true),
        body: jsonEncode(body),
      ),
      overrideTimeout: requestTimeout,
    );
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return _decodeJsonMap(response);
    }
    throw _parseError(response);
  }

  /// 送出無回應本文的 DELETE 請求（例如 `DELETE /diary/entries/{id}` 回傳 204）。
  Future<void> deleteNoContent(String path) async {
    final response = await _send(
      () => _http.delete(_buildUri(path), headers: _headers()),
    );
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return;
    }
    throw _parseError(response);
  }

  /// 訂閱 Server-Sent Events 串流（例如 `GET /jobs/{id}/events`），逐筆回傳事件的 `data` 本文。
  Stream<String> getSseDataEvents(String path) async* {
    final req = http.Request('GET', _buildUri(path));
    req.headers['Accept'] = 'text/event-stream';
    final token = _tokenGetter?.call();
    if (token != null && token.isNotEmpty) {
      req.headers['Authorization'] = 'Bearer $token';
    }

    final http.StreamedResponse response;
    try {
      response = await _http.send(req).timeout(timeout);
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

    if (response.statusCode < 200 || response.statusCode >= 300) {
      final bytes = await response.stream.toBytes();
      throw _parseError(http.Response.bytes(bytes, response.statusCode));
    }

    final dataLines = <String>[];
    final lines = response.stream
        .transform(utf8.decoder)
        .transform(const LineSplitter())
        .timeout(sseReadTimeout);
    try {
      await for (final line in lines) {
        if (line.isEmpty) {
          if (dataLines.isNotEmpty) {
            yield dataLines.join('\n');
            dataLines.clear();
          }
          continue;
        }
        if (line.startsWith(':')) {
          continue; // keepalive 註解行
        }
        if (line.startsWith('data:')) {
          var payload = line.substring(5);
          if (payload.startsWith(' ')) {
            payload = payload.substring(1);
          }
          dataLines.add(payload);
        }
      }
    } on TimeoutException {
      throw const ApiException(
        code: 'NETWORK_TIMEOUT',
        message: '即時進度串流逾時，將改以輪詢補齊結果。',
      );
    }
    if (dataLines.isNotEmpty) {
      yield dataLines.join('\n');
    }
  }

  Map<String, dynamic> _decodeJsonMap(http.Response response) {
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

  Future<http.Response> _send(
    Future<http.Response> Function() request, {
    Duration? overrideTimeout,
  }) async {
    try {
      return await request().timeout(overrideTimeout ?? timeout);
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
    ApiException parsed = ApiException(
      code: 'HTTP_${response.statusCode}',
      message: '請求失敗（HTTP ${response.statusCode}）',
      statusCode: response.statusCode,
    );
    try {
      final raw = utf8.decode(response.bodyBytes);
      final decoded = jsonDecode(raw);
      if (decoded is Map<String, dynamic>) {
        final code = decoded['code'];
        final message = decoded['message'];
        final field = decoded['field'];
        final gtin = decoded['gtin'];
        parsed = ApiException(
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
    if (parsed.statusCode == 401 &&
        (_tokenGetter?.call()?.isNotEmpty ?? false)) {
      _onUnauthorized?.call(parsed.message);
    }
    return parsed;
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
  return ApiClient(
    baseUrl: baseUrl,
    httpClient: client,
    tokenGetter: () => ref.read(authTokenProvider),
    onUnauthorized: (message) =>
        ref.read(authUnauthorizedEventProvider.notifier).notify(message),
  );
});
