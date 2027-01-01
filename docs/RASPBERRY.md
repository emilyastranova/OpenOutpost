# Outpost on a Raspberry Pi

A Raspberry Pi is a small, cheap computer that can run an outpost day and night on little power. You prepare a memory card, plug the Pi in, and finish the setup with a phone. It needs no screen, keyboard or Internet.

This needs OpenOutpost 0.1.4 or newer. On a real Pi Zero W, its own Wi-Fi, the welcome page and HTTPS work. Joining another Wi-Fi and the USB cable were tried with the real Raspberry Pi OS, but only simulated, and other models have not been tried yet. If something is different on yours, please [tell the project](../CONTRIBUTING.md).

## What you need

- **A Raspberry Pi**, any model back to the first. The Pico is something else and does not work.
- **A memory card** of 16 GB or more, and a computer that can write to it.
- **The power supply made for that model.** Weak ones damage cards.
- **Raspberry Pi OS Lite (32-bit)**, from December 2025 or later. It works on every model. The 64-bit one works from the Zero 2 W and the 3 on.
- For a large library, a USB drive.

| Model | Wi-Fi | USB cable to a computer |
| --- | --- | --- |
| 5, 500, 4 | Yes | Yes, at the USB-C port |
| 3 A+ | Yes | Yes, with a cable that has the large plug on both ends |
| 3 B, 3 B+ | Yes | No |
| Zero 2 W, Zero W | Yes | Yes, at the port marked USB |
| Zero | With an adapter | Yes, at the port marked USB |
| 2, 1 | With an adapter | No |

A network cable works with every model that has a socket for it.

## Three ways to reach it

| Way | Good for | Address |
| --- | --- | --- |
| **Its own Wi-Fi** | Anywhere, without a router. People join it with their phones. | `http://outpost.internal`, or `http://outpost.local` on an iPhone |
| **Join a Wi-Fi** | A home, a school or a library that has one | `http://outpost.local` |
| **USB cable** | One computer, or repairs. The Pi gets its power from the same cable. | `http://10.73.1.1` |

The USB cable works next to either kind of Wi-Fi. If the network that it joined is gone for two minutes, the outpost makes its own Wi-Fi. It looks for the other one again every 10 minutes, while nobody is connected to its own.

People on its own Wi-Fi reach only the outpost. They cannot go on to the Internet or to the network at its cable.

## A new card

1. At any outpost, or in OpenOutpost on your own computer, open **Dev kit and guides**, then **Set up a Raspberry Pi**.
2. Write Raspberry Pi OS Lite to the card, for example with Raspberry Pi Imager. Skip its settings.
3. Fill in the page, **write down the code**, and download `outpost-card.zip`.
4. Take the card out and put it back in. Copy everything in the zip to the small drive called `bootfs`, and replace the files that are there.
5. Put the card in the Pi and plug it in. The green light blinks quickly while it works, and beats like a heart when it is ready. The oldest models take about 10 minutes.
6. Join its Wi-Fi. A welcome page opens. Choose **Set it up** and type the code.

A list then leads through the rest: name, clock, Wi-Fi, certificate, your account, library, sheets to print, and backup.

If that page says that it has no copy of the program, a technician can download it there. Without Internet, put the files `openoutpost-…-linux-arm` and `openoutpost-…-linux-arm64` in the folder `data/kit`.

## Without the Internet

From version 0.1.5 on, an outpost can prepare the next one with nothing from outside. It needs Raspberry Pi OS for that, about 560 MB, which is **not there by default**. While there is Internet, a technician opens **Set up a Raspberry Pi** and presses **Download it** under **Without the Internet**. Raspberry Pi Imager for Windows, Mac and Linux is a second download there, about 80 MB. Both can be removed again, and neither is part of a backup.

Raspberry Pi OS can also come from a USB stick or from another outpost. Choose the `.img.xz` file under **Add Raspberry Pi OS from this device**, or put it in the folder `data/cards`. It is Raspberry Pi OS Lite (32-bit) as it was downloaded, from December 2025 or later. A file added in this way is not compared with a checksum.

Then there are two shorter ways to a card. Nothing has to be copied to `bootfs` in either.

**The outpost writes the card.** This works where the outpost was set up with `openoutpost setup` or from a card, so that it has the page **This computer**.

1. Plug a card reader with the card into the computer of the outpost.
2. Fill in the page as a technician, and choose **Write a card at this outpost**.
3. Choose the card. The page shows its size and what is on it. **Everything on it is erased.**
4. Wait. The outpost reads the card again afterwards and compares it. Then take it out.

Only memory cards and USB sticks are listed, and never the ones that this computer uses itself. Hard disks are left out.

