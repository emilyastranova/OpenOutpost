# Field test

OpenOutpost has mostly been tried on one computer. This checklist shows whether it works where you need it. It takes two people about two hours. Do it with a test outpost, not one that people rely on.

**You need** a small computer such as a Raspberry Pi, a Wi-Fi router that is not connected to the Internet, an Android phone, an iPhone, a USB stick, and a watch. An e-reader and a second computer are useful too. Turn off mobile data on the phones.

**Write down** for each phone and computer: model, system version and browser. Tick what works. Where something does not, write what you did, what you saw and the time.

Date: ____________  Place: ____________  Version: ____________

## 1. Set it up

Give this part to someone who has never seen it, with only the README. Do not help.

- [ ] The outpost starts, and they find the address and the password. Minutes: ______
- [ ] They give it a name under Duties, **Name and contacts**
- [ ] After a restart of the computer, the outpost starts by itself

## 2. Phones

| | Android | iPhone | Other |
| --- | --- | --- | --- |
| The phone stays on the Wi-Fi without Internet | | | |
| The number address opens | | | |
| The `.local` address opens | | | |
| The certificate can be accepted, following **Set up this device** | | | |
| At a second outpost that shares the certificate, step 1 of **Set up this device** is already done | | | |
| The app can be put on the home screen | | | |
| The codes on the printed poster join the Wi-Fi and open the outpost | | | |
| An account with a passkey works | | | |
| Writing a post with a photo from the camera works | | | |
| A post from another phone appears without a refresh | | | |
| Reporting a post works, and a moderator finds the report | | | |

Which step was hardest? ________________________________________

## 3. Out of range

- [ ] Save the board and one library page, then walk away until the Wi-Fi is gone. Metres: ______
- [ ] "Out of range" appears, and the saved pages open
- [ ] After closing the app and opening it again, they still open
- [ ] Write a post out there. It says that it waits
- [ ] Walk back. "Back in range" appears and the post is sent, once

## 4. A runner

- [ ] Set up a second outpost, and compare codes under **Other outposts**
- [ ] Carry a parcel on a phone from one to the other. The posts arrive with the right names
- [ ] Turn on **Run automatically** and take a round with the app
- [ ] Check in as safe at one outpost, for everyone. After a round, look the name up at the other
- [ ] Take a parcel on a USB stick as well

## 5. When things go wrong

- [ ] Make a backup with a password, and keep it on the USB stick
- [ ] While someone is posting, pull the plug. Do this three times. After each start, all but the last post is there
- [ ] Restore the backup on another computer, with the first one off. The posts are there, you can sign in, and the phones open it at the same `.local` address
- [ ] Set the computer's clock to last year and start it. What does the certificate do? ____________

## 6. A long day

- [ ] Leave it running for 24 hours with two phones connected. It still answers quickly
- [ ] Battery used by a phone with the app open for one hour: ______ %
- [ ] On the e-reader, the pages can be read and turned
- [ ] Someone who reads another language uses the site in it. Which words were wrong? ____________
- [ ] Read one page with VoiceOver or TalkBack. Can you find and write a post? ____________

## 7. If you have them

- [ ] A Raspberry Pi, set up from a [card made on the page](RASPBERRY.md). Model: ______ Minutes until the light beats like a heart: ______
- [ ] Its welcome page opens by itself on an iPhone, and on an Android phone
- [ ] Phones on its own Wi-Fi at the same time, until one is thrown off: ______
- [ ] The Pi joins a router. After the router is unplugged, its own Wi-Fi comes back within 3 minutes
- [ ] The Pi at a USB cable, from Windows and from a Mac
- [ ] `rescue.txt` on the card brings back an open Wi-Fi
- [ ] News by sound, one metre apart in a quiet room. Seconds: ______ In a noisy one: ______
- [ ] A link with two real MeshCore radios. Distance: ______
- [ ] A link by serial cable

## Afterwards

Sort what went wrong: things that lose data come first, then things that keep a newcomer out, then the rest. Then tell the project, with the device, what you did and what you saw. Leave out names, passwords and recovery codes.
