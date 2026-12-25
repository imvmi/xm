package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"xm/internal/archive"
)

const (
	sessionFile = "sessions.json"
	maxSessions = 100
)

// savedSessions keeps administrators signed in across restarts. It lives in the
// data directory rather than the database, so signing in or out during a
// database migration neither writes to the frozen source nor revives sessions
// from the copy. Only token hashes are stored: the file cannot be used to sign in.
type savedSessions struct {
	Admin    string         `json:"admin"`
	Sessions []savedSession `json:"sessions"`
}
type savedSession struct {
	Token   string    `json:"token_sha256"`
	CSRF    string    `json:"csrf"`
	Expires time.Time `json:"expires"`
}

// adminFingerprint ends saved sessions when the username or password changes.
func (a *auth) adminFingerprint() string {
	h := sha256.New()
	h.Write([]byte(a.record.Username + "\x00"))
	h.Write(a.record.Salt)
	h.Write(a.record.Hash)
	return hex.EncodeToString(h.Sum(nil))
}

// loadSessions never fails startup: without a usable file, everyone signs in again.
func (a *auth) loadSessions(dir string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.file = filepath.Join(dir, sessionFile)
	raw, err := os.ReadFile(a.file)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var saved savedSessions
	if err == nil {
		err = json.Unmarshal(raw, &saved)
	}
	if err != nil {
		log.Print("无法读取已保存的登录会话，请重新登录")
		return
	}
	if saved.Admin != a.adminFingerprint() {
		return
	}
	now := time.Now()
	for _, item := range saved.Sessions {
		token, err := hex.DecodeString(item.Token)
		if err != nil || len(token) != sha256.Size || item.CSRF == "" || !now.Before(item.Expires) || len(a.sessions) >= maxSessions {
			continue
		}
		a.sessions[[sha256.Size]byte(token)] = session{CSRF: item.CSRF, Expires: item.Expires}
	}
}

// saveSessions runs with a.mu held. A failed save only affects the next restart,
// so the current sign-in or sign-out still succeeds.
func (a *auth) saveSessions() {
	if a.file == "" {
		return
	}
	saved := savedSessions{Admin: a.adminFingerprint(), Sessions: []savedSession{}}
	now := time.Now()
	for token, s := range a.sessions {
		if now.Before(s.Expires) {
			saved.Sessions = append(saved.Sessions, savedSession{Token: hex.EncodeToString(token[:]), CSRF: s.CSRF, Expires: s.Expires})
		}
	}
	raw, err := json.Marshal(saved)
	if err == nil {
		err = archive.AtomicWrite(a.file, raw)
	}
	if err != nil {
		log.Print("无法保存登录会话，重启后的登录状态可能不准确，请检查数据目录权限")
	}
}
