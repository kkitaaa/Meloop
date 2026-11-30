class SocialFriend {
  const SocialFriend({
    required this.friendshipId,
    required this.userId,
    required this.username,
    this.avatarUrl,
    this.status = 'ACEPTADA',
  });

  final String friendshipId;
  final String userId;
  final String username;
  final String? avatarUrl;
  final String status;

  factory SocialFriend.fromJson(Object? json) {
    if (json is! Map<String, dynamic>) {
      throw const FormatException('Un amigo tiene datos inválidos.');
    }

    final userId = (json['id_usuario'] ?? json['user_id'] ?? json['id'])
        ?.toString()
        .trim();
    final friendshipId = (json['id_amistad'] ?? json['friendship_id'] ?? userId)
        ?.toString()
        .trim();
    final rawUsername = (json['username'] ?? json['nombre'] ?? json['name'])
        ?.toString()
        .trim();
    final rawAvatar = (json['avatar_url'] ?? json['foto_perfil'])
        ?.toString()
        .trim();
    final rawStatus = json['estado']?.toString().trim();

    if (userId == null || userId.isEmpty) {
      throw const FormatException('Un amigo no incluye id_usuario válido.');
    }

    return SocialFriend(
      friendshipId: (friendshipId != null && friendshipId.isNotEmpty)
          ? friendshipId
          : userId,
      userId: userId,
      username: (rawUsername != null && rawUsername.isNotEmpty)
          ? rawUsername
          : userId,
      avatarUrl: (rawAvatar != null && rawAvatar.isNotEmpty) ? rawAvatar : null,
      status: (rawStatus != null && rawStatus.isNotEmpty)
          ? rawStatus
          : 'ACEPTADA',
    );
  }

  static List<SocialFriend> listFromJson(Object? json) {
    final items = json is List
        ? json
        : json is Map<String, dynamic>
        ? json['items'] ?? json['friends'] ?? json['results']
        : null;
    if (items is! List) {
      throw const FormatException('La lista de amigos es inválida.');
    }
    return items.map(SocialFriend.fromJson).toList();
  }
}

class SocialFriendRequest {
  const SocialFriendRequest({
    required this.id,
    required this.senderId,
    required this.receiverId,
    required this.status,
    required this.username,
    this.avatarUrl,
  });

  final String id;
  final String senderId;
  final String receiverId;
  final String status;
  final String username;
  final String? avatarUrl;

  String otherUserId({required bool isReceived}) =>
      isReceived ? senderId : receiverId;

  String displayName({required bool isReceived}) {
    if (username.trim().isNotEmpty) return username.trim();
    final fallback = otherUserId(isReceived: isReceived);
    return fallback.isNotEmpty ? fallback : 'Usuario';
  }

  SocialFriendRequest copyWith({String? username, String? avatarUrl}) {
    return SocialFriendRequest(
      id: id,
      senderId: senderId,
      receiverId: receiverId,
      status: status,
      username: username ?? this.username,
      avatarUrl: avatarUrl ?? this.avatarUrl,
    );
  }

  factory SocialFriendRequest.fromJson(Object? json) {
    if (json is! Map<String, dynamic>) {
      throw const FormatException('Una solicitud de amistad es inválida.');
    }

    final id = (json['id_amistad'] ?? json['id'])?.toString().trim();
    final senderId = (json['id_usuario_1'] ?? json['sender_id'] ?? '')
        .toString()
        .trim();
    final receiverId = (json['id_usuario_2'] ?? json['receiver_id'] ?? '')
        .toString()
        .trim();
    final status = (json['estado'] ?? json['status'] ?? 'PENDIENTE')
        .toString()
        .trim();
    final username = (json['username'] ?? json['nombre'] ?? '')
        .toString()
        .trim();
    final rawAvatar = (json['avatar_url'] ?? json['foto_perfil'])
        ?.toString()
        .trim();

    if (id == null || id.isEmpty) {
      throw const FormatException('La solicitud no incluye id_amistad válido.');
    }

    return SocialFriendRequest(
      id: id,
      senderId: senderId,
      receiverId: receiverId,
      status: status,
      username: username,
      avatarUrl: (rawAvatar != null && rawAvatar.isNotEmpty) ? rawAvatar : null,
    );
  }

  static List<SocialFriendRequest> listFromJson(Object? json) {
    final items = json is List
        ? json
        : json is Map<String, dynamic>
        ? json['items'] ?? json['requests'] ?? json['results']
        : null;
    if (items is! List) {
      throw const FormatException(
        'La lista de solicitudes de amistad es inválida.',
      );
    }
    return items.map(SocialFriendRequest.fromJson).toList();
  }
}

class SocialUserProfile {
  const SocialUserProfile({
    required this.id,
    required this.username,
    this.avatarUrl,
    this.bannerUrl,
    this.biography = '',
    this.level = 1,
    this.experience = 0,
    this.isFriend = false,
    this.isPrivate = false,
    this.friendshipStatus = 'none',
    this.friendshipId,
    this.canSendFriendRequest = true,
    this.friendsCount = 0,
    this.postsCount = 0,
  });

