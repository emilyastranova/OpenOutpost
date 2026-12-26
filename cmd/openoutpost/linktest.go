package main

import (
	"errors"
	"fmt"
	"net"
	"time"

	"openoutpost/internal/line"
	"openoutpost/internal/meshcore"
)

// linkTest pretends to be what connects outposts, so that a link can be
// tried without any equipment.
func linkTest(kind string) error {
	var serve []func(net.Conn)
	var ports []string
	var count func() string
	switch kind {
	case "", "meshcore":
		air := &meshcore.Air{Loss: 0.2, Speed: 1, Info: meshcore.Info{Name: "Pretend radio", Model: "None", MHz: 910.525, KHz: 62.5, SF: 7, CR: 5}}
		ports = []string{"5001", "5002", "5003"}
		for range ports {
			r := air.Radio()
			serve = append(serve, func(c net.Conn) { r.Serve(c) })
		}
		count = func() string {
			sent, lost := air.Counts()
			return fmt.Sprintf("%d messages sent, %d lost", sent, lost)
		}
		fmt.Println("Three pretend MeshCore radios are running. One message in five gets lost, as it might on a poor day.")
	case "serial":
		c := &line.Cable{Noise: 0.0002}
		ports = []string{"7001", "7002"}
		for i := range ports {
			serve = append(serve, func(x net.Conn) { c.Serve(i, x) })
		}
		count = func() string { return fmt.Sprintf("%d bytes sent", c.Count()) }
		fmt.Println("A pretend serial line is running. Now and then it damages a byte.")
	default:
		return errors.New("usage: openoutpost linktest [meshcore|serial]")
	}
	for i, p := range ports {
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", p))
		if err != nil {
			return err
		}
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				serve[i](c)
			}
		}()
		fmt.Printf("  For the %s outpost: 127.0.0.1:%s\n", []string{"first", "second", "third"}[i], p)
	}
	fmt.Println("Add a link of this kind at outposts on this computer, and enter these addresses. Stop with Ctrl-C.")
	for was := count(); ; time.Sleep(10 * time.Second) {
		if now := count(); now != was {
			was = now
			fmt.Printf("%s  %s\n", time.Now().Format(time.TimeOnly), now)
		}
	}
}
