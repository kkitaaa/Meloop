package services

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type blockedCandidatesFake struct {
	blocked   []string
	responses [][]string
	calls     int
	userID    string
	input     []string
	err       error
}

func (s *blockedCandidatesFake) GetBlockedCandidateIDs(_ context.Context, userID string, candidates []string) ([]string, error) {
	s.calls++
	s.userID = userID
	s.input = append([]string(nil), candidates...)
	if s.err != nil {
		return nil, s.err
	}
	if s.responses != nil {
		response := s.responses[s.calls-1]
		return response, nil
	}
	return s.blocked, nil
}

func TestBlockedWithQueriesOnlyRequestedCandidates(t *testing.T) {
	social := &blockedCandidatesFake{blocked: []string{"author-a"}}
	provider := NewSocialBlockedUsers(social)

	blocked, err := provider.BlockedWith(context.Background(), "viewer", []string{"author-a", "author-b", "author-a", ""})
	if err != nil {
		t.Fatalf("BlockedWith: %v", err)
	}
	if !reflect.DeepEqual(blocked, []string{"author-a"}) {
		t.Fatalf("blocked users = %v, want [author-a]", blocked)
	}
	if social.calls != 1 || social.userID != "viewer" ||
		!reflect.DeepEqual(social.input, []string{"author-a", "author-b"}) {
		t.Fatalf("social request calls=%d user=%q candidates=%v", social.calls, social.userID, social.input)
	}
}

func TestBlockedWithReadsCandidateStateWithoutCache(t *testing.T) {
	social := &blockedCandidatesFake{
		responses: [][]string{
			{},
			{"author"},
			{},
		},
	}
	provider := NewSocialBlockedUsers(social)

	for call, want := range [][]string{{}, {"author"}, {}} {
		blocked, err := provider.BlockedWith(context.Background(), "viewer", []string{"author"})
		if err != nil {
			t.Fatalf("BlockedWith call %d: %v", call+1, err)
		}
		if !reflect.DeepEqual(blocked, want) {
			t.Fatalf("BlockedWith call %d = %v, want %v", call+1, blocked, want)
		}
	}
	if social.calls != 3 {
		t.Fatalf("social calls = %d, want one fresh lookup per call", social.calls)
	}
}

func TestBlockedWithPropagatesSocialErrors(t *testing.T) {
	provider := NewSocialBlockedUsers(&blockedCandidatesFake{err: errors.New("social-service unavailable")})
	if _, err := provider.BlockedWith(context.Background(), "viewer", []string{"author"}); err == nil {
		t.Fatal("expected blocked-user lookup error")
	}
}

func TestBlockedWithLoadsAllBlockedUsersWhenCandidatesAreEmpty(t *testing.T) {
	social := &blockedCandidatesFake{blocked: []string{"blocked-author"}}
	provider := NewSocialBlockedUsers(social)

	blocked, err := provider.BlockedWith(context.Background(), "viewer", nil)
	if err != nil {
		t.Fatalf("BlockedWith without candidates: %v", err)
	}
	if !reflect.DeepEqual(blocked, []string{"blocked-author"}) || social.calls != 1 {
		t.Fatalf("blocked=%v, social calls=%d; want all blocked users and one request", blocked, social.calls)
	}
}

func TestEnsureCanInteractWithUserRejectsBidirectionalBlockCandidate(t *testing.T) {
	social := &blockedCandidatesFake{blocked: []string{"target"}}
	service := &PostService{blockedUsers: NewSocialBlockedUsers(social)}

	if err := service.EnsureCanInteractWithUser(context.Background(), "requester", "target"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("interaction error = %v, want ErrBlocked", err)
	}
	if social.userID != "requester" || !reflect.DeepEqual(social.input, []string{"target"}) {
		t.Fatalf("social request user=%q candidates=%v", social.userID, social.input)
	}
}
