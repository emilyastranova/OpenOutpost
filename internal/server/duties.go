package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/store"
)

// Looking after an outpost is split into roles, so that no one person has to
// do everything, or can. What people decide in a role is signed and listed for
// everyone to see. Someone whose post was hidden can ask for a second look,
// and a few decisions take two stewards.

type roleInfo struct {
	ID, Name, Does, Trust string
	Duty                  accounts.Duty
}

// Roles, in the order they are shown.
var Roles = []roleInfo{
	{"steward", "Steward", "Gives and takes away roles, looks after accounts and the outpost's name, and decides who may post. Only stewards can delete something for good.", "This gives them the last word on everything.", accounts.Steward},
	{"moderator", "Moderator", "Looks at reports. Can hide something, show it again, and pause someone's posting for up to a week.", "", accounts.Moderator},
	{"librarian", "Librarian", "Adds and removes files, archives and maps, and looks after pages, collections and places.", "", accounts.Librarian},
	{"announcer", "Announcer", "Publishes bulletins, pins posts and keeps the official contacts up to date.", "", accounts.Announcer},
	{"liaison", "Liaison", "Decides which outposts to trust, takes in waiting parcels, sets up links and confirms signing keys.", "", accounts.Liaison},
	{"technician", "Technician", "Looks after backups, the certificate, plugins and the app shelf.", "This needs nearly as much trust as a steward. Backups hold everything here, and plugins can run on the devices of visitors.", accounts.Technician},
}

func roleName(id string) string {
	for _, x := range Roles {
		if x.ID == id {
			return x.Name
		}
	}
	return ""
}

const operator = "Operator" // what someone with every role is called

func roleNames(d accounts.Duty) (out []string) {
	if d.All() {
		return []string{operator}
	}
	for _, x := range Roles {
		if d&x.Duty != 0 {
			out = append(out, x.Name)
		}
	}
	return
}

type heldRole struct {
	ID, Name string
	Until    int64
}

func heldRoles(a *accounts.Account) (out []heldRole) {
	d := a.Duty()
	for _, x := range Roles {
		if d&x.Duty != 0 {
			out = append(out, heldRole{x.ID, x.Name, a.Roles[x.ID]})
		}
	}
	if d.All() && !slices.ContainsFunc(out, func(x heldRole) bool { return x.Until != out[0].Until }) {
		return []heldRole{{"operator", operator, out[0].Until}}
	}
	return
}

// duty is the set of roles a visitor acts with right now. The operator
// password counts as all of them.
func (s *Server) duty(r *http.Request) accounts.Duty {
	if s.opt.Demo != 0 {
		return 0
	}
	if s.hasPassword(r) {
		return accounts.Every
	}
	return s.acc.OnDuty(s.token(r))
}

// duties also counts the roles of people who are in their normal view.
func (s *Server) duties(r *http.Request) accounts.Duty {
	if s.opt.Demo != 0 {
		return 0
	}
	return s.user(r).Duty() | s.duty(r)
}

// need guards a page that belongs to a role, or to one of several.
func (s *Server) need(d accounts.Duty, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case s.duty(r)&d != 0:
			next(w, r)
		case s.duties(r)&d != 0:
			s.message(w, r, http.StatusForbidden, "Switch to your duties", "You are in your normal view. Switch to On duty in the menu behind your picture to open this.")
		case s.duties(r) != 0:
			s.message(w, r, http.StatusForbidden, "Someone else looks after this", "Your role does not cover this. Who does what lists the people to ask.")
		default:
			s.message(w, r, http.StatusForbidden, "You need a role for this", "This is for people who look after the outpost. Sign in with an account that has the right role.")
		}
	}
}

const (
	mostLogged   = 2000
	mostPending  = 200
	pendingLasts = 30 * 24 * time.Hour
	longestPause = 7
)

// entry is one line in the public log. It says who did what and why, but not
// about whom or what, unless someone was given a role.
type entry struct {
	Time   int64  `json:"time"`
	Who    string `json:"who,omitempty"`  // an account, or "" for the operator password
	Name   string `json:"name,omitempty"` // their username at the time
	Role   string `json:"role,omitempty"` // the role they did it in
	What   string `json:"what"`
	Kind   string `json:"kind,omitempty"`
	Reason string `json:"reason,omitempty"`
	Note   string `json:"note,omitempty"`
	Person string `json:"person,omitempty"` // who got or lost a role
	Given  string `json:"given,omitempty"`  // which ones, with commas between them
	Until  int64  `json:"until,omitempty"`
	With   string `json:"with,omitempty"` // the steward who agreed
}

