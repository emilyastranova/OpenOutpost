// Package accounts keeps the people who sign in at this outpost, and who may
// change what. None of it leaves the outpost.
package accounts

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"openoutpost/internal/store"

	"golang.org/x/text/unicode/norm"
)

const (
	rounds       = 150000
	Short        = 12 * time.Hour       // a session on a shared computer
	Long         = 180 * 24 * time.Hour // on someone's own device
	maxPasskeys  = 10
	maxSessions  = 20
	maxAccounts  = 20000
	MaxHelpers   = 20
	MaxHidden    = 40
	codeLetters  = "abcdefghjkmnpqrstuvwxyz23456789"
	recoveryName = "recovery"
)

// ProofLasts is how long after signing in or confirming the settings stay open.
var ProofLasts = 10 * time.Minute

type Account struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Password  string    `json:"password"` // salted hash, or "" to sign in only with passkeys
	Recovery  string    `json:"recovery"` // salted hash
	Passkeys  []Passkey `json:"passkeys,omitempty"`
	Created   int64     `json:"created"`
	Seen      int64     `json:"seen,omitempty"` // the day of the last visit
	Suspended bool      `json:"suspended,omitempty"`
	Operator  bool      `json:"operator,omitempty"` // may switch to the operator view
	// Unconfirmed is set if they chose to read what unconfirmed outposts send.
	Unconfirmed bool     `json:"unconfirmed,omitempty"`
	Picture     string   `json:"picture,omitempty"` // changes with every new one
	Hidden      []string `json:"hidden,omitempty"`  // codes of outposts they do not want to hear from
	Profile
}

type session struct {
	Account string `json:"account"`
	Expires int64  `json:"expires"`
	Long    bool   `json:"long,omitempty"`
	Proved  int64  `json:"proved,omitempty"` // when they last showed who they are
	// Operating is until when this device shows the operator view.
	Operating int64 `json:"operating,omitempty"`
}

// Owner says who may change one thing.
type Owner struct {
	Account string   `json:"account,omitempty"`
	Code    string   `json:"code,omitempty"` // hash of a guest's code
	Helpers []string `json:"helpers,omitempty"`
	Open    bool     `json:"open,omitempty"` // anyone may
}

type people struct {
	Accounts map[string]*Account `json:"accounts"`
	Sessions map[string]session  `json:"sessions"` // by hash of the token
}

type Store struct {
	mu     sync.Mutex
	dir    string
	p      people
	owners map[string]Owner
	names  map[string]string // from Key of usernames and display names to IDs

	challenges map[string]challenge
	decoy      string
}

func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, p: people{map[string]*Account{}, map[string]session{}}, owners: map[string]Owner{}, challenges: map[string]challenge{}}
	for name, v := range map[string]any{"accounts.json": &s.p, "owners.json": &s.owners} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if os.IsNotExist(err) {
			continue
		}
		if err == nil {
			err = json.Unmarshal(b, v)
		}
		if err != nil {
			return nil, fmt.Errorf("%s is damaged. Restore it from a backup: %w", name, err)
		}
	}
	if s.p.Accounts == nil {
		s.p.Accounts = map[string]*Account{}
	}
	if s.p.Sessions == nil {
		s.p.Sessions = map[string]session{}
	}
	if s.owners == nil {
		s.owners = map[string]Owner{}
	}
	s.index()
	for _, a := range s.p.Accounts { // version 0.1 had one name for everything
		if a.Username != "" {
			continue
		}
		base := Suggest(a.Name)
		if base == "" {
			base = "member"
		}
		u := base
		for n := 2; s.names[Key(u)] != "" && s.names[Key(u)] != a.ID; n++ {
			u = base[:min(len(base), 26)] + strconv.Itoa(n)
		}
		a.Username = u
		s.index()
	}
	return s, nil
}

func (s *Store) index() {
	s.names = map[string]string{}
	for _, a := range s.p.Accounts {
		for _, n := range []string{a.Name, a.Username} {
			if k := Key(n); k != "" {
				s.names[k] = a.ID
			}
		}
	}
}

func (s *Store) savePeople() error {
	s.index()
	now := time.Now().Unix()
	for k, x := range s.p.Sessions {
		if x.Expires < now {
			delete(s.p.Sessions, k)
		}
	}
	return s.save("accounts.json", s.p)
}

