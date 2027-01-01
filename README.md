<img src="docs/images/logo.svg" alt="OpenOutpost" width="420">

An offline knowledge hub for when the Internet is gone. Run it on almost any computer, and everyone in range can read its library, use its board, and take copies away with them.

![The front page of an outpost set up for a sample town](docs/images/home.png)

**The front page.** Search, bulletins and what is coming up. The town in these pictures is made up.

## Runners carry the news

![A runner picks up a parcel at one outpost, walks to the next, drops it off, and brings one back](docs/images/runner.svg)

Outposts do not need a network between them. They need someone who is going that way. A **runner** is anyone who takes the news along: a neighbour on the way to market, a ranger on rounds, a friend with a bicycle. They need no account and no special app, only a phone or a USB stick.

1. **Pick up.** Open **Runner** in the menu, choose **Pick up a parcel** and save it. It is one file with the posts, bulletins, events and listings of that outpost, and what others brought there.
2. **Walk.** Nobody can change it on the way without being noticed: if a single letter differs, the next outpost refuses it. It is not secret, though. It holds what anyone could already read at the outpost.
3. **Drop off.** Join the next outpost's Wi-Fi, open its own **Runner** page, choose **Drop off a parcel** and hand the file over. Everything shows where it was written.
4. **Bring one back.** The page offers a parcel for the outpost you came from, so news travels both ways.

News also hops. If Cedar's parcel reaches Birch, the next runner from Birch takes Cedar's news further. An outpost only takes in parcels from outposts it has confirmed, and the rest wait for a decision. The full guide, for runners and those who look after an outpost, is in [Carrying updates](docs/CARRYING.md).

## When there is no outpost near