func (e entry) RoleName() string { return roleName(e.Role) }

// Gave is the set of roles that were given or taken.
func (e entry) Gave() (d accounts.Duty) {
	for id := range strings.SplitSeq(e.Given, ",") {
		d |= accounts.Role(id)
	}
	return
}
func (e entry) GivenNames() []string { return roleNames(e.Gave()) }
func (e entry) ReasonName() string {
	if e.Reason == "other" {
		return ""
	}
	return reasonName(e.Reason)
}

// decision is why something is hidden, and what came of a second look.
type decision struct {
	entry
	Asked  int64  `json:"asked,omitempty"` // when its writer asked for a second look
	Plea   string `json:"plea,omitempty"`
	Closed int64  `json:"closed,omitempty"` // when someone looked again and kept it hidden
	By     string `json:"by,omitempty"`     // who that was
}

// pending is something that a second steward has to agree to.
type pending struct {
	ID     string `json:"id"`
	What   string `json:"what"` // remove, give or take
	Target string `json:"target"`
	Who    string `json:"who"`
	Name   string `json:"name"`
	Time   int64  `json:"time"`
	Until  int64  `json:"until,omitempty"`
}

type dutyBook struct {
	mu      sync.Mutex
	file    string
	Log     []entry              `json:"log"` // oldest first
	Hidden  map[string]*decision `json:"hidden"`
	Pending []pending            `json:"pending,omitempty"`
}

func openDutyBook(dir string) (*dutyBook, error) {
	b := &dutyBook{file: filepath.Join(dir, "duties.json")}
	data, err := os.ReadFile(b.file)
	if err == nil {
		err = json.Unmarshal(data, b)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", b.file, err)
	}
	if b.Hidden == nil {
		b.Hidden = map[string]*decision{}
	}
	return b, nil
}

// change edits the book and saves it.
func (b *dutyBook) change(f func()) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	f()
	b.Log = b.Log[max(0, len(b.Log)-mostLogged):]
	old := time.Now().Add(-pendingLasts).Unix()
	b.Pending = slices.DeleteFunc(b.Pending, func(p pending) bool { return p.Time < old })
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return store.WriteFile(b.file, append(data, '\n'), 0o600)
}

func (b *dutyBook) decision(id string) (decision, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := b.Hidden[id]; d != nil {
		return *d, true
	}
	return decision{}, false
}

func (b *dutyBook) waiting() []pending {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.Pending)
}

// signed starts an entry with whoever is doing it, in the role it takes.
func (s *Server) signed(r *http.Request, role accounts.Duty, what string) entry {
	e := entry{Time: time.Now().Unix(), What: what}
	u := s.user(r)
	if u != nil {
		e.Who, e.Name = u.ID, u.Username
	}
	if u.Duty()&role != 0 { // otherwise it was the password that let them in
		e.Role = (u.Duty() & role).IDs()[0]
	}
	return e
}

func (s *Server) note(e entry) {
	warn("log of duties", s.book.change(func() { s.book.Log = append(s.book.Log, e) }))
}

// others reports whether anyone except these people holds one of the roles.
func (s *Server) others(d accounts.Duty, except ...string) bool {
	return slices.ContainsFunc(s.acc.Holders(d), func(a *accounts.Account) bool { return !slices.Contains(except, a.ID) })
}

// fair reports whether a visitor may decide about something these people wrote
// or decided. If nobody else could, they may.
func (s *Server) fair(r *http.Request, d accounts.Duty, involved ...string) bool {
	u := s.user(r)
	return u == nil || !slices.Contains(involved, u.ID) || !s.others(d, involved...)
}

var errOwnCase = errors.New("this is about something of yours, so someone else has to decide")

// alone reports whether a steward may do something without a second one.
func (s *Server) alone(r *http.Request) bool {
	if s.hasPassword(r) {
		return true
	}
	u := s.user(r)
	return u == nil || !s.others(accounts.Steward, u.ID)
}

