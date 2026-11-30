class MutualFriend {
  final String id;
  final String username;
  final String? avatarUrl;

  const MutualFriend({
    required this.id,
    required this.username,
    this.avatarUrl,
  });

  factory MutualFriend.fromJson(Object? json) {
    if (json is! Map<String, dynamic>) {
      throw const FormatException('Un amigo en común tiene datos inválidos.');
    }
    final id = json['id_usuario'] ?? json['id'];
    final username = json['username'];
    final avatar = json['avatar_url'];
    if (id is! String ||
        id.isEmpty ||
        username is! String ||
        (avatar != null && avatar is! String)) {
      throw const FormatException('Un amigo en común tiene datos inválidos.');
    }

    final normalizedAvatar = (avatar as String?)?.trim();
    return MutualFriend(
      id: id,
      username: username,
      avatarUrl: (normalizedAvatar != null && normalizedAvatar.isNotEmpty)
          ? normalizedAvatar
          : null,
    );
  }
}

class MutualFriendsPage {
  final List<MutualFriend> items;
  final int totalCount;
  final bool hidden;
  final String? nextCursor;
  final bool hasMore;

  const MutualFriendsPage({
    required this.items,
    required this.totalCount,
    required this.hidden,
    required this.nextCursor,
    required this.hasMore,
  });

  factory MutualFriendsPage.fromJson(Object? json) {
    if (json is! Map<String, dynamic>) {
      throw const FormatException(
        'La respuesta de amigos en común tiene datos inválidos.',
      );
    }

    final rawItems = json['items'] ?? json['friends'];
    final rawTotalCount = json['totalCount'] ?? json['count'];
    final rawHidden = json['hidden'] ?? false;
    final rawNextCursor = json['nextCursor'] ?? json['next_cursor'];
    final rawHasMore = json['hasMore'];

    if (rawItems is! List ||
        rawTotalCount is! int ||
        rawHidden is! bool ||
        (rawNextCursor != null && rawNextCursor is! String) ||
        (rawHasMore != null && rawHasMore is! bool)) {
      throw const FormatException(
        'La respuesta de amigos en común tiene datos inválidos.',
      );
    }

    if (rawTotalCount < 0) {
      throw const FormatException('El conteo de amigos no puede ser negativo.');
    }

    final normalizedCursor = (rawNextCursor as String?)?.trim();
    final effectiveCursor =
        (normalizedCursor != null && normalizedCursor.isNotEmpty)
        ? normalizedCursor
        : null;
    final hasMore = rawHasMore is bool ? rawHasMore : effectiveCursor != null;

    return MutualFriendsPage(
      items: rawItems.map(MutualFriend.fromJson).toList(),
      totalCount: rawTotalCount,
      hidden: rawHidden,
      nextCursor: effectiveCursor,
      hasMore: hasMore,
    );
  }
}
