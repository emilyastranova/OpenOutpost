# Small and unusual hosts

This is a plan. It says what works now, what was measured, and what to build next for devices that are not ordinary computers.

## What an outpost needs

Measured with version 0.1.0 on 64-bit Linux, with the sample town and all plugins on:

| What | Needed |
| --- | --- |
| Program file | 25 MB |
| Memory of its own, after opening every kind of page | 25 MB |
| Smallest memory limit in which every page still opened | 24 MB, with `GOMEMLIMIT=18MiB` |
| Data without a library | Under 1 MB, plus pictures |
| System | One that Go supports, with a processor of 32 bits or more and memory protection |

The limit covers the outpost alone. The system needs its own share, so 64 MB is a sensible minimum for a whole device, and 256 MB is comfortable. Searching large archives and preparing photos needs more. Those were not measured.

So there are two kinds of device. Those that run Linux, Android or similar can **host** an outpost. Microcontrollers such as the ESP32 cannot, but they can be a useful **satellite** of one.

| Device | Role | State |
| --- | --- | --- |
| Raspberry Pi, any model | Host | The program is built, for 32 and 64 bits, but not tried on a Pi yet. An easy setup is [planned](#raspberry-pi). |
| Old laptop, mini PC, NAS with Linux | Host | Works |
| Android phone or tablet | Host | Runs in Termux. An app is planned. |
| Router with OpenWrt | Host | Built for one kind. Needs 128 MB of memory and a USB drive. Not tested. |
| ESP32 | Satellite | Planned |
| iPhone, iPad | Visitor and runner | Apple stops apps in the background, so they cannot host reliably |
| E-reader | Visitor | Works |

## Raspberry Pi

**This is a plan. Nothing in this section is built yet.** Today, [start it with the computer](MAINTAINING.md#start-it-with-the-computer) by hand.

The aim: put a card in a Pi, plug it in, and a few minutes later a phone can join its Wi-Fi and finish the setup. No screen, keyboard or Internet is needed.

### Steps to get there

1. **A setup command.** `sudo openoutpost setup`, on the normal Raspberry Pi OS, starts the outpost with the computer, sets up the network, and moves it to the usual web ports, so that nobody types `:8080`.
2. **A guided first setup** in the browser, described below.
3. **Preparing a card on any computer.** Someone writes the normal system to a card, and OpenOutpost adds itself and their answers. Raspberry Pi OS reads settings for its first start from files on the small partition of the card, called `user-data` and `network-config`, so this can work with no Internet. Everything it needs has to be on the card, because it cannot download packages.
4. **A ready-made image**, only if step 3 is still too hard for people. It would have to be made again for every update of the system.

### What it sets up

| Setting | Plan |
| --- | --- |
| Wi-Fi | **Own network**, which is the default, **Join a network**, or **Join, and fall back to its own** |
| Cable | Always on, so there is a way in if the Wi-Fi settings are wrong |
| Wi-Fi country | Asked first. It decides which channels are allowed. |
| SSH | Off. Turning it on takes a key, or a password that someone chose. There is never a usual password. |
| Time and time zone | Taken from a steward's device with one button. Most models lose the time without power. |
| First sign-in | A code that works once and was made with the card, so that a stranger on the Wi-Fi cannot claim the outpost first |
| Storage | The library on a USB drive if there is one, and few writes to the card |
| Power | A button to shut down, and a restart by itself if the system hangs |
| Rescue | A file put on the card brings its own Wi-Fi back. It touches no data. |

Technicians change these later under **Duties**. The outpost does not get full rights over the system. A small separate helper does only these tasks, from a fixed list.

### Finding a new outpost

Nobody should have to find out a hostname.

1. People join its Wi-Fi, which has the name of the outpost, such as `Outpost JNHRL`. A printed QR code can do it for them.
2. A welcome page opens by itself, as in a hotel. It shows the name of the outpost, its address, and a button to copy the address. It asks people to go on in their usual browser, because the small window that opens may not allow passkeys or installing the app.
3. If nothing opens, `outpost.internal` works at every outpost with its own Wi-Fi, because the Pi answers for that name itself. The certificate already has it. Some Android devices cannot find names that end in `.local`.

On a network that was there before, `outpost.local` works as it does today, for one outpost at a time.

The name of the outpost makes its address, such as `longmont-jnhr.local`. That is built already. The name of the Pi in its own system is something else, and matters only for SSH.

### The guided first setup

The order matters. The first real name changes the address, and passkeys and the certificate depend on the address.

1. Enter the code that came with the card.
2. Name the outpost.
3. Set the clock and the time zone from the device in your hand.
4. Choose its own Wi-Fi or a network that is there.
5. Accept the certificate, and make an account. It gets every role.
6. Print a page with QR codes for the Wi-Fi and the address.

Changing the Wi-Fi cuts off the person doing it. So the page first shows where the outpost will be found next, and changes the network last. If the Pi cannot join within a few minutes, its own Wi-Fi comes back.

### What to watch for

- **Falling back.** The built-in Wi-Fi generally cannot join one network and offer another at once. It waits about two minutes before it falls back, and looks for the old network again only while nobody is connected.
- **Number of people.** Users report that the built-in Wi-Fi takes about 8 devices at once on many models, and sometimes more. Measure it. Busy places need a separate access point.
- **Phones leave networks without Internet.** iPhone and Android treat them differently. Try the welcome page on both.
- **The first start is slow.** On a Pi Zero W it takes well over three minutes, and the system may restart once by itself. Someone who unplugs it too early has a half-finished system. There has to be a clear sign, such as a pattern of the green light, for “still setting up” and for “ready”.
- **Old models.** The Pi 1, the Pi 2 and the first Zero have no Wi-Fi, and need a cable or an adapter. The Zero W can only use 2.4 GHz.
- **Memory.** The first models have 256 or 512 MB. Try large archives, and archives over 4 GB, on a 32-bit system.
- **Networks that keep devices apart**, as those for guests and smart devices often do. The Pi runs, but nobody can reach it.

### Still to decide

- If its own Wi-Fi is open, or has a password. The suggestion is open, so that anyone can walk up and read, with a password as a choice. People then sign in only at the secure address.
- Which models to test on. A Pi Zero W is there.

## Android

An old phone is a good host. It has a battery, Wi-Fi, storage and a screen, and people already own one.

**Step 1: from a terminal app.** The kit has `openoutpost-VERSION-android-arm64`. It [runs in Termux](MAINTAINING.md#android). Newer Android versions let the system's linker start it, which `internal/self` takes care of. Try it on two or three phones of different ages, and write down:

- if other phones can open it, over Wi-Fi and over the phone's own hotspot
- if it still answers after a night with the screen off
- battery use per hour, and heat while charging
- if `outpost.local` works

**Step 2: an app.** A small app around the same program, with one screen: a switch, the address as a QR code, and the operator password on first start. What it has to solve:

| Problem | Approach |
| --- | --- |
| Android only runs programs that came inside the app | Put the program in the app as a native library file, and start it from there |
| Android stops apps in the background | A foreground service with a lasting notification, and asking to be left out of battery saving |
| Newer Android versions hide the list of network addresses from Go | The app looks them up and passes them on. The certificate and `outpost.local` depend on this. |
| Answering for `outpost.local` | The app has to hold a multicast lock |
| The outpost cannot replace its own program | Turn off **Install and restart** there. New versions arrive as an app file through the Apps page. |
| Large libraries | The app's own folder, or an SD card. The limits for each Android version need checking. |

The app needs Android's build tools, which are large and not part of the dev kit. That is the first thing to decide: keep the app so small that it rarely changes, or add its tools to the kit.

**Step 3: carry by phone.** A phone that hosts can also be a runner. Two phones that meet could swap parcels over a hotspot without either one being a fixed outpost.

## ESP32

An ESP32 has about half a megabyte of memory, and some boards add 2 to 8 MB. OpenOutpost needs far more than that and an operating system, so this is a separate, small program written in C. It costs little, runs for a long time on a battery or a small solar panel, and can sit at a trailhead or a well.

It should do one thing well: be a **post box**.

- It opens its own Wi-Fi network, and phones that join see its page by themselves.
- It shows a small set of pages from an SD card: bulletins, the board, contacts and a few important library pages.
- It takes new posts and keeps them on the card.
- It takes a parcel from a runner and gives one back.

It has no accounts, search, archives, maps or plugins. It should not offer HTTPS at first, so phones cannot install the app there, and nothing secret should be typed into it.

**Step 1: a pocket copy, made by an outpost.** A new command, `openoutpost pocket FOLDER`, writes the chosen pages as plain compressed files with a list. This is useful on its own, for USB sticks and any simple web server, and can be tested without hardware. Size limits are part of the format: pages of at most 100 KB, and a few thousand files.

**Step 2: a reader.** Firmware that serves such a folder from an SD card over its own Wi-Fi. Measure how many phones can read at once, the range, and hours per charge.

**Step 3: a writer.** Posts are signed with the box's own key and stored as [contributions](CARRYING.md#contributions), one per line. A parcel is an uncompressed tar file, which a small device can write piece by piece. Outposts already know what to do with it: the box is one more outpost with a name and code, whose operator has to confirm it.

**Step 4: taking parcels in.** The box checks the signature, keeps bulletins and recent posts, and leaves out the rest.

What to find out: signing speed, SD card wear, what happens when power fails during a write, and how each kind of phone treats a Wi-Fi network without Internet. Many phones leave such networks by themselves.

## Radio

Meshtastic and similar radios send a few hundred bytes at a time, slowly. Whole parcels do not fit. Two things do:

- **Notices**: an outpost sends the title and first line of a bulletin, and shows where to read the rest.
- **A list of what is new**, so that a runner knows if a trip is worth it.

A radio on USB, next to a host, is enough to try this. Radio messages are easy to fake, so signatures have to fit in them, or they are shown as not confirmed.

## Routers and other Linux boards

A router is already on day and night, and it is the network. OpenWrt has a package format that would let an outpost start with the router. The 25 MB program is too large for the storage in most routers, so it runs from a USB drive.

On 32-bit systems, archives over 4 GB and long uptimes need a test. Some routers have a processor without the right byte order in the current builds.

## In which order

1. **Try step 1 for Android on real phones.** It costs nothing, and shows if an app is worth making.
2. **The pocket copy.** It helps USB sticks today, and is the ground for the ESP32.
3. **The setup command and the guided first setup for the Raspberry Pi.**
4. **The Android app**, if step 1 went well.
5. **The ESP32 reader**, then the writer.
6. **Radio notices.**

## To decide

- Which phones and ESP32 boards to test on. A board with an SD card slot and extra memory leaves the most room.
- If the Android app's build tools go into the dev kit.
- If a post box may take posts from anyone, or only pass on what its keeper has looked at.
- How a person finds out that their post left the box and arrived.
