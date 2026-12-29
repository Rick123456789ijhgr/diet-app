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