// lastSteward reports whether nobody would be left to give out roles.
func (s *Server) lastSteward(id string) bool {
	a := s.acc.Get(id)
	if a == nil || !a.Lasting("steward") {
		return false
	}
	return !slices.ContainsFunc(s.acc.Holders(accounts.Steward), func(x *accounts.Account) bool { return x.ID != id && x.Lasting("steward") })
}

var errLastSteward = errors.New("there has to be a steward without an end date. Make someone else one first")

// --- Who does what --------------------------------------------------------

type roleView struct {
	roleInfo
	People []*accounts.Account
}

func (s *Server) roleViews() (out []roleView) {
	for _, x := range Roles {
		out = append(out, roleView{x, s.acc.Holders(x.Duty)})
	}
	return
}

// whoPage lists the roles, who has them and what they decided.
func (s *Server) whoPage(w http.ResponseWriter, r *http.Request) {
	s.book.mu.Lock()
	l := slices.Clone(s.book.Log)
	s.book.mu.Unlock()
	slices.Reverse(l)
	l, at := paged(l, intParam(r, "page", 1, 1e6), 50, "/who?page=")
	s.render(w, r, 200, "who", "Who does what", "", map[string]any{"Roles": s.roleViews(), "Log": l, "At": at})
}

// --- Hidden things and second looks ---------------------------------------

// writers lists who has a stake in something, as accounts.
func (s *Server) writers(it store.Item) []string {
	out := []string{}
	if o := s.acc.Owner(rootOf(it.Record)); o.Account != "" {
		out = append(out, o.Account)
	}
	if a := s.acc.Author(it.User, it.Time); it.From == nil && a != nil && !slices.Contains(out, a.ID) {
		out = append(out, a.ID)
	}
	return out
}

// wrote reports whether a visitor added something, with an account or a code.
func (s *Server) wrote(r *http.Request, it store.Item) bool {
	u := s.user(r)
	return u != nil && slices.Contains(s.writers(it), u.ID) || s.acc.Right(rootOf(it.Record), nil, s.guestCode(r)) == accounts.ByCode
}

// gone explains why something is not shown, if someone here hid it.
func (s *Server) gone(w http.ResponseWriter, r *http.Request, id string) {
	if _, ok := s.book.decision(id); ok {
		s.showDecision(w, r, http.StatusNotFound, id, "")
		return
	}
	for _, it := range s.db.All(func(i store.Item) bool { return i.Hidden && i.Replaces == id }) {
		if _, ok := s.book.decision(it.ID); ok {
			s.showDecision(w, r, http.StatusNotFound, it.ID, "")
			return
		}
	}
	s.notFound(w, r)
}

func (s *Server) showDecision(w http.ResponseWriter, r *http.Request, status int, id, problem string) {
	d, ok := s.book.decision(id)
	it, there := s.db.Raw(id)
	if !ok || !there {
		s.notFound(w, r)
		return
	}
	if !it.Hidden {
		http.Redirect(w, r, s.present(it).URL, http.StatusSeeOther)
		return
	}
	v := map[string]any{"D": d, "ID": id, "Kind": it.Kind, "Mine": s.wrote(r, it), "Error": problem, "Plea": d.Plea}
	if problem != "" {
		v["Plea"] = r.FormValue("plea")
	}
	s.render(w, r, status, "decision", "Not shown here", "", v)
}

func (s *Server) decisionPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it, ok := s.db.Raw(id)
	if r.Method != http.MethodPost {
		s.showDecision(w, r, 200, id, "")
		return
	}
	d, known := s.book.decision(id)
	if !ok || !known {
		s.notFound(w, r)
		return
	}
	if !s.limit.allow("report "+visitor(clientIP(r)), 5, 1) {
		s.message(w, r, http.StatusTooManyRequests, "Slow down a little", tooFast)
		return
	}
	plea := strings.TrimSpace(clip(r.FormValue("plea"), 500))
	switch {
	case !s.wrote(r, it):
		s.showDecision(w, r, http.StatusForbidden, id, "Only the person who wrote it can ask for a second look")
		return
	case d.Asked != 0:
		s.showDecision(w, r, http.StatusConflict, id, "You have asked for a second look already")
		return
	case plea == "":
		s.showDecision(w, r, 400, id, "Say why it should be shown")
		return
	}
	if err := s.book.change(func() {
		if x := s.book.Hidden[id]; x != nil {
			x.Asked, x.Plea = time.Now().Unix(), plea
		}
	}); err != nil {
		s.message(w, r, 500, "That did not work", full(err))
		return
	}
	http.Redirect(w, r, "/decision/"+id, http.StatusSeeOther)
}

