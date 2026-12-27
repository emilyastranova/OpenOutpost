//go:build !windows

package host

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// With a cable from its USB port to a computer, some models can pretend to be
// a network adapter. The kernel offers two kinds at once: RNDIS, which Windows
// has a driver for but only uses with the marks below, and CDC ECM for all
// others.

const gadget = "/sys/kernel/config/usb_gadget/openoutpost"

// usbSwitch changes the start of the computer, and says if it has to restart.
func usbSwitch(on bool) (restart bool, err error) {
	if b := bootDir(); b != "" {
		f := b + "/config.txt"
		if _, err := write(f, withOverlay(read(f), on), 0o755); err != nil {
			return false, err
		}
	}
	if !on {
		usbDown()
		return true, nil // until then the port cannot be used for a drive
	}
	if has("rpi-usb-gadget") { // the system has one of its own, and only one can use the port
		if _, err := os.Stat("/etc/modules-load.d/usb-gadget.conf"); err == nil {
			run(40*time.Second, "rpi-usb-gadget", "off")
			if b := bootDir(); b != "" { // which takes the line out again
				f := b + "/config.txt"
				if _, err := write(f, withOverlay(read(f), true), 0o755); err != nil {
					return false, err
				}
			}
		}
	}
	return usbUp() != nil, nil
}

// usbNumber makes a hardware address that stays the same, so that the computer
// recognises the adapter the next time.
func usbNumber(serial, use string) string {
	h := sha256.Sum256([]byte(serial + use))
	return fmt.Sprintf("02:%02x:%02x:%02x:%02x:%02x", h[0], h[1], h[2], h[3], h[4])
}

func usbUp() error {
	run(10*time.Second, "modprobe", "libcomposite")
	if _, err := os.Stat("/sys/kernel/config/usb_gadget"); err != nil {
		run(10*time.Second, "mount", "-t", "configfs", "none", "/sys/kernel/config")
	}
	var ports []string
	for range 10 { // the port may still be waking up
		if ports, _ = filepath.Glob("/sys/class/udc/*"); len(ports) > 0 {
			break
		}
		time.Sleep(time.Second)
	}
	if len(ports) == 0 {
		return errors.New("the USB port is not ready to be a device. Restart the computer")
	}
	usbDown()
	serial := read("/proc/device-tree/serial-number")
	if serial == "" {
		serial = read("/etc/machine-id")
	}
	var err error
	dir := func(p string) {
		if err == nil {
			err = os.MkdirAll(gadget+"/"+p, 0o755)
		}
	}
	put := func(p, v string) {
		if err == nil {
			err = os.WriteFile(gadget+"/"+p, []byte(v+"\n"), 0o644)
		}
	}
	link := func(from, to string) {
		if err == nil {
			err = os.Symlink(gadget+"/"+from, gadget+"/"+to)
		}
	}
	for _, d := range []string{"strings/0x409", "functions/rndis.usb0", "functions/ecm.usb0", "configs/c.1/strings/0x409", "configs/c.2/strings/0x409"} {
		dir(d)
	}
	put("idVendor", "0x1d6b") // the numbers that Linux uses for itself
	put("idProduct", "0x0104")
	put("bcdDevice", "0x0100")
	put("bcdUSB", "0x0200")
	put("bDeviceClass", "0xEF")
	put("bDeviceSubClass", "0x02")
	put("bDeviceProtocol", "0x01")
	put("strings/0x409/manufacturer", "OpenOutpost")
	put("strings/0x409/product", "OpenOutpost")
	put("strings/0x409/serialnumber", usbNumber(serial, "id"))
	// The names have to be chosen before the kernel makes the adapters.
	put("functions/rndis.usb0/ifname", strings.TrimSuffix(winPort, "0")+"%d")
	put("functions/ecm.usb0/ifname", strings.TrimSuffix(ecmPort, "0")+"%d")
	for _, f := range []string{"rndis", "ecm"} {
		put("functions/"+f+".usb0/host_addr", usbNumber(serial, "host"))
		put("functions/"+f+".usb0/dev_addr", usbNumber(serial, f))
	}
	// These marks make Windows use the driver that it comes with.
	put("os_desc/use", "1")
	put("os_desc/b_vendor_code", "0xcd")
	put("os_desc/qw_sign", "MSFT100")
	put("functions/rndis.usb0/os_desc/interface.rndis/compatible_id", "RNDIS")
	put("functions/rndis.usb0/os_desc/interface.rndis/sub_compatible_id", "5162001")
	put("configs/c.1/strings/0x409/configuration", "RNDIS")
	put("configs/c.2/strings/0x409/configuration", "CDC ECM")
	link("functions/rndis.usb0", "configs/c.1/rndis.usb0")
	link("functions/ecm.usb0", "configs/c.2/ecm.usb0")
	link("configs/c.1", "os_desc/c.1")
	put("UDC", filepath.Base(ports[0]))
	if err != nil {
		usbDown()
	}
	return err
}

func usbDown() {
	if _, err := os.Stat(gadget); err != nil {
		return
	}
	os.WriteFile(gadget+"/UDC", []byte("\n"), 0o644)
	for _, p := range []string{"os_desc/c.1", "configs/c.1/rndis.usb0", "configs/c.2/ecm.usb0", "configs/c.1/strings/0x409", "configs/c.2/strings/0x409",
		"configs/c.1", "configs/c.2", "functions/rndis.usb0", "functions/ecm.usb0", "strings/0x409", ""} {
		os.Remove(gadget + "/" + p)
	}
}
