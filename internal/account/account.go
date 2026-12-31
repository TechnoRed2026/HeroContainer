// Package account signs in to Minecraft with a Microsoft account. The password
// is only ever typed on Microsoft's own page.
package account

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"herocontainer/internal/download"
)

const (
	msDevice  = "https://login.microsoftonline.com/consumers/oauth2/v2.0/devicecode"
	msToken   = "https://login.microsoftonline.com/consumers/oauth2/v2.0/token"
	xblURL    = "https://user.auth.xboxlive.com/user/authenticate"
	xstsURL   = "https://xsts.auth.xboxlive.com/xsts/authorize"
	mcLogin   = "https://api.minecraftservices.com/authentication/login_with_xbox"
	mcProfile = "https://api.minecraftservices.com/minecraft/profile"
	scope     = "XboxLive.signin offline_access"
)

// Account is what is kept, encrypted, about the signed-in player.
type Account struct {
	ClientID string    `json:"client_id"`
	Refresh  string    `json:"refresh"`
	Token    string    `json:"token"`
	Expires  time.Time `json:"expires"`
	Name     string    `json:"name"`
	UUID     string    `json:"uuid"`
	XUID     string    `json:"xuid"`
}

// Store keeps the accounts in one file that only this Windows user can decrypt.
type Store struct {
	File    string
	Web     *download.Client
	Protect func([]byte) ([]byte, error)
	Open    func([]byte) ([]byte, error)
	Sleep   func(context.Context, time.Duration) error // for tests; nil waits

	mu sync.Mutex // one change to the file at a time
}

// ErrSignedOut means there is no account.
var ErrSignedOut = errors.New("you are not signed in")

// Load reads the Microsoft account that plays.
func (s *Store) Load() (Account, error) {
	current, err := s.Current()
	if err != nil {
		return Account{}, err
	}
	b, err := s.readBook()
	if err != nil {
		return Account{}, err
	}
	for _, a := range b.Microsoft {
		if microsoftID(a) == current.ID {
			return a, nil
		}
	}
	return Account{}, ErrSignedOut
}

// save keeps renewed tokens. An account that was removed meanwhile stays gone.
func (s *Store) save(a Account) error {
	return s.change(func(b *book) error {
		for i := range b.Microsoft {
			if b.Microsoft[i].UUID == a.UUID {
				b.Microsoft[i] = a
			}
		}
		return nil
	})
}

// add keeps a new sign-in and selects it.
func (s *Store) add(a Account) error {
	return s.change(func(b *book) error {
		b.Microsoft = slices.DeleteFunc(b.Microsoft, func(old Account) bool { return old.UUID == a.UUID })
		b.Microsoft = append(b.Microsoft, a)
		b.Selected = microsoftID(a)
		return nil
	})
}

