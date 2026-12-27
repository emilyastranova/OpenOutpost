package main

import (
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
	err = host.Install(version, exe, card, func(data string, c host.Card) (string, error) {
		var sheets server.Sheets
		if c.Mode == host.Own {
			sheets.WiFi, sheets.Password = c.Own.Name, c.Own.Password
		}
		return server.Prepare(data, c.Name, c.Code, sheets)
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
	if err != nil || !a.Status.Managed || !a.Status.HasWiFi || a.Status.Network.Mode != host.Off && a.Status.Network.Mode != "" {
		return nil
	}
	n, err := host.AskNetwork(os.Stdin, "Outpost")
	if err != nil || n == nil {
		return err
	}
	if _, err := host.Ask(host.Request{Do: "network", Network: n}); err != nil {
		return err
	}
	fmt.Println("The Wi-Fi changes in a few seconds. If you are connected through it, you have to join the new one.")
	return nil
}

func helper() error {
	if os.Getenv("RUNTIME_DIRECTORY") == "" {
		return errors.New("the system starts this part by itself, after \"sudo openoutpost setup\"")
	}
	return host.Serve(version)
}