type lookView struct {
	decision
	ID   string
	Item post
	Text string
	Fair bool
}

const judges = accounts.Moderator | accounts.Steward

// looks lists what people want a second look at, oldest first.
func (s *Server) looks(r *http.Request) (out []lookView) {
	s.book.mu.Lock()
	for id, d := range s.book.Hidden {
		if d.Asked != 0 && d.Closed == 0 {
			out = append(out, lookView{decision: *d, ID: id})
		}
	}
	s.book.mu.Unlock()
	out = slices.DeleteFunc(out, func(x lookView) bool { it, ok := s.db.Raw(x.ID); return !ok || !it.Hidden })
	for i := range out {
		x := &out[i]
		it, _ := s.db.Raw(x.ID)
		x.Item = s.present(it)
		x.Text, x.Fair = shorten(x.Item.Text(), 300), s.fair(r, judges, append(s.writers(it), x.Who)...)
	}
	slices.SortFunc(out, func(a, b lookView) int { return int(a.Asked - b.Asked) })
	return
}

// lookSave closes a second look. Showing the thing again goes through here too.
func (s *Server) lookSave(w http.ResponseWriter, r *http.Request) {
	id := r.FormValue("target")
	d, ok := s.book.decision(id)
	it, there := s.db.Raw(id)
	if !ok || !there || d.Asked == 0 || d.Closed != 0 {
		s.message(w, r, http.StatusConflict, "Nothing was changed", "Someone has decided about this already.")
		return
	}
	if !s.fair(r, judges, append(s.writers(it), d.Who)...) {
		s.message(w, r, http.StatusForbidden, "Nothing was changed", "Someone who was not involved has to take the second look.")
		return
	}
	e := s.signed(r, judges, "upheld")
	e.Kind = it.Kind
	if r.FormValue("do") == "show" {
		e.What = "overturned"
		if err := s.moderateItem(id, store.Unhide); err != nil {
			s.message(w, r, 400, "That did not work", err.Error())
			return
		}
	}
	err := s.book.change(func() {
		s.book.Log = append(s.book.Log, e)
		if e.What == "overturned" {
			delete(s.book.Hidden, id)
		} else if x := s.book.Hidden[id]; x != nil {
			x.Closed, x.By = e.Time, e.Name
		}
	})
	if err != nil {
		s.message(w, r, 500, "That did not work", full(err))
		return
	}
	http.Redirect(w, r, "/operator#looks", http.StatusSeeOther)
}

// --- What two stewards decide ---------------------------------------------

type pendingView struct {
	pending
	Title, URL, Person, Role string
	Mine                     bool
}

func (s *Server) pendingViews(r *http.Request) (out []pendingView) {
	u := s.user(r)
	for _, p := range s.book.waiting() {
		v := pendingView{pending: p, Mine: u != nil && u.ID == p.Who && !s.hasPassword(r)}
		if p.What == "remove" {
			it, ok := s.db.Get(p.Target)
			if !ok {
				continue
			}
			x := s.present(it)
			if v.Title, v.URL = x.Title, x.URL; v.Title == "" {
				v.Title = shorten(x.Text(), 80)
			}
		} else {
			a := s.acc.Get(p.Target)
			if a == nil {
				continue
			}
			v.Person = a.Username
		}
		out = append(out, v)
	}
	return
}

// propose asks the other stewards to agree to something.
func (s *Server) propose(r *http.Request, what, target string, until int64) error {
	u := s.user(r)
	if l := s.book.waiting(); len(l) >= mostPending {
		return errors.New("too much is waiting for a second steward already")
	} else if slices.ContainsFunc(l, func(p pending) bool { return p.What == what && p.Target == target }) {
		return errors.New("a steward has asked for this already. Another steward can agree to it under Duties")
	}
	return s.book.change(func() {
		s.book.Pending = append(s.book.Pending, pending{ID: randomHex(8), What: what, Target: target, Who: u.ID, Name: u.Username, Time: time.Now().Unix(), Until: until})
	})
}