// write encrypts data and replaces a file with it.
func (s *Store) write(file string, data []byte) error {
	data, err := s.Protect(data)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

// SignOut forgets every account and the confirmed owner.
func (s *Store) SignOut() error {
	var errs []error
	for _, file := range []string{s.File, s.ownerFile()} {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

var guid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// CheckClientID says whether text looks like an application ID.
func CheckClientID(id string) error {
	if !guid.MatchString(id) {
		return errors.New("that is not an application (client) ID; it looks like 12345678-abcd-1234-abcd-1234567890ab")
	}
	return nil
}

// Code is what the user types on Microsoft's page.
type Code struct {
	User     string `json:"user_code"`
	Page     string `json:"verification_uri"`
	device   string
	interval time.Duration
	until    time.Time
}

type msError struct {
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

func (s *Store) form(ctx context.Context, address string, v url.Values, out any) (msError, error) {
	err := s.Web.Send(ctx, http.MethodPost, address, http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, []byte(v.Encode()), out)
	var status *download.StatusError
	if errors.As(err, &status) {
		var e msError
		if json.Unmarshal(status.Body, &e) == nil && e.Error != "" {
			return e, err
		}
	}
	return msError{}, err
}

// Begin asks Microsoft for a sign-in code.
func (s *Store) Begin(ctx context.Context, clientID string) (Code, error) {
	if err := CheckClientID(clientID); err != nil {
		return Code{}, err
	}
	var r struct {
		Code
		Device   string `json:"device_code"`
		Interval int    `json:"interval"`
		Expires  int    `json:"expires_in"`
	}
	if e, err := s.form(ctx, msDevice, url.Values{"client_id": {clientID}, "scope": {scope}}, &r); err != nil {
		switch e.Error {
		case "unauthorized_client", "invalid_client":
			return Code{}, errors.New("Microsoft does not know this application ID, or it is not set up for personal accounts and public client flows")
		}
		return Code{}, fmt.Errorf("start the sign-in: %w", err)
	}
	c := r.Code
	u, err := url.Parse(c.Page)
	if err != nil || u.Scheme != "https" || !(u.Host == "microsoft.com" || strings.HasSuffix(u.Host, ".microsoft.com")) {
		return Code{}, errors.New("Microsoft sent an unexpected sign-in page")
	}
	c.device, c.interval = r.Device, time.Duration(max(r.Interval, 2))*time.Second
	c.until = time.Now().Add(time.Duration(r.Expires) * time.Second)
	return c, nil
}

type msTokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
}

func (s *Store) sleep(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// Finish waits until the user has entered the code, then signs in to Minecraft.
func (s *Store) Finish(ctx context.Context, clientID string, c Code) (Account, error) {
	for {
		if err := s.sleep(ctx, c.interval); err != nil {
			return Account{}, err
		}
		if time.Now().After(c.until) {
			return Account{}, errors.New("the code has expired; start again")
		}
		var t msTokens
		e, err := s.form(ctx, msToken, url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"},
			"client_id": {clientID}, "device_code": {c.device}}, &t)
		switch {
		case err == nil:
			a, err := s.minecraft(ctx, t)
			if err != nil {
				return Account{}, err
			}
			a.ClientID = clientID
			return a, s.add(a)
		case e.Error == "authorization_pending":
		case e.Error == "slow_down":
			c.interval += 5 * time.Second
		case e.Error == "authorization_declined":
			return Account{}, errors.New("the sign-in was declined")
		case e.Error == "expired_token":
			return Account{}, errors.New("the code has expired; start again")
		default:
			return Account{}, fmt.Errorf("sign in: %w", err)
		}
	}
}

func (s *Store) post(ctx context.Context, address string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return s.Web.Send(ctx, http.MethodPost, address,
		http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}}, b, out)
}

type xboxToken struct {
	Token  string `json:"Token"`
	Claims struct {
		XUI []struct {
			UHS string `json:"uhs"`
		} `json:"xui"`
	} `json:"DisplayClaims"`
}

func xstsError(err error) error {
	var status *download.StatusError
	if !errors.As(err, &status) {
		return err
	}
	var e struct {
		XErr int64 `json:"XErr"`
	}
	json.Unmarshal(status.Body, &e)
	switch e.XErr {
	case 2148916233:
		return errors.New("this Microsoft account has no Xbox profile yet; sign in once at minecraft.net and try again")
	case 2148916235:
		return errors.New("Xbox Live is not available in this account's country")
	case 2148916236, 2148916237:
		return errors.New("this account needs an age check on Xbox's site first")
	case 2148916238:
		return errors.New("this is a child account; an adult has to add it to a Microsoft family first")
	}
	return fmt.Errorf("sign in to Xbox: %w", err)
}

// minecraft trades Microsoft's token for one of Minecraft's.
func (s *Store) minecraft(ctx context.Context, t msTokens) (Account, error) {
	var xbl, xsts xboxToken
	err := s.post(ctx, xblURL, map[string]any{
		"Properties":   map[string]any{"AuthMethod": "RPS", "SiteName": "user.auth.xboxlive.com", "RpsTicket": "d=" + t.Access},
		"RelyingParty": "http://auth.xboxlive.com", "TokenType": "JWT"}, &xbl)
	if err != nil {
		return Account{}, fmt.Errorf("sign in to Xbox: %w", err)
	}
	err = s.post(ctx, xstsURL, map[string]any{
		"Properties":   map[string]any{"SandboxId": "RETAIL", "UserTokens": []string{xbl.Token}},
		"RelyingParty": "rp://api.minecraftservices.com/", "TokenType": "JWT"}, &xsts)
	if err != nil {
		return Account{}, xstsError(err)
	}
	if len(xsts.Claims.XUI) == 0 {
		return Account{}, errors.New("Xbox sent an incomplete answer")
	}
	var mc struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	err = s.post(ctx, mcLogin, map[string]any{"identityToken": "XBL3.0 x=" + xsts.Claims.XUI[0].UHS + ";" + xsts.Token}, &mc)
	var status *download.StatusError
	if errors.As(err, &status) && status.Code == http.StatusForbidden {
		return Account{}, errors.New("Minecraft does not accept this application ID yet. Mojang has to approve it first: https://aka.ms/mce-reviewappid")
	}
	if err != nil {
		return Account{}, fmt.Errorf("sign in to Minecraft: %w", err)
	}
	p, err := s.profile(ctx, mc.Token)
	if err != nil {
		return Account{}, err
	}
	return Account{Refresh: t.Refresh, Token: mc.Token, Name: p.Name, UUID: p.ID, XUID: xuid(mc.Token),
		Expires: time.Now().Add(time.Duration(mc.Expires) * time.Second)}, nil
}

type player struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// profile asks Minecraft who a token belongs to. Only an account that owns the
// game has a profile.
func (s *Store) profile(ctx context.Context, token string) (p player, err error) {
	err = s.Web.Send(ctx, http.MethodGet, mcProfile, http.Header{"Authorization": {"Bearer " + token}}, nil, &p)
	if download.IsNotFound(err) || (err == nil && (p.ID == "" || p.Name == "")) {
		return p, errors.New("this account does not own Minecraft Java Edition, or has no player name yet")
	}
	if err != nil {
		return p, fmt.Errorf("read your Minecraft profile: %w", err)
	}
	return p, nil
}

// Owner is a player who was confirmed to own Minecraft. It holds no login.
type Owner struct {
	Name    string    `json:"name"`
	UUID    string    `json:"uuid"`
	Checked time.Time `json:"checked"`
}

func (s *Store) ownerFile() string { return filepath.Join(filepath.Dir(s.File), "owner.bin") }

// ErrNoOwner means that nobody was confirmed yet.
var ErrNoOwner = errors.New("no owner of Minecraft was confirmed yet")

// Owner reads who was confirmed.
func (s *Store) Owner() (Owner, error) {
	data, err := os.ReadFile(s.ownerFile())
	if errors.Is(err, os.ErrNotExist) {
		return Owner{}, ErrNoOwner
	}
	if err != nil {
		return Owner{}, err
	}
	var o Owner
	if data, err = s.Open(data); err == nil {
		err = json.Unmarshal(data, &o)
	}
	if err != nil || o.Name == "" || o.UUID == "" {
		return Owner{}, ErrNoOwner // confirming again repairs it
	}
	return o, nil
}

// Confirm asks Minecraft whether the player of a session owns the game and
// remembers the name. The token is used for this one question and never kept.
func (s *Store) Confirm(ctx context.Context, token string) (Owner, error) {
	p, err := s.profile(ctx, token)
	if err != nil {
		return Owner{}, err
	}
	o := Owner{Name: p.Name, UUID: p.ID, Checked: time.Now()}
	data, err := json.Marshal(o)
	if err != nil {
		return Owner{}, err
	}
	return o, s.write(s.ownerFile(), data)
}

// xuid reads the Xbox user number from Minecraft's token, for the game to use.
func xuid(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var c struct {
		XUID string `json:"xuid"`
	}
	if json.Unmarshal(data, &c) != nil || strings.Trim(c.XUID, "0123456789") != "" {
		return ""
	}
	return c.XUID
}

// Fresh returns the account with a token that works for a while. Without
// internet it returns the last one, which is enough to play alone.
func (s *Store) Fresh(ctx context.Context) (a Account, offline bool, err error) {
	if a, err = s.Load(); err != nil {
		return a, false, err
	}
	if time.Until(a.Expires) > 6*time.Hour {
		return a, false, nil
	}
	var t msTokens
	e, err := s.form(ctx, msToken, url.Values{"grant_type": {"refresh_token"}, "client_id": {a.ClientID},
		"refresh_token": {a.Refresh}, "scope": {scope}}, &t)
	if e.Error == "invalid_grant" {
		return a, false, errors.New("your sign-in has ended; sign in again")
	}
	var next Account
	if err == nil {
		if t.Refresh == "" {
			t.Refresh = a.Refresh
		}
		next, err = s.minecraft(ctx, t)
	}
	if err != nil {
		if download.Offline(err) {
			return a, true, nil
		}
		return a, false, err
	}
	next.ClientID = a.ClientID
	return next, false, s.save(next)
}
