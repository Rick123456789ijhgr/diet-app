import 'package:flutter_riverpod/flutter_riverpod.dart';

class _AuthTokenNotifier extends Notifier<String?> {
  @override
  String? build() => null;

  void setToken(String? token) {
    final trimmed = token?.trim();
    state = (trimmed == null || trimmed.isEmpty) ? null : trimmed;
  }
}

/// 目前工作階段的 Bearer Token；由 `ApiClient` 讀取並附於受保護端點的 Authorization 標頭。
final authTokenProvider = NotifierProvider<_AuthTokenNotifier, String?>(
  _AuthTokenNotifier.new,
);

class _AuthUnauthorizedEventNotifier extends Notifier<String?> {
  @override
  String? build() => null;

  void notify(String message) {
    state = message;
  }

  void clear() {
    state = null;
  }
}

/// 當已帶 Token 的請求收到 401 Unauthorized 時發出的通知，由 `AuthNotifier` 統一清除過期工作階段。
final authUnauthorizedEventProvider =
    NotifierProvider<_AuthUnauthorizedEventNotifier, String?>(
      _AuthUnauthorizedEventNotifier.new,
    );
