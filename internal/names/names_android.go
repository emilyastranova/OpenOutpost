package names

import "net"

func init() {
	net.DefaultResolver.PreferGo = true
	net.DefaultResolver.Dial = dialer(service, termuxFile())
}