The app keeps working away from an outpost, and phones can pass things on to each other. The full guide is in [Without going to an outpost](docs/CARRYING.md#without-going-to-an-outpost).

### One person can post for the whole family

![Three people write posts at home and give them to one person, who takes them to an outpost, where each appears under the name of its writer](docs/images/family.svg)

Write posts, replies and pages wherever you are. They wait on your phone and are sent once the app is open in range. If somebody else gets to an outpost first, give them a file with everything that waits. An outpost cannot check who wrote what somebody else brings, so it posts it as a guest's, under the name that was given.

### News can go from door to door

It works the other way round too. A runner loads the news at an outpost and gives it to as many people as they like. Those with the app get a file for it. Everyone else gets a web page that opens on any phone or computer with nothing to install, and can be printed for a notice board. See [Bringing news to people](docs/CARRYING.md#bringing-news-to-people).

### A wiki can grow from phone to phone

![Anna starts a collection of recipes, Bo and Mia each add a page and pass the file on, and Anna gets it back with all three pages](docs/images/collection.svg)

Start a collection, add pages and share it as a file. Others can read it, add pages of their own and pass it on. It appears in the library if it ever reaches an outpost.

### News can play on repeat

![A loudspeaker plays a message in four parts over and over, and phones that miss a part or come late still collect all of it](docs/images/sound.svg)

Phones and outposts can turn short news into sound, for anyone who listens with the app. It also saves as a sound file, for any loudspeaker that can play one on repeat. See [Sending news by sound](docs/SOUND.md#one-way).

## Links between outposts

![Three outposts exchange posts by cable, radio and sound, and when the cable breaks the radio takes over](docs/images/links.svg)

Outposts can also exchange bulletins, posts and replies between visits by runners. Several kinds of links work side by side, and plugins can add more. Sound works between real devices. Radios and serial cables have only been tried with simulated equipment so far, so test yours before you rely on it. See [Links between outposts](docs/LINKS.md).

## What is in it

- **One file, nothing to install.** The web interface and every library are inside the program. There is no database or runtime to set up.
- **Library.** Reads [Kiwix](https://kiwix.org) ZIM archives (Wikipedia, medical wikis, repair guides), Markdown, PDF, video and audio. Librarians can download Wikipedia and other essentials from inside the site, with sizes shown before anything is fetched. They can also let visitors add e-books, which is off at first.
- **Sorted by itself.** Books, videos, sound, documents and the rest each have a page of their own. Books are shown by their covers, and found by title, author, ISBN, series or category. All of that is read from the file, and librarians can correct it.
- **Search inside everything.** Build an index to search every word at once, or save the space and let visitors run a slower deep search.
- **Clear origins.** Every page says whether it is a backup, was added by the outpost, or came from the community. Checksums catch changed files.
- **Board and community pages.** Anyone can contribute, with or without an account. Text can be formatted with buttons or by typing Markdown, with a preview. Type `@` to mention someone, here or at another outpost, and it shows up in their news. Posts can have pictures, which are made small unless someone needs the full detail. The board reads like a timeline, with replies, likes and other reactions. Authors can edit or delete what they wrote, and anyone can see what an edit changed. Operators can pin, endorse, hide and remove. PGP signatures are optional.
- **Collections.** Anyone can start one, such as Anna's Crowdsourced Recipes, and others add their pages to it, also from other outposts. Whoever started it can take pages out, or let only helpers add. Librarians can add files too, so a collection can hold fiction, audiobooks or manuals. Its pages download as one e-book, and everything in it as one .zip.
- **Links between outposts.** MeshCore radios, serial lines, sound or anything you connect yourself. Several links [fill in for each other](#links-between-outposts), several outposts can share one, and every link can be tested before news goes over it.
- **Accounts, if you want one.** A username and a passkey, or a password if you prefer, with no email or phone number. People can add a picture, a display name, pronouns, a bio and any way to reach them, from a Meshtastic node to a bench at noon on Sundays. Only you, the helpers you choose and the operator can change what you add. Guests get a code for each thing they add instead, and are marked as guests.
- **News that travels by hand.** [Runners](#runners-carry-the-news) take signed parcels from outpost to outpost. Library files, maps and new versions of OpenOutpost can travel the same way. Runners can load a parcel into the app and read it out of range, like any saved page. A phone can also collect and hand over news [by sound](docs/SOUND.md), from speaker to microphone, with no network at all.
- **Works away from the outpost.** Write posts, pages and whole collections [with no outpost near](#when-there-is-no-outpost-near), and pass them on as a file with AirDrop, LocalSend or Bluetooth.
- **Maps.** Street and trail maps that work offline, with wells, clinics, shelters and hazards marked by the people nearby. Tap a trail for its name and length. The map can fill the whole screen. Anyone can draw a trail or route, record one while walking, or bring one from a GPS as .gpx, and runners carry it to other outposts. Any area can be printed to scale, over several sheets if needed, with a grid, a key and scale bars. Operators search for a town and frame the area they need. Without Internet, smaller maps can be cut out of larger ones, and map files can be handed from phone to phone. Distances are in miles or kilometers.
- **Video.** Plays Khan Academy, TED and other video archives from Kiwix, with subtitles.
- **Calendar.** Events with a place, a host, a way to reach them and repeats, from every day to the last Friday of the month. People answer Going, Maybe or Can't come, with a waiting list when it is full. Events and answers travel to other outposts, and any event can be copied to a phone's own calendar.
- **What's new.** One page with everything that was added or arrived since you last looked, ready to read from top to bottom. Each device remembers what it has read, and the outpost never knows.
- **Check-in.** After a storm or a fire, people say that they are safe or need help, or who they are looking for. Everyone chooses who can see it, and it is [erased after some days](docs/CHECKIN.md).
- **Supplies.** Who holds what, what is running low, kits and what goes in them, and requests that neighbours can promise to fill.
- **Market, jobs and directory.** Buy, sell, trade, lend and give away. Find work, people and services.
- **Games.** Word of the day, crossword, sudoku and more, as one file to keep or a sheet to print.
- **App shelf.** Installers for offline maps, messengers and readers, ready to hand to anyone with an Android phone or a computer.
- **Your own name on it.** Towns, clinics and clubs can add their seal, colour and official contacts.
- **Keeps itself up to date.** New posts, replies and reactions appear on an open page within seconds, and it says when you go out of range or come back. On e-ink it only tells you, so the screen does not flicker.
- **Works out of range.** The app keeps chosen collections up to date on a phone, with rules for how long to keep what. The library, the board and the other pages in the menu always open, with links to what is not on the phone greyed out. Pages saved from an archive are listed with it, and a search looks through everything saved. Posts, events and answers written out there are sent on the next visit. Or download them as a web page, e-book or plain text, with or without pictures. A .zip adds files, video and sound. On a page that is a shelf of PDFs, each one can be kept by itself, or all of them at once.
- **Other languages.** The site follows the language of each visitor's browser, and a button at the foot of every page changes it. Spanish is a first version by a computer, which nobody has checked yet. Anyone can [add a language or correct one](docs/TRANSLATING.md) in a text file, with no Internet.
- **E-ink view** for e-readers, without needing scripts.
- **Plugins** in plain JavaScript, written with nothing but a text editor. Technicians add, update and remove them one at a time while the outpost keeps running. Plugins can add pages and new kinds of links. See [docs/PLUGINS.md](docs/PLUGINS.md).
- **HTTP API** for apps on unusual devices. See [docs/API.md](docs/API.md).

| | |
| --- | --- |
| ![Board posts with reactions, replies and a link to earlier versions](docs/images/board.png)<br>**The board.** Posts, replies and reactions | ![What changed in a post that was edited](docs/images/history.png)<br>**Edited posts.** Anyone can see what changed, and when |
| ![An archive article, marked as a backup copy with its source](docs/images/article.png)<br>**The library.** A Wikipedia article read without Internet, marked as a backup copy | ![Search results from inside articles](docs/images/search.png)<br>**Search.** Finds words inside every article |
| ![A street map with wells, a clinic, a closed bridge and a route between two wells](docs/images/map.png)<br>**Maps.** Places people marked, and a route drawn between two wells | ![A printed map sheet with trails, a grid, a key and scale bars](docs/images/print.png)<br>**Printed maps.** Sheets with trails, a grid, a key and a scale |
| ![The Runner page, switched on, with what was last carried between two outposts](docs/images/runner-page.png)<br>**Runner.** Carries news between outposts, by itself when it is switched on | ![What is new since the last visit](docs/images/new.png)<br>**What's new.** Everything since your last visit, in one list |
| ![The directory of people, businesses and services](docs/images/directory.png)<br>**Directory.** People, businesses and services nearby | ![Supplies, with what is needed and what is running low](docs/images/supplies.png)<br>**Supplies.** What is needed, what is running low and who has it |
| ![A month in the calendar](docs/images/calendar.png)<br>**Calendar.** Meetings, classes and events | ![Choosing what to download, with sizes and free space](docs/images/content.png)<br>**Library content.** Pick what to download while there is still Internet |
| ![The front page of the same outpost on an e-reader](docs/images/eink.png)<br>**E-ink view.** The same outpost on an e-reader | ![A community page with a table and a hand-drawn map, on a phone](docs/images/phone.png)<br>**On a phone.** A page someone nearby wrote, with a hand-drawn map |

## Run it

```
./build.sh
./openoutpost -library starter-library
```

Open http://localhost:8080. The operator password is printed the first time, and only then. `openoutpost help` lists the other commands.

To look around with something in it, run `./openoutpost demo` before starting. It adds a made-up town with posts, places, events, supplies, contacts and jobs. `./openoutpost demo remove` takes it all away and leaves anything real.

## Fill the library

Every outpost starts with short lessons for beginners: [safe water](docs/basics/WATER.md), [electricity](docs/basics/ELECTRICITY.md), [two-way radio](docs/basics/RADIO.md), [fishing](docs/basics/FISHING.md), [hunting](docs/basics/HUNTING.md), [networks](docs/basics/NETWORKS.md), [Linux](docs/basics/LINUX.md) and [first steps in code](docs/basics/CODE.md). For more, download archives while you have Internet.

Go on duty as a librarian and open **Library content**. Pick a set that fits your drive, or tick items one by one. Downloads can be paused, continue after a restart, and are checked against the publisher's checksums. The same page can check for newer editions, download a damaged archive again, and remove archives.

| Set | Download | Fits |
| --- | --- | --- |
| Bare essentials | 1.7 GB | A 2 GB card or an old phone |
| Solid start | 13 GB | A 16 GB card |
| Town library, with all of Wikipedia's text | 97 GB | A 128 GB drive |
| Everything but the videos, with Wikipedia's pictures | 177 GB | A 256 GB drive |
| Town library and Khan Academy on video | 277 GB | A 512 GB drive |

Every set can teach people to repair and change the outpost itself. Even the smallest has JavaScript lessons, Go by Example, the Linux manual pages, and references for HTML, CSS, JavaScript, Go and Git. From **Solid start** on there are full lessons for the web, and guides to Linux, routers and the Raspberry Pi. The larger sets add questions and answers on Linux and servers. Together with the dev kit, that is all it takes to keep OpenOutpost going without Internet.

On a machine without a screen, `openoutpost get` lists the same choices and `openoutpost get small` downloads a set. You can also add files of any kind from a browser, several at once, with **Add files** in the library or on a collection, or copy them into the library folder yourself. E-books (.epub) open chapter by chapter, and a search looks inside them.

Search indexes are optional and add up to about 1.2 KB per article. Build them from the same page, or with `openoutpost index`.

Everything it saves goes in `data/`. Back up that folder and you have backed up the outpost.

| Path | Contents |
| --- | --- |
| `data/library/` | Reference files. Each folder is a shelf. |
| `data/library/sources.json` | Where files came from, and their checksums |
| `data/community/log.jsonl` | Every contribution, as readable text |
| `data/community/images/` | Contributed pictures |
| `data/community/reactions.jsonl` | Reactions, with a code for each person instead of a name |
| `data/index/` | Search indexes. Safe to delete. |
| `data/branding/` | The outpost's seal or logo |
| `data/plugins/`, `data/plugin-data/` | Plugins and what they store |
| `data/lang/` | Languages added or corrected here |
| `data/kit/` | Copies of OpenOutpost and its dev kit for others to download |
| `data/cards/` | Raspberry Pi OS and the programs that write it to a card, if a technician downloaded them |
| `data/certs/` | The outpost's certificate authority. Keep `ca.key` private. |
| `data/identity.json` | The key that signs parcels. Keep it private, and back it up. |
| `data/outposts.json` | Other outposts, and which ones you trust |
| `data/links.json` | Links to other outposts, and what went over them |
| `data/incoming/` | Parcels waiting for a liaison |
| `data/config.json` | Name, contacts, password hash, enabled plugins |
| `data/accounts.json` | Accounts, with hashes of passwords and recovery codes, and passkeys. Keep it private, and back it up. |
| `data/faces/` | Profile pictures, at most 512 pixels wide |
| `data/faces-away/` | Pictures of people from other outposts whose posts were carried here |
| `data/owners.json` | Who may change which post, page or place. Without it, only people with the right role can. |
| `data/reports.json` | What people reported to the moderators. Keep it private. |
| `data/duties.json` | What people decided in their roles, and what waits for a second look or a second steward |

To use files on another drive, pass `-library /path/to/files`.

## On a Raspberry Pi

Any model works, back to the first. A page under **Dev kit and guides** prepares a memory card, and the Pi then sets itself up with no screen, keyboard or Internet. It can make its own Wi-Fi with a welcome page, join one that is there, or be reached through a USB cable. See [Outpost on a Raspberry Pi](docs/RASPBERRY.md). On other computers with Linux, `sudo ./openoutpost setup` starts an outpost with the computer. This has been tried with the real Raspberry Pi OS on simulated hardware, and not yet on every model.

## Rebuild it without the Internet

Every outpost can hold a dev kit: programs for 16 platforms, the source with all libraries, and Go for Windows, Mac and Linux. Visitors find it under **Dev kit and guides**, along with these guides, and need nothing else to repair or change OpenOutpost. Make one with:

```
./build.sh kit
```

Then copy what is in `dist/` to `data/kit/`. No downloads are needed, because Go can build itself for the other systems. See [Changing OpenOutpost](docs/DEVELOPING.md).

[Looking after an outpost](docs/MAINTAINING.md) covers starting with the computer, backups, moving, updates and repairs. Before you rely on an outpost, go through the [field test](docs/FIELD-TEST.md) with your own devices. To put a demo on the Internet, or run behind a web server, read [On the Internet](docs/DEMO.md) first. The plan for phones, ESP32 boards and routers is in [Small and unusual hosts](docs/HOSTS.md).

## Offline use in browsers needs HTTPS

Browsers only allow offline web apps on secure sites, and public certificates need the Internet. OpenOutpost makes its own certificate authority, limited to private network addresses, its own names and any that a technician adds. Visitors who want the app accept it once, and **Set up this device** in the menu leads them through it. A notice at the top of the page offers the next step: the certificate first, and the secure address only when the device trusts it, so nobody has to go past a warning. A [lesson in the library](docs/basics/DEVICE.md) has the same steps, to read or print. Everyone else can use the downloads, which need no setup.

## Accounts and passkeys

People make an account on the sign-in page with a username and a passkey, so there is no password to remember. A password is the other choice, and either can be added or removed later. Everyone gets a recovery code to keep on paper. If they lose that too, the operator can give them a new one under Duties, **Accounts and roles**. The same page can suspend an account, close sign-ups, or limit posting to people with an account.

Browsers only allow passkeys on secure sites with a name, never at a number such as 192.168.1.5. So the outpost answers to names on the network. Visitors open `http://outpost.local:8080` first, and after [setting up their device](docs/basics/DEVICE.md) the secure address of the outpost, such as `https://longmont-jnhr.local:8443`. At other addresses the forms ask for a password, which works everywhere. A passkey works only at the address where it was made, so someone who uses several needs one for each, or a password. If another device should have that name, start the outpost with `-announce=false`.

To use other names, such as `library.lan`, add them under Duties, **Certificate**. Devices that already accepted the certificate keep working at the old addresses, and accept the new one only to use a new name. The same page can replace the certificate, for example if someone may have copied its key.

If they like, the outposts of a town can share one certificate, so that people accept it once and every outpost opens. Nothing happens unless someone starts one and the others choose to join. Start it at one outpost, under Duties, **Certificate**, **One certificate for the town**, and join from the others with a button or a file. No secret key is copied, and devices that were set up before keep working. [How to do it](docs/MAINTAINING.md#share-one-certificate-in-a-town).

An account belongs to one outpost. Passwords, passkeys, contact methods and the list of who owns what never travel in parcels. What someone wrote does, and so do their username, display name, pronouns, bio and picture. At other outposts they appear as `ana@longmont`: Ana, who was signed in at Longmont. The outpost signs this, so no other outpost can speak for its people. Anyone can keep their pronouns, bio and picture at home, under **My account**.

### Roles

Several people can look after an outpost, each with their own part of the work. Someone can have several roles, and a role can have several people. On a small outpost, one person can hold them all.

| Role | Looks after |
| --- | --- |
| **Steward** | Roles, accounts, who may post, the outpost's name, and deleting for good |
| **Moderator** | Reports: hiding posts, showing them again, and pausing someone's posting for up to a week |
| **Librarian** | Files, archives, maps, pages, collections and places |
| **Announcer** | Bulletins, pinned posts and official contacts |
| **Liaison** | Other outposts, waiting parcels, links and signing keys |
| **Technician** | Backups, the certificate, plugins and the app shelf |

To start, make an account, open **Duties** under **More**, enter the operator password once and tick **Make my account an operator**. Then share the work under Duties, **Accounts and roles**: tick what someone may do, or make them an operator too. What people decide is signed and listed for everyone under **Who does what**. [Sharing the work](docs/ROLES.md) explains second looks, what takes two stewards, and what the password is for.

### Sheets to print

**Outpost resources**, in the library and the menu, makes one-page sheets with the details of your outpost and QR codes: a poster on how to connect, cards to hand out, the steps to set up a phone, contacts, check-in, a sheet for runners and one for the people who look after it. A steward or technician can add the name and password of the Wi-Fi there. The password is shown only to people on duty, and phones can join by scanning the code. With **Print with other details**, anyone can change what the sheets say for one printout, also for another outpost. So one printer can serve all outposts around it. **Blank sheets** have lines to fill in by hand.

### Several outposts

Give each outpost a name and a line about what it is for, under Duties, **Name and contacts**. Both are shown at other outposts too. If the name is long, add a short name for what follows the `@` in usernames, so that people from “Longmont Public Library” can appear as `ana@longmont`. Until you do, it is called something like “Outpost JNHRL”, after its code.

Two outposts can easily have the same address. Each one answers to `outpost.local`, and many Wi-Fi boxes hand out the same numbers. A browser then takes them for one site, so OpenOutpost keeps them apart itself:

- You can be signed in at both. Each has its own sign-in, and neither ends the other.
- Saved pages, maps, reminders and what you have read are filed by outpost. Out of range, the Offline page lets you choose whose pages to open.
- Something you wrote out of range waits for the outpost you wrote it for, and is never sent to another.
- When you arrive at a different one, the app says so.

Each outpost also has an address of its own, such as `https://longmont-jnhr.local:8443`, made from its short name, or else its whole name, and its code. It is the better one to use for passkeys and the app, because nothing is shared there. **Set up this device** leads there. Devices that accepted the certificate before outposts had these addresses have to accept it again to use them, and the old addresses keep working.

Under **More**, **Outposts**, anyone can hide outposts they do not want to hear from. It changes only what they see.

## Security

- OpenOutpost is made for local networks, and nobody has checked it from outside for weaknesses. Read [On the Internet](docs/DEMO.md) before you make one public.
- The plain HTTP address is not encrypted. People with a role should sign in over HTTPS or on the outpost itself, and so should anyone with an account if they can.
- Archive pages are stripped of scripts. The original layout opens in a sandbox that cannot act as the visitor.
- Plugins are limited by permission and running time, but not by memory. Only turn on plugins you trust.
- Where and when a photo was taken, and other details hidden in it, are removed when it is uploaded.
- The outpost only contacts the Internet when a librarian or technician starts a download, searches Kiwix, opens **Get a map**, or asks how large an app is. The map server learns which area you look at and ask for, and OpenStreetMap learns which place names you search for there. Kiwix sends large files through mirror sites run by others, so the checksum comes from Kiwix itself.
- Checksums show that a file has not changed since it was recorded. They do not show that it was right to begin with.

## Known limits

- Things added before accounts existed, and pages from other outposts, can only be changed by a librarian until they name an owner. A change made to a page at another outpost is shown as a suggestion until a librarian endorses it.
- Entries in plugins, such as the market, cannot be hidden. A moderator can change or delete them, and that is not listed under **Who does what**.
- Two outposts on the same network cannot both be `outpost.local`. The second one notices and stays quiet, but still answers to its own address.
- A browser sends its cookies to whatever has the address. So a dishonest outpost could use an address it shares with yours to pick up your sign-in there. At an outpost's own secure address this cannot happen.
- Outposts that do not share a certificate each have their own. If your device accepted only the first one, the second does not open at the same `https://` address. Use its own address or `http://`.
- A deep search reads every article, so it is slow on large archives. An index avoids that, but building one needs about 300 MB of memory. On a small computer, build it elsewhere with `openoutpost index` and copy the `data/index/` folder over.
- A PGP signature covers the words of a contribution, not its pictures.
- Pictures can be JPEG, PNG or GIF. Browsers with scripts turned on convert other kinds first.
- Web page and e-book downloads hold up to 30 MB of pictures. The .zip has no limit.
- Many e-readers cannot show the WebP pictures that Kiwix archives use.
- A parcel carries what is on the board now. It does not merge two outposts' settings, pins or plugin data beyond the listings each plugin shares.
- A phone keeps the app of each outpost apart, so what is loaded into one app is not in the other. The app can make a parcel file of all it carries, or hand over recent news by sound.
- Archives, maps and apps in a parcel need an outpost to open them. Everything else in it opens in the app.
- Sound links need Linux at the outpost, and HTTPS on the phone.
- A post or reply can only be edited at the outpost where it was written. The same goes for choosing what is in a collection.
- Guests can react once per browser, so counts of reactions are friendly, not exact.
- Maps have no contour lines or hillshading yet. Peaks show their height where OpenStreetMap has it. Trails, their names and trailheads need a map saved with the most detail.
- A trail's length is measured on the flat, along the lines in OpenStreetMap, and counts every branch with the same name. Routes that people draw or record have no heights either.
- Recording a route works while the page is open and the screen is on. Browsers stop it otherwise.
- New streets cannot be added to the map itself. Draw them as routes, which show on top of it, also where there is no map at all.
- Outposts with an earlier version show only where a route starts.
- Printed maps keep their scale only at 100% in the print window. One print run is at most 30 sheets.
- Maps are drawn by the browser and need scripts. Without them, places are still listed with their coordinates.
- iPhones only install apps from Apple, so the app shelf is of no use to them.
- Notifications need the app open and in range. Without the Internet nothing can wake a phone, though some browsers let an installed app check now and then. For an event that matters, add it to the phone's own calendar.
- Archive pages that are small programs, such as the front page of a TED archive, only work in range. The talks and articles inside can be saved one by one, with their video.
- Reminders, read marks and greyed-out links need scripts. Greying out also needs the offline app, so HTTPS.
- Pages in the menu are refreshed on the phone at most every ten minutes while in range.

## Made with help from AI

Large language models (LLMs) were used to assist in developing this project, including its code, guides and translations. They can make mistakes that look right. Try things out before you rely on them, and please [report what is wrong](https://github.com/emilyastranova/OpenOutpost/issues).

## Help out

Testing on real devices, checking translations and lessons, plugins and code are all welcome. [Contributing](CONTRIBUTING.md) says how.

## License

OpenOutpost is under the [MIT license](LICENSE). The libraries in `vendor/` keep their own licenses. `./build.sh all` and `./build.sh kit` collect them in `dist/LICENSES.txt`, which should travel with the programs. Library content, such as Wikipedia archives, has its own terms.