func (s *Store) save(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return store.WriteFile(filepath.Join(s.dir, name), b, 0o600)
}

// --- Secrets --------------------------------------------------------------

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func code(groups int) string {
	b := make([]byte, 0, groups*6)
	for i := range groups * 5 {
		if i > 0 && i%5 == 0 {
			b = append(b, '-')
		}
		b = append(b, codeLetters[letter()])
	}
	return string(b)
}

func letter() int {
	var b [1]byte
	for { // without the bias of a plain remainder
		rand.Read(b[:])
		if n := int(b[0]); n < 256/len(codeLetters)*len(codeLetters) {
			return n % len(codeLetters)
		}
	}
}

func hash(secret string) string {
	salt := random(16)
	k, err := pbkdf2.Key(sha256.New, secret, []byte(salt), rounds, 32)
	if err != nil {
		panic(err) // only possible with invalid constants
	}
	return fmt.Sprintf("pbkdf2$%d$%s$%x", rounds, salt, k)
}

func matches(hashed, secret string) bool {
	f := strings.Split(hashed, "$")
	if len(f) != 4 || f[0] != "pbkdf2" {
		return false
	}
	n, err := strconv.Atoi(f[1])
	if err != nil {
		return false
	}
	k, err := pbkdf2.Key(sha256.New, secret, []byte(f[2]), n, 32)
	return err == nil && hmac.Equal([]byte(hex.EncodeToString(k)), []byte(f[3]))
}

func digest(purpose, s string) string {
	h := sha256.Sum256([]byte(purpose + "\x00" + s))
	return hex.EncodeToString(h[:])
}

func tidyCode(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }

// --- Names ----------------------------------------------------------------

// Key is how names are compared, so that "Ann Lee", "ann-lee" and full-width
// letters all count as the same name.
func Key(name string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToLower(norm.NFKC.String(name))) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func checkPassword(p, name string) error {
	switch {
	case utf8.RuneCountInString(p) < 8:
		return errors.New("use a password of at least 8 characters. A few random words are easy to remember")
	case len(p) > 500:
		return errors.New("that password is too long")
	case Key(p) == Key(name):
		return errors.New("choose a password that is not your username")
	}
	return nil
}

// byKey finds an account by username or display name. No two are alike.
func (s *Store) byKey(k string) *Account { return s.p.Accounts[s.names[k]] }

func (s *Store) copyOf(a *Account) *Account {
	if a == nil {
		return nil
	}
	c := *a
	c.Passkeys = slices.Clone(a.Passkeys)
	c.Contacts = slices.Clone(a.Contacts)
	c.Hidden = slices.Clone(a.Hidden)
	return &c
}

// ByName finds someone by username or display name.
func (s *Store) ByName(name string) *Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyOf(s.byKey(Key(name)))
}

func (s *Store) Get(id string) *Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyOf(s.p.Accounts[id])
}

// Author finds who wrote something as username at a time. A later account with
// the same username is someone else.
func (s *Store) Author(username string, at int64) *Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.byKey(Key(username))
	if username == "" || a == nil || a.Username != username || a.Created > at {
		return nil
	}
	return s.copyOf(a)
}

// List returns every account by username.
func (s *Store) List() []*Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	var l []*Account
	for _, a := range s.p.Accounts {
		l = append(l, s.copyOf(a))
	}
	slices.SortFunc(l, func(a, b *Account) int { return strings.Compare(a.Username, b.Username) })
	return l
}

// --- Signing up and in ----------------------------------------------------

// Create adds an account and returns its recovery code, which is not kept.
func (s *Store) Create(username, password string) (*Account, string, error) {
	if err := checkPassword(password, username); err != nil {
		return nil, "", err
	}
	return s.add(&Account{ID: newID(), Username: username, Password: hash(password)})
}

// CreateFor adds an account for someone who will choose how to sign in
// themselves, with the recovery code.
func (s *Store) CreateFor(username string) (*Account, string, error) {
	return s.add(&Account{ID: newID(), Username: username})
}

func newID() string { return "u" + random(8) }

// Free tidies a username and checks that nobody has it.
func (s *Store) Free(username string) (string, error) {
	name, err := tidyUsername(username)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return name, s.free(name)
}

