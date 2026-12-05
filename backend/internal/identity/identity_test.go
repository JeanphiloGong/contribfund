package identity

import (
	"testing"
	"time"
)

func TestOAuthStateConsumesMatchingStateOnce(t *testing.T) {
	now := time.Unix(100, 0)
	state, err := NewOAuthState("raw-state", "/projects/new", now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if state.Hash == "raw-state" {
		t.Fatal("state hash must not contain the raw state")
	}

	consumed, err := state.Consume("raw-state", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if consumed.ConsumedAt == nil || consumed.ReturnTo != "/projects/new" {
		t.Fatalf("consumed state = %#v", consumed)
	}
	if state.ConsumedAt != nil {
		t.Fatal("Consume must return a new state value")
	}
	if _, err := consumed.Consume("raw-state", now.Add(2*time.Second)); err != ErrStateConsumed {
		t.Fatalf("second consume error = %v, want %v", err, ErrStateConsumed)
	}
}

func TestNewOAuthStateRejectsInvalidInput(t *testing.T) {
	now := time.Unix(100, 0)
	cases := []struct {
		name     string
		rawState string
		returnTo string
		ttl      time.Duration
	}{
		{name: "empty state", rawState: "", returnTo: "/", ttl: time.Minute},
		{name: "external return path", rawState: "state", returnTo: "//example.com", ttl: time.Minute},
		{name: "non-positive ttl", rawState: "state", returnTo: "/", ttl: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewOAuthState(tc.rawState, tc.returnTo, now, tc.ttl); err != ErrInvalidState {
				t.Fatalf("error = %v, want %v", err, ErrInvalidState)
			}
		})
	}
}

func TestOAuthStateRejectsMismatchAndExpiry(t *testing.T) {
	now := time.Unix(100, 0)
	state, err := NewOAuthState("raw-state", "/", now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.Consume("wrong-state", now); err != ErrStateMismatch {
		t.Fatalf("mismatch error = %v, want %v", err, ErrStateMismatch)
	}
	if _, err := state.Consume("raw-state", now.Add(time.Second)); err != ErrStateExpired {
		t.Fatalf("expiry error = %v, want %v", err, ErrStateExpired)
	}
}

func TestUserKeepsInternalIDWhenLoginChanges(t *testing.T) {
	first, err := NewUser("user-1", "42", "jean")
	if err != nil {
		t.Fatal(err)
	}
	second, err := first.WithLogin("jean-new")
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != "user-1" || second.GiteaUserID != "42" || second.GiteaLogin != "jean-new" {
		t.Fatalf("user = %#v", second)
	}
	if first.GiteaLogin != "jean" {
		t.Fatalf("WithLogin mutated original user = %#v", first)
	}
}

func TestNewUserRejectsMissingIdentityFields(t *testing.T) {
	cases := []struct {
		name        string
		id          string
		giteaUserID string
		login       string
	}{
		{name: "missing internal id", giteaUserID: "42", login: "jean"},
		{name: "missing gitea id", id: "user-1", login: "jean"},
		{name: "missing login", id: "user-1", giteaUserID: "42"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewUser(tc.id, tc.giteaUserID, tc.login); err != ErrInvalidUser {
				t.Fatalf("error = %v, want %v", err, ErrInvalidUser)
			}
		})
	}
}
