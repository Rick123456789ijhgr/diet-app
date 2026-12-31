import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../api/api_client.dart';
import '../api/api_exception.dart';
import 'auth_token_provider.dart';

/// 登入後的使用者基本資訊（對應 `AuthUser`）。
class AuthUser {
  const AuthUser({
    required this.id,
    required this.username,
    required this.displayName,
  });

  final String id;
  final String username;
  final String displayName;
}

/// 登入工作階段（包含 Bearer Token 與使用者資訊）。
class AuthSession {
  const AuthSession({required this.token, required this.user});

  final String token;
  final AuthUser user;
}

abstract interface class AuthRepository {
  Future<AuthSession> login({
    required String username,
    required String password,
  });

  Future<AuthUser> me();

  Future<void> logout();
}

class HttpAuthRepository implements AuthRepository {
  const HttpAuthRepository(this._client);

  final ApiClient _client;

  @override
  Future<AuthSession> login({
    required String username,
    required String password,
  }) async {
    final json = await _client.postJson('/auth/login', {
      'username': username.trim(),
      'password': password,
    });
    final token = json['token'] as String? ?? '';
    final userMap = json['user'] as Map<String, dynamic>?;
    if (token.isEmpty || userMap == null) {
      throw const ApiException(
        code: 'INVALID_RESPONSE',
        message: '伺服器回傳的登入資料格式不完整。',
      );
    }
    return AuthSession(token: token, user: _parseUser(userMap));
  }

  @override
  Future<AuthUser> me() async {
    final json = await _client.getJson('/auth/me');
    return _parseUser(json);
  }

  @override
  Future<void> logout() async {
    await _client.postNoContent('/auth/logout');
  }

  AuthUser _parseUser(Map<String, dynamic> json) {
    return AuthUser(
      id: json['id'] as String? ?? '',
      username: json['username'] as String? ?? '',
      displayName: json['display_name'] as String? ?? '',
    );
  }
}

final authRepositoryProvider = Provider<AuthRepository>((ref) {
  return HttpAuthRepository(ref.watch(apiClientProvider));
});

class AuthState {
  const AuthState({this.session, this.isLoading = false, this.errorMessage});

  final AuthSession? session;
  final bool isLoading;
  final String? errorMessage;

  bool get isAuthenticated => session != null;
}

class AuthNotifier extends Notifier<AuthState> {
  int _authEpoch = 0;

  @override
  AuthState build() {
    ref.listen<String?>(authUnauthorizedEventProvider, (_, next) {
      if (next != null && state.session != null) {
        clearExpiredSession(next);
        ref.read(authUnauthorizedEventProvider.notifier).clear();
      }
    });
    return const AuthState();
  }

  /// 以帳號與密碼向 Go API 登入，成功後保存 Bearer Token。
  Future<bool> login({
    required String username,
    required String password,
  }) async {
    if (username.trim().isEmpty || password.isEmpty) {
      state = const AuthState(errorMessage: '請輸入帳號與密碼。');
      return false;
    }
    final epoch = ++_authEpoch;
    state = AuthState(session: state.session, isLoading: true);
    try {
      final session = await ref
          .read(authRepositoryProvider)
          .login(username: username, password: password);
      if (!ref.mounted || epoch != _authEpoch) return false;
      ref.read(authTokenProvider.notifier).setToken(session.token);
      state = AuthState(session: session);
      return true;
    } on ApiException catch (e) {
      if (!ref.mounted || epoch != _authEpoch) return false;
      state = AuthState(session: state.session, errorMessage: e.message);
      return false;
    } on Exception {
      if (!ref.mounted || epoch != _authEpoch) return false;
      state = AuthState(
        session: state.session,
        errorMessage: '登入時發生未預期的錯誤，請稍後再試。',
      );
      return false;
    }
  }

  /// 登出並清除本機工作階段（即使伺服器撤銷失敗也會清除本機 token）。
  Future<void> logout() async {
    final epoch = ++_authEpoch;
    state = AuthState(session: state.session, isLoading: true);
    try {
      await ref.read(authRepositoryProvider).logout();
    } on Exception {
      // 忽略網路或過期錯誤，確保本機狀態可正常登出。
    }
    if (!ref.mounted || epoch != _authEpoch) return;
    ref.read(authTokenProvider.notifier).setToken(null);
    state = const AuthState();
  }

  /// 伺服器回傳 401 時清除過期工作階段。
  void clearExpiredSession([String? message]) {
    _authEpoch++;
    ref.read(authTokenProvider.notifier).setToken(null);
    state = AuthState(errorMessage: message ?? '登入已過期，請重新登入。');
  }
}

final authStateProvider = NotifierProvider<AuthNotifier, AuthState>(
  AuthNotifier.new,
);
