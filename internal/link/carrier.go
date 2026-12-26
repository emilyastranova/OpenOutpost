package link

import "time"

// Carrier moves short messages between outposts. It is the only part that
// knows how: by radio, cable or anything else. It may lose messages, repeat
// them or deliver them late, and it need not say so. It must not deliver parts
// of a message or join two together. Damaged ones do no harm.
type Carrier interface {
	Traits() Traits
	// Send hands over one message of at most Traits().Size bytes. It returns
	// ErrBusy to be asked again soon. Any other error ends the connection.
	Send([]byte) error
	// Data gives the messages from others, and closes when the
	// connection is lost.
	Data() <-chan []byte
	// Err says why the connection ended. Call it after Data has closed.
	Err() error
	Close() error
}

// Traits are what the exchange has to know about a carrier.
type Traits struct {
	Size   int                           // most bytes in one message, at least 64
	Time   func(bytes int) time.Duration // how long sending one takes
	Rest   int                           // silence to keep after it, as a multiple of that time
	Answer time.Duration                 // shortest time to wait for an answer
	Pause  time.Duration                 // longest pause between calls to an outpost that does not answer
	Most   int                           // most bytes of one contribution. Longer ones wait for a runner
	Fast   bool                          // quick enough for library pages, places and old news too
	Quiet  bool                          // says nothing until another outpost calls, such as one that people can hear
	Direct bool                          // nobody passes messages on, so answers come at once
	Turn   time.Duration                 // silence after hearing someone, so that they are ready to listen
	Name   string                        // what the device calls itself, if it does
	Facts  [][2]string                   // more about it for the operator
}

// Fits reports whether a contribution is short enough to go this way.
func (t Traits) Fits(data []byte) bool {
	return len(data) <= min(t.Most, mostPieces*(t.Size-overhead))
}

// Field is a setting that the operator fills in.
type Field struct {
	ID, Label, Hint string
	Options         [][2]string     // value and text, for a choice
	Check           bool            // for yes or no, saved as "1" or ""
	Suggest         func() []string // what was found on this computer
	Default         string
}

// Kind is a kind of carrier that operators can choose.
type Kind struct {
	ID, Name, About string
	Note            string // to read before turning it on
	Fields          []Field
	Minutes         int // of sending a day to begin with, or 0 for no limit
	// Open connects. The secret for a purpose is one that only those
	// on the link know, for carriers that need a channel or a password.
	Open func(set map[string]string, secret func(purpose string) [32]byte) (Carrier, error)
}