func (s *Store) free(name string) error {
	if s.byKey(Key(name)) != nil {
		return errors.New("someone already uses that username, or one very like it")
	}
	if len(s.p.Accounts) >= maxAccounts {
		return errors.New("there is no room for more accounts")
	}
	return nil
}

func (s *Store) add(a *Account) (*Account, string, error) {
	name, err := tidyUsername(a.Username)
	if err != nil {
		return nil, "", err
	}
	rec := code(4)
	a.Username, a.Recovery, a.Created = name, hash(rec), time.Now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.free(name); err != nil {
		return nil, "", err
	}
	for _, k := range a.Passkeys {
		if s.known(k.ID) {
			return nil, "", errKnown
		}
	}
	s.p.Accounts[a.ID] = a
	if err := s.savePeople(); err != nil {
		delete(s.p.Accounts, a.ID)
		s.index()
		return nil, "", err
	}
	return s.copyOf(a), rec, nil
}

var (
	ErrSignIn    = errors.New("that username and password do not belong together. If you made the account with a passkey, use that")
	ErrRecovery  = errors.New("that username and recovery code do not belong together")
	ErrSuspended = errors.New("the operator has suspended this account")
	ErrGone      = errors.New("that account no longer exists")
)

// prove checks a secret. An unknown name takes as long as a known one.
func (s *Store) prove(name, secret, kind string) *Account {
	s.mu.Lock()
	if s.decoy == "" {
		s.decoy = hash("decoy")
	}
	decoy := s.decoy
	a, h := s.copyOf(s.byKey(Key(name))), decoy
	s.mu.Unlock()
	// Typing "Ann Lee" for ann-lee is fine, but a display name is no login.
	if a != nil && Key(a.Username) == Key(name) {
		h = a.Password
		if kind == recoveryName {
			h = a.Recovery
		}
	} else {
		a = nil
	}
	if h == "" { // no password
		a, h = nil, decoy
	}
	if !matches(h, secret) || a == nil {
		return nil
	}
	return a
}

func (s *Store) SignIn(name, password string) (*Account, error) {
	a := s.prove(name, password, "password")
	if a == nil {
		return nil, ErrSignIn
	}
	if a.Suspended {
		return nil, ErrSuspended
	}
	return a, nil
}

// Recover lets someone in with the recovery code, signs out every device and
// returns the next recovery code. It replaces the password, or removes it if
// the new one is empty.
func (s *Store) Recover(name, rec, password string) (*Account, string, error) {
	a := s.prove(name, tidyCode(rec), recoveryName)
	if a == nil {
		return nil, "", ErrRecovery
	}
	if a.Suspended {
		return nil, "", ErrSuspended
	}
	p := ""
	if password != "" {
		if err := checkPassword(password, a.Username); err != nil {
			return nil, "", err
		}
		p = hash(password)
	}
	next := code(4)
	r := hash(next)
	return a, next, s.change(a.ID, func(x *Account) error {
		if x.Recovery != a.Recovery { // used a moment ago
			return ErrRecovery
		}
		x.Password, x.Recovery = p, r
		s.signOut(a.ID, "")
		return nil
	})
}

// NewRecovery replaces the recovery code.
func (s *Store) NewRecovery(id string) (string, error) {
	next := code(4)
	h := hash(next)
	return next, s.change(id, func(x *Account) error { x.Recovery = h; return nil })
}

// SetPassword sets or changes a password, and signs out other devices. keep is
// the token in use.
func (s *Store) SetPassword(id, password, keep string) error {
	a := s.Get(id)
	if a == nil {
		return ErrGone
	}
	if err := checkPassword(password, a.Username); err != nil {
		return err
	}
	h := hash(password)
	return s.change(id, func(x *Account) error { x.Password = h; s.signOut(id, keep); return nil })
}

// DropPassword leaves only passkeys for signing in.
func (s *Store) DropPassword(id string) error {
	return s.change(id, func(x *Account) error {
		if len(x.Passkeys) == 0 {
			return errors.New("add a passkey first, or you could not sign in again")
		}
		x.Password = ""
		return nil
	})
}

// Prove notes that someone signed in has just shown who they are, and Proved
// reports whether that was a short while ago. Changing how to sign in needs
// it, so that a device left alone is not enough to take over an account.
func (s *Store) Prove(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := digest("session", token)
	if x, ok := s.p.Sessions[k]; ok {
		x.Proved = time.Now().Unix()
		s.p.Sessions[k] = x
		s.savePeople()
	}
}

