# Networks and Wi-Fi

How phones and computers find each other, and how to repair it when they do not. None of this needs the Internet.

## The parts

- **Router:** the box that joins devices into one network. It gives each one an address. Most routers are also an access point.
- **Access point:** makes the Wi-Fi that phones join.
- **Switch:** joins more devices by cable. It needs no settings.
- **Server:** a computer that answers others. An outpost is one.

A router without Internet still works. Phones may say "no Internet" and try to leave. Tell them to stay connected.

## Addresses

Every device on a network has a number such as `192.168.1.20`. Private networks use numbers that start with:

- `192.168.`
- `10.`
- `172.16.` to `172.31.`

In most small networks, the first three parts are the same for everyone and only the last one differs. `192.168.1.20` and `192.168.1.31` can talk directly. `192.168.1.20` and `192.168.5.31` usually cannot.

**DHCP** is how the router hands out these numbers. They can change after a restart. To keep the outpost where people expect it, look for "address reservation" or "static lease" in the router and tie a number to the outpost.

An address such as `169.254.10.7` means that the device asked for a number and nobody answered. Look at the router and the cable.

**Names** are easier than numbers. On the Internet, DNS servers turn names into numbers. On a local network, devices can answer for themselves with names that end in `.local`, such as `outpost.local`. Some routers and phones block this, so always have the number too.

**Ports** let one computer offer several things. In `http://192.168.1.20:8080`, the port is `8080`. Without one, `http` uses 80 and `https` uses 443.

## See your own settings

| | Address and router | Is it reachable? |
| --- | --- | --- |
| Linux | `ip address`, `ip route` | `ping 192.168.1.1` |
| Windows | `ipconfig` | `ping 192.168.1.1` |
| Mac | `ifconfig`, `netstat -nr` | `ping 192.168.1.1` |
| Phone | Wi-Fi settings, then the details of the network | Open the address in the browser |

On Linux and Mac, stop `ping` with Ctrl and C. The router's address is next to `default`, or called "default gateway".

## Set up a router for an outpost

1. Put it high up, in the open and in the middle of where people are. Metal, water and thick walls block Wi-Fi.
2. Connect the outpost by cable if you can. It is steadier than Wi-Fi.
3. Open the router's own page. Its address is often printed on the bottom, with the password.
4. Change that password, and write it down where the keepers can find it.
5. Name the Wi-Fi so that people know what it is. Choose WPA2 or WPA3 with a password, or leave it open if everyone may join.
6. Reserve a number for the outpost.
7. Turn off "guest network", "client isolation" or "AP isolation" for this Wi-Fi. They stop devices from reaching the outpost.

2.4 GHz reaches further and goes through walls better. 5 GHz is faster but short. For 2.4 GHz, use channel 1, 6 or 11, and pick the one that the neighbors do not use.

## Make it reach further

- **Cable:** one piece of network cable can be up to 100 m long. Put a switch in between to go further. Outdoors, use cable made for it, and unplug it in a thunderstorm.
- **A second access point:** connect it to the first router by cable. Give it the same Wi-Fi name and password, turn off its DHCP, and give it another channel. Two devices that hand out addresses on one network cause faults that are hard to find.
- **Directional antennas:** two of them, aimed at each other with nothing in between, can cross several kilometers.

## When it does not work

Go from the nearest thing to the farthest. Change one thing at a time.

1. **Power and lights.** Is everything on? Is there a light where the cable goes in? Try another cable.
2. **Your own address.** Is it like the others on the network? If it starts with `169.254`, no router answered.
3. **The router.** Can you ping it? If not, the fault is between you and it.
4. **The outpost by number.** If the number works and the name does not, only the name is broken. Use the number.
5. **The outpost by port.** If ping answers but the page does not open, the program is not running, the port is wrong, or a firewall blocks it.
6. **Another device.** If only one fails, the fault is in that one. On phones, turn off mobile data and any VPN for a moment.

If two devices have the same number, both work only now and then. Restart them, and check that only one box hands out addresses.

## Learn more

The library may have **Network Engineering Q&A**, the **OpenWrt** guide to routers and Cloudflare's lessons on how the Internet works. A librarian can add them under **Library content**, while there is Internet.
