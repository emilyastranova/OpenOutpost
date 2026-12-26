package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"openoutpost/internal/backup"
)

// secretIn reads a password from the first line of a file, so that it is not
// in the list of running programs.
func secretIn(file string) (string, error) {
	if file == "" {
		return "", nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(b), "\n")
	if line = strings.TrimSuffix(line, "\r"); line == "" {
		return "", fmt.Errorf("%s has no password on its first line", file)
	}
	return line, nil
}

func makeBackup(data, lib, secret string, withLib bool, to string) error {
	pass, err := secretIn(secret)
	if err != nil {
		return err
	}
	// An earlier backup of that name stays until the new one is complete.
	f, err := os.OpenFile(to+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	a, err := backup.Write(w, backup.Options{Data: data, Library: lib, WithLibrary: withLib, Password: pass, Version: version})
	if err == nil {
		err = w.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(to+".part", to)
	}
	if err != nil {
		os.Remove(to + ".part")
		return err
	}
	fmt.Printf("Backed up %s to %s, %d files.\n", a.Name, to, len(a.Files))
	if pass == "" {
		fmt.Println("It has no password. Whoever has it can pretend to be this outpost, so keep it safe.")
	}
	return backup.Note(data, a)
}

func restoreBackup(data, lib, secret, httpAddr, from string) error {
	if running(data, httpAddr) {
		return errors.New("this outpost is running. Stop it first, or restore under Operator, Backup")
	}
	pass, err := secretIn(secret)
	if err != nil {
		return err
	}
	in := bufio.NewReader(os.Stdin)
	ask := func(q string) string {
		fmt.Print(q)
		s, _ := in.ReadString('\n')
		return strings.TrimRight(s, "\r\n")
	}
	if err := os.MkdirAll(data, 0o755); err != nil {
		return err
	}
	open := func() (backup.About, error) {
		f, err := os.Open(from)
		if err != nil {
			return backup.About{}, err
		}
		defer f.Close()
		return backup.Unpack(bufio.NewReaderSize(f, 1<<20), data, pass)
	}
	a, err := open()
	if errors.Is(err, backup.ErrLocked) {
		if pass = ask("Password of the backup (it will be visible as you type): "); pass != "" {
			a, err = open()
		}
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s is complete. It is %s as it was on %s, code %s.\n", from, a.Name, time.Unix(a.Made, 0).Format("2 January 2006, 15:04"), a.Code)
	if name, _, err := backup.Whose(data); err == nil {
		fmt.Printf("It takes the place of %s in %s. What is there now is set aside, not deleted.\n", name, data)
	}
	if ask("Type yes to restore it: ") != "yes" {
		fmt.Println("Nothing was changed.")
		return backup.Cancel(data)
	}
	if err := backup.Take(data); err != nil {
		return err
	}
	if _, err := backup.Finish(data, lib); err != nil {
		return err
	}
	fmt.Println("Done. Start the outpost, and sign in with the password it had then.")
	return nil
}

// running reports whether the outpost in a data folder answers.
func running(data, httpAddr string) bool {
	_, code, err := backup.Whose(data)
	if err != nil {
		return false
	}
	host, port, _ := net.SplitHostPort(httpAddr)
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "localhost"
	}
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://" + net.JoinHostPort(host, port) + "/api/v1/status")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	var a struct{ Code string }
	return json.NewDecoder(r.Body).Decode(&a) == nil && a.Code == code
}