func (s *Store) Proved(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.p.Sessions[digest("session", token)]
	return time.Since(time.Unix(x.Proved, 0)) < ProofLasts
}

// Matches checks the password of someone who is already signed in.
func (s *Store) Matches(id, password string) bool {
	a := s.Get(id)
	return a != nil && matches(a.Password, password)
}

func (s *Store) Suspend(id string, on bool) error {
	return s.change(id, func(x *Account) error {
		x.Suspended = on
		if on {
			s.signOut(id, "")
		}
		return nil
	})
}

// Delete removes an account. What it wrote stays, for the operator to look
// after.
func (s *Store) Delete(id string) error {
	return s.change(id, func(*Account) error {
		s.signOut(id, "")
		delete(s.p.Accounts, id)
		return nil
	})
}

func (s *Store) change(id string, f func(*Account) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.p.Accounts[id]
	if a == nil {
		return ErrGone
	}
	if err := f(a); err != nil {
		return err
	}
	return s.savePeople()
}

// --- Sessions -------------------------------------------------------------

// Start signs a device in and returns its token. Only a hash is stored.
func (s *Store) Start(id string, long bool) (string, error) {
	t := random(32)
	return t, s.change(id, func(a *Account) error {
		if a.Suspended {
			return ErrSuspended
		}
		d := Short
		if long {
			d = Long
		}
		var mine []string
		for k, x := range s.p.Sessions {
			if x.Account == id {
				mine = append(mine, k)
			}
		}
		if len(mine) >= maxSessions { // the ones that end first go
			slices.SortFunc(mine, func(a, b string) int { return int(s.p.Sessions[a].Expires - s.p.Sessions[b].Expires) })
			for _, k := range mine[:len(mine)-maxSessions+1] {
				delete(s.p.Sessions, k)
			}
		}
		s.p.Sessions[digest("session", t)] = session{Account: id, Expires: time.Now().Add(d).Unix(), Long: long, Proved: time.Now().Unix()}
		a.Seen = today()
		return nil
	})
}

func today() int64 { return time.Now().Unix() / 86400 * 86400 }

// Session finds who a token belongs to, or nil.
func (s *Store) Session(token string) *Account {
	if len(token) != 64 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := digest("session", token)
	x, ok := s.p.Sessions[k]
	a := s.p.Accounts[x.Account]
	if !ok || a == nil || a.Suspended || x.Expires < time.Now().Unix() {
		return nil
	}
	if a.Seen != today() { // once a day, to spare memory cards
		a.Seen = today()
		if x.Long {
			x.Expires = time.Now().Add(Long).Unix()
			s.p.Sessions[k] = x
		}
		s.savePeople()
	}
	return s.copyOf(a)
}

func (s *Store) End(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := digest("session", token)
	if _, ok := s.p.Sessions[k]; ok {
		delete(s.p.Sessions, k)
		s.savePeople()
	}
}

// SetOperator gives someone the operator role, or takes it away at once.
func (s *Store) SetOperator(id string, on bool) error {
	return s.change(id, func(a *Account) error {
		if on && a.Suspended {
			return ErrSuspended
		}
		a.Operator = on
		if !on {
			for k, x := range s.p.Sessions {
				if x.Account == id {
					x.Operating = 0
					s.p.Sessions[k] = x
				}
			}
		}
		return nil
	})
}

// Operate switches one device to the operator view and back. It ends by
// itself, so that a phone left lying around is not an operator for months.
func (s *Store) Operate(token string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := digest("session", token)
	x, ok := s.p.Sessions[k]
	a := s.p.Accounts[x.Account]
	if !ok || a == nil || a.Suspended || x.Expires < time.Now().Unix() || on && !a.Operator {
		return errors.New("this account is not an operator here")
	}
	x.Operating = 0
	if on {
		x.Operating = time.Now().Add(Short).Unix()
	}
	s.p.Sessions[k] = x
	return s.savePeople()
}

// Operating reports whether a device shows the operator view.
func (s *Store) Operating(token string) bool {
	if len(token) != 64 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.p.Sessions[digest("session", token)]
	a, now := s.p.Accounts[x.Account], time.Now().Unix()
	return ok && a != nil && a.Operator && !a.Suspended && x.Expires >= now && x.Operating > now
}

