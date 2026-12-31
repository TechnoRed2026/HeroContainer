package account

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herocontainer/internal/fakeweb"
)

const id = "12345678-abcd-1234-abcd-1234567890ab"

func newStore(t *testing.T) (*Store, *fakeweb.Web) {
	t.Helper()
	w := fakeweb.New()
	turn := func(b []byte) ([]byte, error) { // stands in for Windows' encryption
		b = bytes.Clone(b)
		for i := range b {
			b[i] ^= 0x55
		}
		return b, nil
	}
	polls := 0
	w.Pages[msDevice] = []byte(`{"device_code":"dev","user_code":"ABCD-1234","verification_uri":"https://www.microsoft.com/link","interval":5,"expires_in":900}`)
	w.Answer[msToken] = func(_ *http.Request, body []byte) (int, any) {
		if polls++; polls == 1 {
			return 400, fakeweb.M{"error": "authorization_pending"}
		}
		return 200, fakeweb.M{"access_token": "ms", "refresh_token": "SECRET-REFRESH"}
	}
	w.Pages[xblURL] = []byte(`{"Token":"xbl"}`)
	w.Pages[xstsURL] = []byte(`{"Token":"xsts","DisplayClaims":{"xui":[{"uhs":"hash"}]}}`)
	w.Answer[mcLogin] = func(_ *http.Request, body []byte) (int, any) {
		if !strings.Contains(string(body), "XBL3.0 x=hash;xsts") {
			return 400, nil
		}
		return 200, fakeweb.M{"access_token": "SECRET-TOKEN", "expires_in": 86400}
	}
	w.Pages[mcProfile] = []byte(`{"id":"abc","name":"Alex"}`)
	return &Store{File: filepath.Join(t.TempDir(), "account", "account.bin"), Web: w.Client(), Protect: turn, Open: turn,
		Sleep: func(context.Context, time.Duration) error { return nil }}, w
}

func signIn(t *testing.T, s *Store) error {
	t.Helper()
	c, err := s.Begin(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if c.User != "ABCD-1234" {
		t.Fatal(c)
	}
	_, err = s.Finish(context.Background(), id, c)
	return err
}

func TestSignIn(t *testing.T) {
	s, w := newStore(t)
	if err := signIn(t, s); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(s.File)
	if len(data) == 0 || bytes.Contains(data, []byte("SECRET")) {
		t.Fatal("the sign-in is not protected on disk")
	}
	a, offline, err := s.Fresh(context.Background())
	if err != nil || offline || a.Name != "Alex" || a.Token != "SECRET-TOKEN" {
		t.Fatal(a.Name, offline, err)
	}

	// An old token is renewed, and without internet the last one is used.
	a.Expires = time.Now()
	if err := s.save(a); err != nil {
		t.Fatal(err)
	}
	w.Down = true
	if a, offline, err = s.Fresh(context.Background()); err != nil || !offline || a.Name != "Alex" {
		t.Fatal(offline, err)
	}
	w.Down = false
	if a, offline, err = s.Fresh(context.Background()); err != nil || offline || time.Until(a.Expires) < time.Hour {
		t.Fatal(offline, err)
	}
	if err := s.SignOut(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err != ErrSignedOut {
		t.Fatal(err)
	}
}

func TestRefusals(t *testing.T) {
	for what, c := range map[string]struct {
		address, body, want string
		code                int
	}{
		"not approved": {mcLogin, "", "Mojang has to approve", 403},
		"child":        {xstsURL, `{"XErr":2148916238}`, "child account", 401},
		"no game":      {mcProfile, "", "does not own", 404},
	} {
		s, w := newStore(t)
		delete(w.Pages, c.address)
		w.Answer[c.address] = func(*http.Request, []byte) (int, any) {
			if c.body == "" {
				return c.code, nil
			}
			return c.code, fakeweb.M{"XErr": 2148916238}
		}
		if err := signIn(t, s); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", what, err)
		}
		if _, err := os.Stat(s.File); err == nil {
			t.Errorf("%s: something was saved", what)
		}
	}
	s, w := newStore(t)
	w.Pages[msDevice] = []byte(`{"user_code":"A","verification_uri":"https://microsoft.com.evil.example/link"}`)
	if _, err := s.Begin(context.Background(), id); err == nil {
		t.Error("a wrong sign-in page was accepted")
	}
	if _, err := s.Begin(context.Background(), "nonsense"); err == nil {
		t.Error("a wrong application ID was accepted")
	}
}

func TestConfirmOwner(t *testing.T) {
	s, w := newStore(t)
	if _, err := s.Owner(); err != ErrNoOwner {
		t.Fatal(err)
	}
	o, err := s.Confirm(context.Background(), "SECRET-SESSION")
	if err != nil || o.Name != "Alex" {
		t.Fatal(o, err)
	}
	if o, err = s.Owner(); err != nil || o.UUID != "abc" {
		t.Fatal(o, err)
	}
	data, _ := os.ReadFile(s.ownerFile())
	plain, _ := s.Open(data)
	if bytes.Contains(data, []byte("Alex")) || bytes.Contains(plain, []byte("SECRET")) {
		t.Fatal("stored in the open, or with the session")
	}
	if err := s.SignOut(); err != nil {
		t.Fatal(err)
	}
	delete(w.Pages, mcProfile)
	if _, err := s.Confirm(context.Background(), "x"); err == nil {
		t.Fatal("confirmed an account without the game")
	}
	if _, err := s.Owner(); err != ErrNoOwner {
		t.Fatal(err)
	}
}