**You write a finished image.** Sign in, fill in the page, and choose **Download the finished image**. Write `outpost-card.img.gz` to the card with Raspberry Pi Imager, under **Use custom**. The image holds your Wi-Fi password, so delete it afterwards. A small Pi can take a long time to make it.

Do not copy the card of an outpost that is running. The copy would have the same identity and keys.

A finished image from the real Raspberry Pi OS was compared file by file. Writing was tried with a pretend card. No Pi has been started from such a card yet.

## A system that is already there

On a Raspberry Pi with a system that you want to keep, or on another computer with Linux and systemd, run this in the folder with the program:

```
chmod +x openoutpost
sudo ./openoutpost setup
```

It starts the outpost with the computer, at the usual web addresses, and shows the code to set it up with. If the Wi-Fi is not in use, it asks what to do with it. The Wi-Fi can be changed only if NetworkManager looks after it, as in Raspberry Pi OS since 2023. Otherwise it stays as it is.

**If an outpost runs on it already**, setup finds it and asks if you want to keep its name, accounts, posts and library. It stops the old one, copies the data to `/var/lib/openoutpost/data`, and leaves the old folder as it is. Large library files take no space twice. An old service is moved to `/etc/openoutpost/before-setup`. Delete the old folder once everything works. If you start the old one in another way, such as with cron, remove that yourself. The operator password and passkeys stay the same.

If you are connected to it through the Wi-Fi that you change, the connection ends a few seconds after the last question.

Something else may use the web ports 80 and 443 already. Then the outpost does not start, and `journalctl -u openoutpost` says so.

## Changing things later

Technicians find **This computer** under Duties:

- **Wi-Fi and USB cable.** Changing the network can cut you off. The page says where to find the outpost next. If it cannot join the new network, its own Wi-Fi comes back.
- **Clock.** Most models forget the time without power. One button takes it from your phone. With Internet, it is right by itself.
- **Drive for the library.** Nothing on the drive is deleted, and nothing is moved from the card. exFAT is a good choice, because other computers can read it.
- **Power.** Shut it down before you unplug it.

To update, copy the new program to the Pi and run `sudo ./openoutpost setup` again. It keeps all data and settings.

## If you cannot get in

**Put an empty file called `rescue.txt` on the card**, next to `config.txt`, using another computer. At the next start, the outpost makes an open Wi-Fi with its usual name. Nothing is lost. Set a password again afterwards.

This also means that whoever can take the card out can get in. Keep the Pi where only people you trust can reach it.

| What happens | What to do |
| --- | --- |
| No Wi-Fi after 15 minutes | Look at the card in a computer. `openoutpost-report.txt` says what happened. |
| There is no report | The system did not start. Write the card again, and check that it is the version from December 2025 or later. |
| It cannot join your Wi-Fi | The Zero W, the 3 B and older adapters only see 2.4 GHz. Guest networks often keep devices apart, so nobody can reach it there. |
| The welcome page does not open | Open `http://outpost.internal`, or `http://outpost.local` on an iPhone. Turn off mobile data if the phone keeps leaving the Wi-Fi. |
| People get thrown off | The built-in Wi-Fi manages about 8 devices at once on many models. Use an access point at the network cable for more. |
| “The power supply is too weak” | Use the right one, with a short cable. |
| Nothing happens with the USB cable | Many cables only charge. Try another one, and the port marked USB on a Zero. |
| “The card gives back something else” | The card is worn out, or it is a fake that says it is larger than it is. Use another one. |
| The code is lost | On the Pi: `sudo -u openoutpost openoutpost password -data /var/lib/openoutpost/data`, then `sudo systemctl restart openoutpost` |

## How it works

- The outpost runs as the user `openoutpost`, and can write only in `/var/lib/openoutpost` and on the library drive.
- A second process, `openoutpost-host`, has full rights, and does only what [This computer](#changing-things-later) offers, and writes cards. It listens on a socket that only the outpost can open.
- A finished image is made while it is written or downloaded. The files go into the first partition, and the rest stays as it was. Nothing is unpacked to the card of the outpost. See `internal/card`.
- The page makes four kinds of file. `user-data` and `meta-data` are read by cloud-init, which is part of the system. `openoutpost/start.sh` starts the setup, and `openoutpost/settings.json` holds the answers. After the setup, the folder with the answers is deleted.
- The networks are ordinary NetworkManager connections with names that start with `openoutpost-`. Its own Wi-Fi uses 10.73.0.x and the USB cable 10.73.1.x.
- Phones ask certain addresses if there is Internet. On its own Wi-Fi, the outpost answers for those, which opens the welcome page.
- To remove it: `sudo systemctl disable --now openoutpost openoutpost-host`. The data stays in `/var/lib/openoutpost`.