// SetHidden chooses which outposts someone does not want to hear from.
func (s *Store) SetHidden(id string, codes []string) error {
	return s.change(id, func(a *Account) error { a.Hidden = codes; return nil })
}

// Lasts reports whether a session outlives the browser window.
func (s *Store) Lasts(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p.Sessions[digest("session", token)].Long
}

func (s *Store) SetUnconfirmed(id string, on bool) error {
	return s.change(id, func(a *Account) error { a.Unconfirmed = on; return nil })
}

// EndOthers signs out every device except the one with this token.
func (s *Store) EndOthers(id, keep string) error {
	return s.change(id, func(*Account) error { s.signOut(id, keep); return nil })
}

func (s *Store) signOut(id, keep string) {
	k := digest("session", keep)
	for t, x := range s.p.Sessions {
		if x.Account == id && t != k {
			delete(s.p.Sessions, t)
		}
	}
}

// Devices counts where an account is signed in.
func (s *Store) Devices(id string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.p.Sessions {
		if x.Account == id && x.Expires > time.Now().Unix() {
			n++
		}
	}
	return
}

// --- Who may change what --------------------------------------------------

// Rights of someone over a thing.
const (
	None   = ""
	Anyone = "open"
	ByCode = "code"
	Helper = "helper"
	Own    = "owner"
)

// Right says what lets a visitor change a thing. a and code may be empty.
func (s *Store) Right(thing string, a *Account, secret string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.owners[thing]
	switch {
	case a != nil && o.Account == a.ID:
		return Own
	case o.Code != "" && secret != "" && hmac.Equal([]byte(o.Code), []byte(digest("thing "+thing, tidyCode(secret)))):
		return ByCode
	case a != nil && slices.Contains(o.Helpers, a.ID):
		return Helper
	case o.Open:
		return Anyone
	}
	return None
}

// ByCode finds what a guest's code belongs to, or "".
func (s *Store) ByCode(secret string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	secret = tidyCode(secret)
	for thing, o := range s.owners {
		if o.Code != "" && hmac.Equal([]byte(o.Code), []byte(digest("thing "+thing, secret))) {
			return thing
		}
	}
	return ""
}

func (s *Store) Owner(thing string) Owner {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.owners[thing]
	o.Helpers = slices.Clone(o.Helpers)
	return o
}

// Owned lists the things that belong to an account.
func (s *Store) Owned(id string) (out []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for t, o := range s.owners {
		if o.Account == id {
			out = append(out, t)
		}
	}
	return
}

// Claim records who added a thing. A guest gets a code for changing it later.
func (s *Store) Claim(thing string, a *Account) (secret string, err error) {
	o := Owner{}
	if a != nil {
		o.Account = a.ID
	} else {
		secret = code(2)
		o.Code = digest("thing "+thing, secret)
	}
	return secret, s.SetOwner(thing, func(x *Owner) { *x = o })
}

func (s *Store) SetOwner(thing string, f func(*Owner)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.owners[thing]
	o.Helpers = slices.Clone(o.Helpers)
	f(&o)
	if o.Account == "" && o.Code == "" && len(o.Helpers) == 0 && !o.Open {
		delete(s.owners, thing)
	} else {
		s.owners[thing] = o
	}
	return s.save("owners.json", s.owners)
}

// Helpers turns typed names into accounts.
func (s *Store) Helpers(names string) ([]string, error) {
	var ids []string
	for _, n := range strings.FieldsFunc(names, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if n = strings.TrimSpace(n); n == "" {
			continue
		}
		a := s.ByName(n)
		if a == nil {
			return nil, fmt.Errorf("nobody here has an account named “%s”", n)
		}
		if !slices.Contains(ids, a.ID) {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) > MaxHelpers {
		return nil, fmt.Errorf("add up to %d helpers", MaxHelpers)
	}
	return ids, nil
}

// Usernames turns accounts back into usernames. Deleted ones are left out.
func (s *Store) Usernames(ids []string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, id := range ids {
		if a := s.p.Accounts[id]; a != nil {
			out = append(out, a.Username)
		}
	}
	return strings.Join(out, ", ")
}
