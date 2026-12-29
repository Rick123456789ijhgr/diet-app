import 'package:flutter/foundation.dart' show kDebugMode;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/api/api_config.dart';
import '../../../core/auth/auth_state.dart';
import '../../diary/data/http_diary_repository.dart';
import '../../scan/presentation/scan_providers.dart';
import '../data/fake_profile_repository.dart';

class ProfilePage extends ConsumerStatefulWidget {
  const ProfilePage({super.key});

  @override
  ConsumerState<ProfilePage> createState() => _ProfilePageState();
}

class _ProfilePageState extends ConsumerState<ProfilePage> {
  late final TextEditingController _urlController;
  final TextEditingController _usernameController = TextEditingController();
  final TextEditingController _passwordController = TextEditingController();
  String? _urlError;

  @override
  void initState() {
    super.initState();
    _urlController = TextEditingController(text: ref.read(apiBaseUrlProvider));
  }

  @override
  void dispose() {
    _urlController.dispose();
    _usernameController.dispose();
    _passwordController.dispose();
    super.dispose();
  }

  Future<void> _login() async {
    FocusScope.of(context).unfocus();
    final ok = await ref
        .read(authStateProvider.notifier)
        .login(
          username: _usernameController.text,
          password: _passwordController.text,
        );
    if (!mounted) return;
    if (ok) {
      _passwordController.clear();
      ref.invalidate(diaryEntriesProvider);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('登入成功')));
    }
  }

  Future<void> _logout() async {
    await ref.read(authStateProvider.notifier).logout();
    if (!mounted) return;
    ref.invalidate(diaryEntriesProvider);
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(const SnackBar(content: Text('已登出')));
  }

  void _saveBaseUrl() {
    final ok = ref
        .read(apiBaseUrlProvider.notifier)
        .update(_urlController.text);
    setState(() {
      _urlError = ok ? null : '請輸入合法的 http:// 或 https:// 網址';
    });
    if (ok) {
      ref.invalidate(healthCheckProvider);
      FocusScope.of(context).unfocus();
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('已更新 API 位址')));
    }
  }

  void _resetBaseUrl() {
    ref.read(apiBaseUrlProvider.notifier).reset();
    _urlController.text = ref.read(apiBaseUrlProvider);
    setState(() => _urlError = null);
    ref.invalidate(healthCheckProvider);
  }

  @override
  Widget build(BuildContext context) {
    final auth = ref.watch(authStateProvider);
    final profileAsync = ref.watch(userProfileProvider);
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Scaffold(
      appBar: AppBar(title: const Text('我的 · Profile')),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          Card(
            key: const Key('account_auth_card'),
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: auth.isAuthenticated
                  ? Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Row(
                          children: [
                            CircleAvatar(
                              backgroundColor: colors.primaryContainer,
                              foregroundColor: colors.onPrimaryContainer,
                              child: const Icon(Icons.verified_user_outlined),
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    auth.session!.user.displayName,
                                    style: theme.textTheme.titleMedium,
                                  ),
                                  Text(
                                    '@${auth.session!.user.username}',
                                    style: theme.textTheme.bodySmall?.copyWith(
                                      color: colors.onSurfaceVariant,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 12),
                        OutlinedButton.icon(
                          key: const Key('auth_logout_button'),
                          onPressed: auth.isLoading ? null : _logout,
                          icon: const Icon(Icons.logout),
                          label: const Text('登出 · Sign Out'),
                        ),
                      ],
                    )
                  : Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Text(
                          '帳號登入 · Account Sign In',
                          style: theme.textTheme.titleMedium,
                        ),
                        const SizedBox(height: 6),
                        Text(
                          '登入後即可使用食物照片辨識與飲食紀錄同步功能。',
                          style: theme.textTheme.bodySmall?.copyWith(
                            color: colors.onSurfaceVariant,
                          ),
                        ),
                        const SizedBox(height: 12),
                        TextField(
                          key: const Key('auth_username_input'),
                          controller: _usernameController,
                          enabled: !auth.isLoading,
                          decoration: const InputDecoration(
                            labelText: '帳號 · Username',
                          ),
                        ),
                        const SizedBox(height: 8),
                        TextField(
                          key: const Key('auth_password_input'),
                          controller: _passwordController,
                          enabled: !auth.isLoading,
                          obscureText: true,
                          onSubmitted: auth.isLoading ? null : (_) => _login(),
                          decoration: const InputDecoration(
                            labelText: '密碼 · Password',
                          ),
                        ),
                        if (auth.errorMessage != null) ...[
                          const SizedBox(height: 8),
                          Text(
                            auth.errorMessage!,
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: colors.error,
                            ),
                          ),
                        ],
                        const SizedBox(height: 12),
                        FilledButton(
                          key: const Key('auth_login_button'),
                          onPressed: auth.isLoading ? null : _login,
                          child: Text(
                            auth.isLoading ? '登入中...' : '登入 · Sign In',
                          ),
                        ),
                      ],
                    ),
            ),
          ),
          const SizedBox(height: 16),
          profileAsync.when(
            loading: () => const Card(
              child: Padding(
                padding: EdgeInsets.all(24),
                child: Center(child: CircularProgressIndicator()),
              ),
            ),
            error: (err, _) => Card(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Text('載入失敗：$err'),
              ),
            ),
            data: (profile) => Card(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        CircleAvatar(
                          backgroundColor: colors.primaryContainer,
                          foregroundColor: colors.onPrimaryContainer,
                          child: const Icon(Icons.person_outline),
                        ),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                profile.displayName,
                                style: theme.textTheme.titleMedium,
                              ),
                              Text(
                                profile.goalLabel,
                                style: theme.textTheme.bodySmall?.copyWith(
                                  color: colors.onSurfaceVariant,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 12),
                    Wrap(
                      spacing: 8,
                      runSpacing: 8,
                      children: [
                        for (final item in profile.restrictions)
                          Chip(label: Text(item)),
                      ],
                    ),
                    const SizedBox(height: 8),
                    Text(
                      '個人目標與偏好由模組五 API 提供後將取代此示範內容。',
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: colors.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
          if (kDebugMode) ...[
            const SizedBox(height: 16),
            Card(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Text(
                      '開發連線設定 · API Endpoint',
                      style: theme.textTheme.titleMedium,
                    ),
                    const SizedBox(height: 6),
                    Text(
                      'Android 模擬器預設為 http://10.0.2.2:8080；'
                      '使用 adb reverse 時可改為 http://localhost:8080。',
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: colors.onSurfaceVariant,
                      ),
                    ),
                    const SizedBox(height: 12),
                    TextField(
                      key: const Key('api_base_url_input'),
                      controller: _urlController,
                      keyboardType: TextInputType.url,
                      decoration: InputDecoration(
                        labelText: 'Go API 基底網址 · Base URL',
                        errorText: _urlError,
                      ),
                    ),
                    const SizedBox(height: 12),
                    Row(
                      children: [
                        Expanded(
                          child: FilledButton(
                            key: const Key('api_base_url_save'),
                            onPressed: _saveBaseUrl,
                            child: const Text('套用 · Apply'),
                          ),
                        ),
                        const SizedBox(width: 8),
                        OutlinedButton(
                          onPressed: _resetBaseUrl,
                          child: const Text('重設 · Reset'),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }
}
