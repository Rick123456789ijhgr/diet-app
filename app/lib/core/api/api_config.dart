import 'package:flutter/foundation.dart' show kReleaseMode;
import 'package:flutter_riverpod/flutter_riverpod.dart';

/// 預設連線位址：Android 模擬器透過 `10.0.2.2` 連到開發機 `localhost:8080`。
/// 正式建置請透過 `--dart-define=API_BASE_URL=https://...` 指定 HTTPS 位址。
const String defaultApiBaseUrl = String.fromEnvironment(
  'API_BASE_URL',
  defaultValue: 'http://10.0.2.2:8080',
);

/// 正規化 API 基底網址，去除前後空白與尾端斜線。
String normalizeBaseUrl(String raw) {
  var trimmed = raw.trim();
  while (trimmed.endsWith('/')) {
    trimmed = trimmed.substring(0, trimmed.length - 1);
  }
  return trimmed;
}

/// 驗證 API 基底網址是否合法（拒絕 query、fragment、userinfo；正式版僅接受 https）。
bool isValidApiBaseUrl(String raw) {
  final uri = Uri.tryParse(normalizeBaseUrl(raw));
  if (uri == null ||
      !uri.hasScheme ||
      uri.host.isEmpty ||
      uri.hasQuery ||
      uri.hasFragment ||
      uri.userInfo.isNotEmpty) {
    return false;
  }
  if (kReleaseMode) {
    return uri.scheme == 'https';
  }
  return uri.scheme == 'http' || uri.scheme == 'https';
}

class ApiBaseUrlNotifier extends Notifier<String> {
  @override
  String build() {
    final normalized = normalizeBaseUrl(defaultApiBaseUrl);
    if (kReleaseMode && !isValidApiBaseUrl(normalized)) {
      throw StateError(
        '正式版建置必須透過 --dart-define=API_BASE_URL=https://... 指定合法的 HTTPS API 位址。',
      );
    }
    return normalized;
  }

  /// 更新目前開發連線用的 Go API 基底網址。
  bool update(String raw) {
    if (!isValidApiBaseUrl(raw)) {
      return false;
    }
    state = normalizeBaseUrl(raw);
    return true;
  }

  /// 重設為預設值。
  void reset() {
    state = normalizeBaseUrl(defaultApiBaseUrl);
  }
}

final apiBaseUrlProvider = NotifierProvider<ApiBaseUrlNotifier, String>(
  ApiBaseUrlNotifier.new,
);
