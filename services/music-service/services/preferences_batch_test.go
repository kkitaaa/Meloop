package services

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

type batchTestStore struct {
	calls [][]string
	data  map[string]UserPreferences
	err   error
}

func (s *batchTestStore) GetBatch(_ context.Context, ids []string) (map[string]UserPreferences, error) {
	s.calls = append(s.calls, append([]string(nil), ids...))
	return s.data, s.err
}

type batchTestCache struct {
	data     map[string]UserPreferences
	versions map[string]string
	err      error
	writes   map[string]UserPreferences
}

func (c *batchTestCache) GetBatch(context.Context, []string) (map[string]UserPreferences, map[string]string, error) {
	copyData := make(map[string]UserPreferences, len(c.data))
	for id, data := range c.data {
		copyData[id] = data
	}
	return copyData, c.versions, c.err
}

func (c *batchTestCache) SetIfUnchanged(_ context.Context, id, version string, data UserPreferences) error {
	if version == c.versions[id] {
		c.writes[id] = data
		c.data[id] = data
	}
	return nil
}

func TestPreferencesBatchLimitsAndValidation(t *testing.T) {
	store := &batchTestStore{}
	service := NewPreferencesBatchService(store, nil)
	twoHundred := make([]string, 200)
	for i := range twoHundred {
		twoHundred[i] = fmt.Sprintf("u%d", i)
	}
	for _, tc := range []struct {
		name  string
		ids   []string
		types []string
		err   error
	}{
		{"missing ids", nil, nil, ErrInvalidBatch},
		{"empty ids", []string{}, nil, nil},
		{"one", []string{"u1"}, nil, nil},
		{"200", twoHundred, nil, nil},
		{"201", append(append([]string{}, twoHundred...), "extra"), nil, ErrTooManyUsers},
		{"invalid user", []string{" user "}, nil, ErrInvalidBatch},
		{"invalid type", []string{"u1"}, []string{"album"}, ErrInvalidBatch},
		{"empty with invalid type", []string{}, []string{"album"}, ErrInvalidBatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.Get(context.Background(), tc.ids, tc.types)
			if !errors.Is(err, tc.err) {
				t.Fatalf("got %v, want %v", err, tc.err)
			}
		})
	}
}

func TestPreferencesBatchCacheAndFiltering(t *testing.T) {
	all := UserPreferences{Songs: []string{"song"}, Artists: []string{"artist"}, Genres: []string{"rock"}}
	store := &batchTestStore{data: map[string]UserPreferences{"u2": all}}
	cache := &batchTestCache{
		data: map[string]UserPreferences{"u1": all}, versions: map[string]string{"u2": "1"},
		writes: map[string]UserPreferences{},
	}
	service := NewPreferencesBatchService(store, cache)
	got, err := service.Get(context.Background(), []string{"u1", "u2", "u2", "missing"}, []string{"genero"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.calls, [][]string{{"u2", "missing"}}) {
		t.Fatalf("database calls = %#v", store.calls)
	}
	if !reflect.DeepEqual(got["u2"], UserPreferences{Songs: []string{}, Artists: []string{}, Genres: []string{"rock"}}) ||
		!reflect.DeepEqual(got["missing"], emptyPreferences()) {
		t.Fatalf("unexpected filtered preferences: %#v", got)
	}
	if !reflect.DeepEqual(cache.writes["u2"], all) {
		t.Fatalf("cache must contain unfiltered preferences: %#v", cache.writes)
	}
	got, err = service.Get(context.Background(), []string{"u2"}, nil)
	if err != nil || !reflect.DeepEqual(got["u2"], all) || len(store.calls) != 1 {
		t.Fatalf("cached request = %#v, %v, database calls %d", got, err, len(store.calls))
	}
}

func TestPreferencesBatchCacheFailureFallsBack(t *testing.T) {
	store := &batchTestStore{data: map[string]UserPreferences{"u": emptyPreferences()}}
	cache := &batchTestCache{err: errors.New("redis unavailable"), data: map[string]UserPreferences{}, writes: map[string]UserPreferences{}}
	_, err := NewPreferencesBatchService(store, cache).Get(context.Background(), []string{"u"}, nil)
	if err != nil || len(store.calls) != 1 || len(cache.writes) != 0 {
		t.Fatalf("unexpected fallback: %v, calls=%d, writes=%d", err, len(store.calls), len(cache.writes))
	}
	store.err = errors.New("database unavailable")
	if _, err := NewPreferencesBatchService(store, nil).Get(context.Background(), []string{"u"}, nil); err == nil {
		t.Fatal("expected database error")
	}
}

type testAcknowledger struct {
	action string
}

func (a *testAcknowledger) Ack(uint64, bool) error { a.action = "ack"; return nil }
func (a *testAcknowledger) Nack(_ uint64, _ bool, requeue bool) error {
	if requeue {
		a.action = "requeue"
	}
	return nil
}
func (a *testAcknowledger) Reject(_ uint64, requeue bool) error {
	if !requeue {
		a.action = "reject"
	}
	return nil
}

func TestPreferenceEventAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name, body, action string
		failure            bool
	}{
		{"success", `{"event":"music.preferences.changed","user_id":"u"}`, "ack", false},
		{"redis failure", `{"event":"music.preferences.changed","user_id":"u"}`, "requeue", true},
		{"invalid", `{"user_id":"u"}`, "reject", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ack := &testAcknowledger{}
			called := false
			err := processPreferenceDelivery(context.Background(), amqp.Delivery{Acknowledger: ack, Body: []byte(tc.body)}, func(_ context.Context, id string) error {
				called = true
				if id != "u" {
					t.Fatalf("id = %q", id)
				}
				if tc.failure {
					return errors.New("redis unavailable")
				}
				return nil
			})
			if (err != nil) != tc.failure || ack.action != tc.action || called != (tc.action != "reject") {
				t.Fatalf("action=%q called=%v err=%v", ack.action, called, err)
			}
		})
	}
}

func TestPreferenceWorkersReportInvalidBroker(t *testing.T) {
	ctx := context.Background()
	const unavailable = "amqp://%"
	if err := publishPreferenceOutbox(ctx, nil, unavailable); err == nil {
		t.Fatal("expected publisher connection failure")
	}
	if err := consumePreferenceEvents(ctx, nil, unavailable); err == nil {
		t.Fatal("expected consumer connection failure")
	}
}