// agree is where a second steward agrees, or anyone of them drops it.
func (s *Server) agree(w http.ResponseWriter, r *http.Request) {
	l := s.book.waiting()
	i := slices.IndexFunc(l, func(p pending) bool { return p.ID == r.FormValue("id") })
	if i < 0 {
		s.message(w, r, http.StatusConflict, "Nothing was changed", "Someone has decided about this already.")
		return
	}
	p, u := l[i], s.user(r)
	yes := r.FormValue("do") == "agree"
	if yes && !s.hasPassword(r) && (u == nil || u.ID == p.Who) {
		s.message(w, r, http.StatusForbidden, "Nothing was changed", "You asked for this, so another steward has to agree.")
		return
	}
	var err error
	if yes {
		if a := s.acc.Get(p.Who); a.Duty()&accounts.Steward == 0 {
			err = errors.New("whoever asked for this is no longer a steward")
		} else {
			e := s.signed(r, accounts.Steward, "remove")
			e.With = p.Name
			err = s.carryOut(e, p.What, p.Target, p.Until)
		}
	}
	if err != nil {
		s.message(w, r, 400, "That did not work", full(err))
		return
	}
	if err := s.book.change(func() {
		s.book.Pending = slices.DeleteFunc(s.book.Pending, func(x pending) bool { return x.ID == p.ID })
	}); err != nil {
		s.message(w, r, 500, "That did not work", full(err))
		return
	}
	http.Redirect(w, r, "/operator#agree", http.StatusSeeOther)
}

// carryOut does what one steward, or two together, decided.
func (s *Server) carryOut(e entry, what, target string, until int64) error {
	switch what {
	case "remove":
		it, ok := s.db.Raw(target)
		if !ok {
			return store.ErrNotFound
		}
		if err := s.moderateItem(target, store.Remove); err != nil {
			return err
		}
		e.What, e.Kind = "remove", it.Kind
		return s.book.change(func() {
			s.book.Log = append(s.book.Log, e)
			delete(s.book.Hidden, target)
		})
	case "give", "take":
		if what == "give" {
			return s.setRoles(e, target, map[string]int64{"steward": until}, nil)
		}
		return s.setRoles(e, target, nil, []string{"steward"})
	}
	return errors.New("unknown action")
}

// keepsSteward refuses a change after which nobody could give out roles. The
// operator password may do it all the same.
func (s *Server) keepsSteward(e entry, id string, give map[string]int64, take []string) error {
	until, on := give["steward"]
	if (on && until != 0 || slices.Contains(take, "steward")) && s.lastSteward(id) && e.Role != "" {
		return errLastSteward
	}
	return nil
}

func (s *Server) setRoles(e entry, id string, give map[string]int64, take []string) error {
	a := s.acc.Get(id)
	if a == nil {
		return accounts.ErrGone
	}
	if err := s.keepsSteward(e, id, give, take); err != nil {
		return err
	}
	if err := s.acc.SetRoles(id, give, take); err != nil {
		return err
	}
	e.Person = a.Username
	if len(take) > 0 {
		e.What, e.Given = "take", strings.Join(take, ",")
		s.note(e)
	}
	ends := map[int64][]string{} // those that end together are one entry
	for _, role := range accounts.RoleIDs {
		if until, ok := give[role]; ok {
			ends[until] = append(ends[until], role)
		}
	}
	for _, until := range slices.Sorted(maps.Keys(ends)) {
		e.What, e.Given, e.Until = "give", strings.Join(ends[until], ","), until
		s.note(e)
	}
	return nil
}

func lastDay(until int64) string {
	if until == 0 {
		return ""
	}
	return time.Unix(until, 0).Format(time.DateOnly)
}

func endOf(day string) (int64, error) {
	if day == "" {
		return 0, nil
	}
	t, err := time.ParseInLocation(time.DateOnly, day, time.Local)
	if err != nil {
		return 0, errors.New("write the last day as year, month and day, such as 2027-03-01")
	}
	until := t.AddDate(0, 0, 1).Unix() - 1
	if until < time.Now().Unix() {
		return 0, errors.New("that day has passed")
	}
	return until, nil
}

