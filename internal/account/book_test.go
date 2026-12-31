package account

import (
	"context"
	"encoding/json"
	"testing"
)

func names(t *testing.T, s *Store) (all []string, selected string) {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		all = append(all, e.Kind+":"+e.Name)
		if e.Selected {
			selected = e.Name
		}
	}
	return all, selected
}

func TestOfflineNames(t *testing.T) {
	s, _ := newStore(t)
	for _, bad := range []string{"", "ab", "has space", "x;--demo", "seventeen_letters"} {
		if s.AddOffline(bad) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if err := s.AddOffline("Steve"); err != nil {
		t.Fatal(err)
	}
	if s.AddOffline("sTeVe") == nil {
		t.Fatal("the same name twice")
	}
	if s.Owns() {
		t.Fatal("a name alone is not ownership")
	}
	if err := s.AddOffline("Alex2"); err != nil {
		t.Fatal(err)
	}
	if err := s.Use("offline:steve"); err != nil {
		t.Fatal(err)
	}
	if s.Use("offline:nobody") == nil {
		t.Fatal("used an account that is not there")
	}
	if all, selected := names(t, s); len(all) != 2 || selected != "Steve" {
		t.Fatal(all, selected)
	}
	if err := s.Remove("offline:steve"); err != nil {
		t.Fatal(err)
	}
	if _, selected := names(t, s); selected != "Alex2" {
		t.Fatal(selected)
	}
}

func TestMicrosoftAccountsAreKeptSideBySide(t *testing.T) {
	s, w := newStore(t)
	if err := s.AddOffline("Steve"); err != nil {
		t.Fatal(err)
	}
	if err := signIn(t, s); err != nil {
		t.Fatal(err)
	}
	w.Pages[mcProfile] = []byte(`{"id":"def","name":"Sam"}`)
	if err := signIn(t, s); err != nil {
		t.Fatal(err)
	}
	if all, selected := names(t, s); len(all) != 3 || selected != "Sam" || !s.Owns() {
		t.Fatal(all, selected)
	}
	if err := s.Use("ms:abc"); err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Fresh(context.Background())
	if err != nil || a.Name != "Alex" {
		t.Fatal(a.Name, err)
	}
	if err := s.Remove("ms:abc"); err != nil {
		t.Fatal(err)
	}
	// Renewed tokens never bring a removed account back.
	if err := s.save(a); err != nil {
		t.Fatal(err)
	}
	if all, _ := names(t, s); len(all) != 2 {
		t.Fatal(all)
	}
}

func TestOldSingleAccountIsKept(t *testing.T) {
	s, _ := newStore(t)
	data, _ := json.Marshal(Account{Refresh: "r", Name: "Old", UUID: "123"})
	if err := s.write(s.File, data); err != nil {
		t.Fatal(err)
	}
	if err := s.AddOffline("Steve"); err != nil {
		t.Fatal(err)
	}
	if all, _ := names(t, s); len(all) != 2 || all[0] != "microsoft:Old" {
		t.Fatal(all)
	}
}

func TestOfflineUUID(t *testing.T) {
	// What Java's UUID.nameUUIDFromBytes("OfflinePlayer:Notch") gives.
	if got := OfflineUUID("Notch"); got != "b50ad385829d3141a2167e7d7539ba7f" {
		t.Fatal(got)
	}
}
