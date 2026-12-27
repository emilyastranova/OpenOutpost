package accounts

import (
	"errors"
	"maps"
	"slices"
	"time"
)

// Duty is a set of roles. Someone can hold several, and each covers one kind
// of work.
type Duty uint8

const (
	Steward Duty = 1 << iota
	Moderator
	Librarian
	Announcer
	Liaison
	Technician
	Every Duty = 1<<iota - 1
)

// RoleIDs are the names of the roles in files and forms, in the order they are
// shown.
var RoleIDs = []string{"steward", "moderator", "librarian", "announcer", "liaison", "technician"}

// Role finds a role by its name, or gives 0.
func Role(id string) Duty {
	if i := slices.Index(RoleIDs, id); i >= 0 {
		return 1 << i
	}
	return 0
}

// For templates.
func (d Duty) Steward() bool    { return d&Steward != 0 }
func (d Duty) Moderator() bool  { return d&Moderator != 0 }
func (d Duty) Librarian() bool  { return d&Librarian != 0 }
func (d Duty) Announcer() bool  { return d&Announcer != 0 }
func (d Duty) Liaison() bool    { return d&Liaison != 0 }
func (d Duty) Technician() bool { return d&Technician != 0 }

// All reports whether every role is in the set. Someone like that is called an
// operator.
func (d Duty) All() bool { return d == Every }

// Sees reports whether hidden contributions are shown.
func (d Duty) Sees() bool { return d&(Steward|Moderator) != 0 }

// IDs lists the names of the roles in the set.
func (d Duty) IDs() []string {
	out := []string{}
	for i, id := range RoleIDs {
		if d&(1<<i) != 0 {
			out = append(out, id)
		}
	}
	return out
}

// Duty is the set of roles an account holds now, whichever view it is in.
func (a *Account) Duty() (d Duty) {
	if a == nil || a.Suspended {
		return 0
	}
	now := time.Now().Unix()
	for id, until := range a.Roles {
		if until == 0 || until > now {
			d |= Role(id)
		}
	}
	return
}

// Lasting reports whether an account holds a role with no end date.
func (a *Account) Lasting(id string) bool {
	until, ok := a.Roles[id]
	return ok && until == 0 && a.Duty()&Role(id) != 0
}

// IsPaused reports whether someone may not post for now.
func (a *Account) IsPaused() bool { return a != nil && a.Paused > time.Now().Unix() }

// SetRole gives someone a role until a time, or for good if that is 0, or
// takes it away at once.
func (s *Store) SetRole(id, role string, on bool, until int64) error {
	if on {
		return s.SetRoles(id, map[string]int64{role: until}, nil)
	}
	return s.SetRoles(id, nil, []string{role})
}

// SetRoles gives and takes several roles together. Those to give come with the
// time when they end, or 0.
func (s *Store) SetRoles(id string, give map[string]int64, take []string) error {
	for _, role := range slices.AppendSeq(slices.Clone(take), maps.Keys(give)) {
		if Role(role) == 0 {
			return errors.New("there is no such role")
		}
	}
	return s.change(id, func(a *Account) error {
		if a.Suspended && len(give) > 0 {
			return ErrSuspended
		}
		for _, role := range take {
			delete(a.Roles, role)
		}
		if a.Roles == nil {
			a.Roles = map[string]int64{}
		}
		maps.Copy(a.Roles, give)
		if a.Duty() == 0 {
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

// SetAllRoles is for someone who knows the operator password.
func (s *Store) SetAllRoles(id string) error {
	return s.change(id, func(a *Account) error {
		if a.Suspended {
			return ErrSuspended
		}
		a.Roles = map[string]int64{}
		for _, r := range RoleIDs {
			a.Roles[r] = 0
		}
		return nil
	})
}

// Holders lists who holds at least one of these roles now.
func (s *Store) Holders(d Duty) (out []*Account) {
	for _, a := range s.List() {
		if a.Duty()&d != 0 {
			out = append(out, a)
		}
	}
	return
}

// Pause keeps someone from posting until a time, or lets them again.
func (s *Store) Pause(id string, until int64) error {
	return s.change(id, func(a *Account) error { a.Paused = until; return nil })
}

// Operate switches one device to the view with someone's duties and back. It
// ends by itself, so that a phone left lying around is not on duty for months.
func (s *Store) Operate(token string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := digest("session", token)
	x, ok := s.p.Sessions[k]
	a := s.p.Accounts[x.Account]
	if !ok || a == nil || a.Suspended || x.Expires < time.Now().Unix() || on && a.Duty() == 0 {
		return errors.New("this account has no role here")
	}
	x.Operating = 0
	if on {
		x.Operating = time.Now().Add(Short).Unix()
	}
	s.p.Sessions[k] = x
	return s.savePeople()
}

// OnDuty is the set of roles that a device acts with right now.
func (s *Store) OnDuty(token string) Duty {
	if len(token) != 64 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.p.Sessions[digest("session", token)]
	now := time.Now().Unix()
	if !ok || x.Expires < now || x.Operating <= now {
		return 0
	}
	return s.p.Accounts[x.Account].Duty()
}

// upgrade gives operators from before there were roles all of them.
func (a *Account) upgrade() {
	if a.Operator {
		a.Operator = false
		a.Roles = map[string]int64{}
		for _, r := range RoleIDs {
			a.Roles[r] = 0
		}
	}
}

func (a *Account) cloneRoles() { a.Roles = maps.Clone(a.Roles) }