// rolesAsked reads which roles to give and take from the form. It says which
// ones were ticked before, so that only what someone changed is changed, even
// if another steward was faster.
func rolesAsked(r *http.Request, a *accounts.Account) (give map[string]int64, take []string, err error) {
	give = map[string]int64{}
	switch r.FormValue("do") {
	case "operator":
		for _, role := range accounts.RoleIDs {
			if !a.Lasting(role) {
				give[role] = 0
			}
		}
		return
	case "none":
		return give, a.Duty().IDs(), nil
	}
	was := map[string]string{}
	for _, x := range r.Form["was"] {
		role, day, _ := strings.Cut(x, "=")
		was[role] = day
	}
	ticked := r.Form["role"]
	if len(ticked)+len(was) == 0 {
		return nil, nil, errors.New("choose a role")
	}
	for _, role := range ticked {
		if accounts.Role(role) == 0 {
			return nil, nil, errors.New("choose a role")
		}
		day := strings.TrimSpace(r.FormValue("until-" + role))
		if old, ok := was[role]; ok && old == day {
			continue
		}
		if give[role], err = endOf(day); err != nil {
			return nil, nil, err
		}
	}
	for _, role := range accounts.RoleIDs {
		if _, ok := was[role]; ok && a.Duty()&accounts.Role(role) != 0 && !slices.Contains(ticked, role) {
			take = append(take, role)
		}
	}
	return
}

// rolesSave gives and takes roles. Another steward has to agree if it is about
// who else is one, unless there is none. The other roles do not wait for that.
func (s *Server) rolesSave(r *http.Request, a *accounts.Account) (waits bool, err error) {
	give, take, err := rolesAsked(r, a)
	if err != nil {
		return false, err
	}
	if a.Suspended && len(give) > 0 {
		return false, errors.New("that account is suspended")
	}
	e := s.signed(r, accounts.Steward, "")
	if err := s.keepsSteward(e, a.ID, give, take); err != nil {
		return false, err
	}
	u, what := s.user(r), ""
	until, on := give["steward"]
	if s.alone(r) {
		// nobody else could agree
	} else if on {
		what = "give"
		delete(give, "steward")
	} else if i := slices.Index(take, "steward"); i >= 0 && (u == nil || u.ID != a.ID) {
		what = "take"
		take = slices.Delete(take, i, i+1)
	}
	if len(give)+len(take) > 0 {
		if err := s.setRoles(e, a.ID, give, take); err != nil {
			return false, err
		}
	}
	if what == "" {
		return false, nil
	}
	if s.stewardWaits(a.ID) != "" && r.FormValue("do") != "roles" {
		return true, nil // it was asked for before
	}
	return true, s.propose(r, what, a.ID, until)
}

// stewardWaits tells if giving someone the steward role, or taking it, waits
// for another steward.
func (s *Server) stewardWaits(id string) string {
	for _, p := range s.book.waiting() {
		if p.Target == id && (p.What == "give" || p.What == "take") {
			return p.What
		}
	}
	return ""
}

type roleChoice struct {
	roleInfo
	Had, On  bool
	Was, Day string // the last day, as in the form
	Waits    string // "give" or "take", until another steward agrees
}

func (s *Server) rolesPage(w http.ResponseWriter, r *http.Request) {
	a := s.acc.ByName(r.PathValue("username"))
	if a == nil || a.Username != r.PathValue("username") {
		s.notFound(w, r)
		return
	}
	s.showRoles(w, r, 200, a, nil)
}

// showRoles is the page for choosing what someone may do. After a mistake it
// keeps what was ticked.
func (s *Server) showRoles(w http.ResponseWriter, r *http.Request, status int, a *accounts.Account, problem error) {
	var list []roleChoice
	waits := s.stewardWaits(a.ID)
	for _, x := range Roles {
		c := roleChoice{roleInfo: x, Had: a.Duty()&x.Duty != 0}
		if c.Had {
			c.Was = lastDay(a.Roles[x.ID])
		}
		c.On, c.Day = c.Had, c.Was
		if x.ID == "steward" {
			c.Waits = waits
		}
		if problem != nil && r.FormValue("do") == "roles" && c.Waits == "" {
			c.On, c.Day = slices.Contains(r.Form["role"], x.ID), r.FormValue("until-"+x.ID)
		}
		list = append(list, c)
	}
	d := map[string]any{"A": a, "List": list, "Now": heldRoles(a), "Operator": a.Duty().All() || waits == "give", "Alone": s.alone(r),
		"Saved": r.URL.Query().Get("saved") != "", "Asked": r.URL.Query().Get("saved") == "asked", "Today": time.Now().Format(time.DateOnly)}
	if problem != nil {
		d["Error"] = full(problem)
	}
	s.render(w, r, status, "roles", "Roles", "operator", d)
}

