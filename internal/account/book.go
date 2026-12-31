package account

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// The kinds of entries in the list of accounts.
const (
	Microsoft   = "microsoft" // signed in here
	Offline     = "offline"   // only a name
	OwnerPlayer = "owner"     // confirmed by a launch from Modrinth App
)

// Entry is one account as it is shown and played. It holds no login.
type Entry struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	UUID     string `json:"uuid"`
	Selected bool   `json:"selected"`
}

// book is what the account file holds.
type book struct {
	Selected  string    `json:"selected"`
	Microsoft []Account `json:"microsoft"`
	Offline   []string  `json:"offline"`
}

func microsoftID(a Account) string { return "ms:" + a.UUID }
func offlineID(name string) string { return "offline:" + strings.ToLower(name) }

func (s *Store) readBook() (book, error) {
	var b book
	data, err := os.ReadFile(s.File)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	if data, err = s.Open(data); err == nil {
		err = json.Unmarshal(data, &b)
		// Older versions kept one Microsoft account in this file.
		var one Account
		if err == nil && json.Unmarshal(data, &one) == nil && one.Refresh != "" {
			b.Microsoft, b.Selected = []Account{one}, microsoftID(one)
		}
	}
	if err != nil {
		return book{}, fmt.Errorf("the saved accounts cannot be read; forget them and add them again: %w", err)
	}
	return b, nil
}

// change reads the newest list, lets edit change it and saves it.
func (s *Store) change(edit func(*book) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.readBook()
	if err != nil {
		return err
	}
	if err := edit(&b); err != nil {
		return err
	}
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return s.write(s.File, data)
}

// List is every account, the one that plays marked as selected. Without a
// choice that still exists, the first one plays.
func (s *Store) List() ([]Entry, error) {
	b, err := s.readBook()
	if err != nil {
		return nil, err
	}
	var list []Entry
	for _, a := range b.Microsoft {
		list = append(list, Entry{ID: microsoftID(a), Kind: Microsoft, Name: a.Name, UUID: a.UUID})
	}
	o, err := s.Owner()
	if err == nil && !slices.ContainsFunc(b.Microsoft, func(a Account) bool { return a.UUID == o.UUID }) {
		list = append(list, Entry{ID: OwnerPlayer, Kind: OwnerPlayer, Name: o.Name, UUID: o.UUID})
	} else if err != nil && !errors.Is(err, ErrNoOwner) {
		return nil, err
	}
	for _, name := range b.Offline {
		list = append(list, Entry{ID: offlineID(name), Kind: Offline, Name: name, UUID: OfflineUUID(name)})
	}
	if len(list) > 0 {
		list[max(0, slices.IndexFunc(list, func(e Entry) bool { return e.ID == b.Selected }))].Selected = true
	}
	return list, nil
}

// Current is the account that plays, or ErrSignedOut.
func (s *Store) Current() (Entry, error) {
	list, err := s.List()
	if err != nil {
		return Entry{}, err
	}
	for _, e := range list {
		if e.Selected {
			return e, nil
		}
	}
	return Entry{}, ErrSignedOut
}

// Owns reports whether this user is known to own Minecraft. Offline names play
// the full game only then; before that they get the demo.
func (s *Store) Owns() bool {
	if _, err := s.Owner(); err == nil {
		return true
	}
	b, err := s.readBook()
	return err == nil && len(b.Microsoft) > 0
}

// Use selects the account that plays.
func (s *Store) Use(id string) error {
	list, err := s.List()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(e Entry) bool { return e.ID == id }) {
		return errors.New("there is no such account")
	}
	return s.change(func(b *book) error { b.Selected = id; return nil })
}

var playerName = regexp.MustCompile(`^[A-Za-z0-9_]{3,16}$`)

// AddOffline adds a name to play under and selects it.
func (s *Store) AddOffline(name string) error {
	if !playerName.MatchString(name) {
		return errors.New("a player name has 3 to 16 letters, digits or _")
	}
	return s.change(func(b *book) error {
		if slices.ContainsFunc(b.Offline, func(n string) bool { return strings.EqualFold(n, name) }) {
			return fmt.Errorf("%q is already in the list", name)
		}
		b.Offline = append(b.Offline, name)
		b.Selected = offlineID(name)
		return nil
	})
}

// Remove forgets one account.
func (s *Store) Remove(id string) error {
	if id == OwnerPlayer {
		err := os.Remove(s.ownerFile())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return s.change(func(b *book) error {
		b.Microsoft = slices.DeleteFunc(b.Microsoft, func(a Account) bool { return microsoftID(a) == id })
		b.Offline = slices.DeleteFunc(b.Offline, func(n string) bool { return offlineID(n) == id })
		return nil
	})
}

// OfflineUUID is the number Minecraft itself gives a name without an account
// (Java's nameUUIDFromBytes), so offline worlds and servers know the player.
func OfflineUUID(name string) string {
	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	sum[6] = sum[6]&0x0f | 0x30
	sum[8] = sum[8]&0x3f | 0x80
	return hex.EncodeToString(sum[:])
}
