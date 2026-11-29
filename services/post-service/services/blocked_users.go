package services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type BlockedUsersProvider interface {
	BlockedWith(ctx context.Context, userID string, candidateIDs []string) ([]string, error)
}

type blockedCandidatesProvider interface {
	GetBlockedCandidateIDs(ctx context.Context, userID string, candidateIDs []string) ([]string, error)
}

type SocialBlockedUsers struct {
	social blockedCandidatesProvider
	mu     sync.Mutex
	cache  map[string]blockedCacheEntry
}

const blockedUsersCacheTTL = 60 * time.Second

type blockedCacheEntry struct {
	ids     []string
	expires time.Time
}

func NewSocialBlockedUsers(social blockedCandidatesProvider) *SocialBlockedUsers {
	return &SocialBlockedUsers{social: social, cache: make(map[string]blockedCacheEntry)}
}

func (s *SocialBlockedUsers) BlockedWith(ctx context.Context, userID string, candidateIDs []string) ([]string, error) {
	if userID == "" || s == nil || s.social == nil {
		return nil, errors.New("blocked users provider is not configured")
	}
	candidateIDs = uniqueBlockedUserIDs(candidateIDs)
	if len(candidateIDs) == 0 {
		s.mu.Lock()
		if cached, ok := s.cache[userID]; ok && time.Now().Before(cached.expires) {
			ids := append([]string(nil), cached.ids...)
			s.mu.Unlock()
			return ids, nil
		}
		s.mu.Unlock()
		blocked, err := s.social.GetBlockedCandidateIDs(ctx, userID, nil)
		if err != nil {
			return nil, fmt.Errorf("get blocked candidates from social-service: %w", err)
		}
		blocked = uniqueBlockedUserIDs(blocked)
		s.mu.Lock()
		s.cache[userID] = blockedCacheEntry{ids: append([]string(nil), blocked...), expires: time.Now().Add(blockedUsersCacheTTL)}
		s.mu.Unlock()
		return blocked, nil
	}

	blocked, err := s.social.GetBlockedCandidateIDs(ctx, userID, candidateIDs)
	if err != nil {
		return nil, fmt.Errorf("get blocked candidates from social-service: %w", err)
	}
	if blocked == nil {
		blocked = []string{}
	}
	return blocked, nil
}

// BlockedWithFresh bypasses the listing cache for authorization decisions that
// must reflect the latest block state.
func (s *SocialBlockedUsers) BlockedWithFresh(ctx context.Context, userID string) ([]string, error) {
	if userID == "" || s == nil || s.social == nil {
		return nil, errors.New("blocked users provider is not configured")
	}
	blocked, err := s.social.GetBlockedCandidateIDs(ctx, userID, nil)
	if err != nil {
		return nil, fmt.Errorf("get fresh blocked candidates from social-service: %w", err)
	}
	return uniqueBlockedUserIDs(blocked), nil
}

func uniqueBlockedUserIDs(userIDs []string) []string {
	unique := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if userID == "" {
			continue
		}
		if _, exists := seen[userID]; exists {
			continue
		}
		seen[userID] = struct{}{}
		unique = append(unique, userID)
	}
	return unique
}

func blockedUserSet(userIDs []string) map[string]struct{} {
	set := make(map[string]struct{}, len(userIDs))
	for _, userID := range userIDs {
		set[userID] = struct{}{}
	}
	return set
}