// --- Pausing --------------------------------------------------------------

func pausedError(a *accounts.Account) error {
	return errors.New("a moderator has paused your posting until " + time.Unix(a.Paused, 0).Format("2 January 15:04") + ". You can still read everything")
}

// personSave is what moderators can do about someone.
func (s *Server) personSave(w http.ResponseWriter, r *http.Request) {
	a := s.acc.ByName(r.PathValue("username"))
	if a == nil || a.Username != r.PathValue("username") {
		s.notFound(w, r)
		return
	}
	fail := func(text string) { s.message(w, r, http.StatusForbidden, "Nothing was changed", text) }
	if a.Duty() != 0 && !s.duty(r).Steward() {
		fail("They have a role here, so only a steward can do that.")
		return
	}
	if r.FormValue("do") == "unpause" && !s.fair(r, judges, a.ID) {
		fail(full(errOwnCase))
		return
	}
	e := s.signed(r, judges, r.FormValue("do"))
	var err error
	switch e.What {
	case "pause":
		days, _ := strconv.Atoi(r.FormValue("days"))
		e.Reason = r.FormValue("reason")
		if days < 1 || days > longestPause || reasonName(e.Reason) == "" {
			fail("Choose for how long, and why.")
			return
		}
		e.Until = time.Now().AddDate(0, 0, days).Unix()
		err = s.acc.Pause(a.ID, e.Until)
	case "unpause":
		err = s.acc.Pause(a.ID, 0)
	case "clear":
		if err = s.acc.SetProfile(a.ID, accounts.Profile{}); err == nil {
			s.dropFace(a.ID)
		}
	default:
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.message(w, r, 500, "That did not work", full(err))
		return
	}
	s.note(e)
	http.Redirect(w, r, "/people/"+a.Username, http.StatusSeeOther)
}

// dutyNews tells people about their own case, their roles and what waits for
// them.
func (s *Server) dutyNews(r *http.Request) (out []newsItem) {
	u := s.user(r)
	if u == nil {
		return
	}
	since := time.Now().AddDate(0, 0, -newsDays).Unix()
	add := func(key string, at int64, kind, title, text, to string) {
		if at >= since {
			out = append(out, newsItem{Key: key, Version: fmt.Sprintf("%x", at), Kind: kind, Title: title, Text: text, URL: to, Changed: at, Written: at})
		}
	}
	s.book.mu.Lock()
	hidden := map[string]decision{}
	for id, d := range s.book.Hidden {
		hidden[id] = *d
	}
	log := slices.Clone(s.book.Log)
	s.book.mu.Unlock()
	for id, d := range hidden {
		it, ok := s.db.Raw(id)
		if !ok || !it.Hidden || !slices.Contains(s.writers(it), u.ID) {
			continue
		}
		if d.Closed != 0 {
			add("d:"+id, d.Closed, "About your post", "Someone took a second look and kept it hidden", d.ReasonName(), "/decision/"+id)
		} else {
			add("d:"+id, d.Time, "About your post", "Something you wrote was hidden", d.ReasonName(), "/decision/"+id)
		}
	}
	for _, e := range log {
		if d := e.Gave() & u.Duty(); e.What == "give" && e.Person == u.Username && e.Who != u.ID {
			for _, n := range roleNames(d) {
				add("role:"+strings.ToLower(n), e.Time, "Your roles", "You have a new role", n, "/who")
			}
		}
	}
	d := s.duties(r)
	if d&judges != 0 {
		for _, x := range s.looks(r) {
			if x.Fair {
				add("look:"+x.ID, x.Asked, "Your duties", "Someone asks for a second look", "", "/operator#looks")
			}
		}
	}
	if d.Steward() {
		for _, x := range s.pendingViews(r) {
			if !x.Mine {
				add("agree:"+x.ID, x.Time, "Your duties", "A steward needs you to agree to something", "", "/operator#agree")
			}
		}
	}
	return
}
