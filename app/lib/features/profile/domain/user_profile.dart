class UserProfile {
  const UserProfile({
    required this.displayName,
    required this.goalLabel,
    required this.restrictions,
  });

  final String displayName;
  final String goalLabel;
  final List<String> restrictions;
}

abstract interface class ProfileRepository {
  Future<UserProfile> fetchProfile();
}