  final String id;
  final String username;
  final String? avatarUrl;
  final String? bannerUrl;
  final String biography;
  final int level;
  final int experience;
  final bool isFriend;
  final bool isPrivate;
  final String friendshipStatus;
  final String? friendshipId;
  final bool canSendFriendRequest;
  final int friendsCount;
  final int postsCount;

  static String normalizeFriendshipStatus(
    String? raw, {
    bool isFriend = false,
  }) {
    final value = (raw ?? '').trim().toLowerCase();
    switch (value) {
      case 'friends':
      case 'accepted':
      case 'aceptada':
        return 'friends';
      case 'pending_sent':
      case 'sent':
        return 'pending_sent';
      case 'pending_received':
      case 'received':
        return 'pending_received';
      case 'pending':
      case 'pendiente':
        return 'pending_sent';
      default:
        return isFriend ? 'friends' : 'none';
    }
  }

  factory SocialUserProfile.fromJson(Object? json) {
    if (json is! Map<String, dynamic>) {
      throw const FormatException('El perfil de usuario es inválido.');
    }

    final id = (json['id_usuario'] ?? json['id'])?.toString().trim();
    final username = (json['username'] ?? json['nombre'] ?? json['name'])
        ?.toString()
        .trim();
    if (id == null || id.isEmpty || username == null || username.isEmpty) {
      throw const FormatException('El perfil no incluye datos de identidad.');
    }

    final rawAvatar = (json['foto_perfil'] ?? json['avatar_url'])
        ?.toString()
        .trim();
    final rawBanner = json['banner']?.toString().trim();
    final rawBio = json['biografia']?.toString() ?? '';
    final rawLevel = json['nivel'] ?? json['id_nivel'];
    final level = rawLevel is num ? rawLevel.toInt() : 1;
    final rawExp = json['experiencia'];
    final experience = rawExp is num ? rawExp.toInt() : 0;

    final isFriend = json['es_amigo'] == true;
    final isPrivate = json['perfil_privado'] == true;
    final friendshipStatus = normalizeFriendshipStatus(
      json['estado_amistad']?.toString(),
      isFriend: isFriend,
    );
    final rawFriendshipId = json['id_amistad']?.toString().trim();
    final canSendRaw = json['puede_enviar_solicitud'];
    final canSend = canSendRaw is bool
        ? canSendRaw
        : friendshipStatus == 'none';

    final stats = json['estadisticas'];
    var friendsCount = 0;
    var postsCount = 0;
    if (stats is Map<String, dynamic>) {
      final rawFriends = stats['amigos'];
      final rawPosts = stats['publicaciones'];
      if (rawFriends is num) friendsCount = rawFriends.toInt();
      if (rawPosts is num) postsCount = rawPosts.toInt();
    }

    return SocialUserProfile(
      id: id,
      username: username,
      avatarUrl: (rawAvatar != null && rawAvatar.isNotEmpty) ? rawAvatar : null,
      bannerUrl: (rawBanner != null && rawBanner.isNotEmpty) ? rawBanner : null,
      biography: rawBio,
      level: level > 0 ? level : 1,
      experience: experience >= 0 ? experience : 0,
      isFriend: isFriend || friendshipStatus == 'friends',
      isPrivate: isPrivate,
      friendshipStatus: friendshipStatus,
      friendshipId: (rawFriendshipId != null && rawFriendshipId.isNotEmpty)
          ? rawFriendshipId
          : null,
      canSendFriendRequest: canSend,
      friendsCount: friendsCount,
      postsCount: postsCount,
    );
  }

  SocialUserProfile copyWith({
    String? username,
    String? avatarUrl,
    String? biography,
    int? level,
    int? experience,
    bool? isFriend,
    bool? isPrivate,
    String? friendshipStatus,
    String? friendshipId,
    bool clearFriendshipId = false,
    bool? canSendFriendRequest,
    int? friendsCount,
    int? postsCount,
  }) {
    return SocialUserProfile(
      id: id,
      username: username ?? this.username,
      avatarUrl: avatarUrl ?? this.avatarUrl,
      bannerUrl: bannerUrl,
      biography: biography ?? this.biography,
      level: level ?? this.level,
      experience: experience ?? this.experience,
      isFriend: isFriend ?? this.isFriend,
      isPrivate: isPrivate ?? this.isPrivate,
      friendshipStatus: friendshipStatus ?? this.friendshipStatus,
      friendshipId: clearFriendshipId
          ? null
          : (friendshipId ?? this.friendshipId),
      canSendFriendRequest: canSendFriendRequest ?? this.canSendFriendRequest,
      friendsCount: friendsCount ?? this.friendsCount,
      postsCount: postsCount ?? this.postsCount,
    );
  }
}
