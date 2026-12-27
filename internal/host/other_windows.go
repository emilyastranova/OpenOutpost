package host

import (
	"errors"
	"io"
)

var errSystem = errors.New("this is for a Raspberry Pi or another computer with Linux")

func Install(version, exe, card string, in io.Reader, prepare func(string, Card) (string, error)) error {
	return errSystem
}
func Serve(version string) error                             { return errSystem }
func Report(card, text string)                               {}
func AskNetwork(in io.Reader, name string) (*Network, error) { return nil, errSystem }
