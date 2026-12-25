import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../domain/user_profile.dart';

/// 模組五尚未提供個人設定 API 前使用的假資料儲存庫。
class FakeProfileRepository implements ProfileRepository {
  const FakeProfileRepository();

  @override
  Future<UserProfile> fetchProfile() async {
    return const UserProfile(
      displayName: '測試使用者（示範）',
      goalLabel: '維持健康體態 · Maintenance',
      restrictions: ['無特殊過敏原 · None'],
    );
  }
}

final profileRepositoryProvider = Provider<ProfileRepository>(
  (_) => const FakeProfileRepository(),
);

final userProfileProvider = FutureProvider<UserProfile>((ref) {
  return ref.watch(profileRepositoryProvider).fetchProfile();
});
