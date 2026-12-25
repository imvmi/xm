package web

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func restartedAuth(t *testing.T, a *App) *auth {
	t.Helper()
	next, err := newAuth(a.store, false)
	if err != nil {
		t.Fatal(err)
	}
	next.loadSessions(a.Config().DataDir)
	return next
}

func sessionValid(a *auth, b *browserClient) bool {
	r := httptest.NewRequest("GET", "/api/session", nil)
	r.AddCookie(b.cookie)
	_, ok := a.session(r)
	return ok
}

func TestSessionsSurviveRestart(t *testing.T) {
	a := testApp(t)
	first, second := login(t, a), login(t, a)
	path := filepath.Join(a.Config().DataDir, sessionFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), first.cookie.Value) || strings.Contains(string(raw), second.cookie.Value) {
		t.Fatal("login token stored in clear text")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("session file is not private", info, err)
	}
	if next := restartedAuth(t, a); !sessionValid(next, first) || !sessionValid(next, second) {
		t.Fatal("restart ended a session")
	}

	ok(t, first.request("POST", "/api/logout", nil, "http://localhost", true), 200)
	if next := restartedAuth(t, a); sessionValid(next, first) || !sessionValid(next, second) {
		t.Fatal("restart revived a signed-out session or lost another one")
	}

	// A changed administrator password ends every saved session.
	next, err := newAuth(a.store, false)
	if err != nil {
		t.Fatal(err)
	}
	next.record.Hash = append([]byte{next.record.Hash[0] ^ 1}, next.record.Hash[1:]...)
	next.loadSessions(a.Config().DataDir)
	if sessionValid(next, second) {
		t.Fatal("session survived a password change")
	}

	// Expired and damaged files only mean signing in again.
	a.auth.mu.Lock()
	for key, s := range a.auth.sessions {
		s.Expires = time.Now().Add(-time.Second)
		a.auth.sessions[key] = s
	}
	a.auth.mu.Unlock()
	third := login(t, a)
	if next := restartedAuth(t, a); sessionValid(next, second) || !sessionValid(next, third) || len(next.sessions) != 1 {
		t.Fatal("expired session was saved")
	}
	if err = os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if next := restartedAuth(t, a); sessionValid(next, third) {
		t.Fatal("damaged file accepted")
	}
}

func TestSessionLimitEndsTheEarliestExpiring(t *testing.T) {
	a := testApp(t)
	keep := login(t, a)
	a.auth.mu.Lock()
	for i := range maxSessions - 1 {
		a.auth.sessions[[32]byte{byte(i), 1}] = session{CSRF: "x", Expires: time.Now().Add(time.Duration(i+1) * time.Minute)}
	}
	a.auth.mu.Unlock()
	fresh := login(t, a)
	a.auth.mu.Lock()
	_, earliest := a.auth.sessions[[32]byte{0, 1}]
	count := len(a.auth.sessions)
	a.auth.mu.Unlock()
	if earliest || count != maxSessions || !sessionValid(a.auth, keep) || !sessionValid(a.auth, fresh) {
		t.Fatal("wrong session ended at the limit", earliest, count)
	}
}
