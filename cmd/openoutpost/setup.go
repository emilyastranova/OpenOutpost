package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"

	"openoutpost/internal/host"
	"openoutpost/internal/self"
	"openoutpost/internal/server"
)

// setup makes a Raspberry Pi or another Linux computer into an outpost that
// starts by itself. With card it uses the answers that are on the card.
func setup(card string) error {
	exe, err := self.Path()
	if err != nil {
		return err
	}
	name := ""
	in := bufio.NewReader(os.Stdin) // one for all questions, as it reads ahead
	err = host.Install(version, exe, card, in, func(data string, c host.Card) (string, error) {
		var sheets server.Sheets
		if c.Mode == host.Own {
			sheets.WiFi, sheets.Password = c.Own.Name, c.Own.Password
		}
		made, err := server.Prepare(data, c.Name, c.Code, sheets)
		if now, err := server.ReadConfig(data); err == nil {
			name = now.Name
		}
		return made, err
	})
	if err != nil {
		if card != "" {
			host.Report(card, "OpenOutpost could not be set up: "+err.Error()+".\nIt tries again at the next start.")
		}
		return err
	}
	if card != "" {
		return nil
	}
	a, err := host.Ask(host.Request{Do: "status"})
	if err != nil {
		return err
	}
	if !a.Status.Managed {
		fmt.Println("The Wi-Fi was left as it is, because NetworkManager does not look after it on this system.")
		return nil
	}
	if !a.Status.HasWiFi || a.Status.Network.Mode != host.Off && a.Status.Network.Mode != "" {
		return nil
	}
	if name == "" || len(name) > 32 {
		name = "Outpost"
	}
	for tries := 0; ; tries++ {
		n, err := host.AskNetwork(in, name)
		if n == nil {
			return err
		}
		if err == nil {
			_, err = host.Ask(host.Request{Do: "network", Network: n})
		}
		if err == nil {
			break
		}
		fmt.Printf("\nThat did not work: %v.\n", err)
		if tries == 4 {
			return err
		}
	}
	fmt.Println("The Wi-Fi changes in a few seconds. If you are connected through it, this connection ends, and you have to join the new one.")
	return nil
}

func helper() error {
	if os.Getenv("RUNTIME_DIRECTORY") == "" {
		return errors.New("the system starts this part by itself, after \"sudo openoutpost setup\"")
	}
	return host.Serve(version)
}
