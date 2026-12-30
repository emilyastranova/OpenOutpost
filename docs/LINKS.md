# Links between outposts

A link keeps two outposts up to date without anybody walking. A notice posted at one appears at the other, often within a minute. Links are usually slow, so [runners](CARRYING.md) still carry pictures and files.

Use whatever you have. An outpost can have up to eight links, of any kind, and they work together:

- **Several links between the same outposts** fill in for each other. News takes the fastest one that works. If that fails, the next one takes over, and gives way again later.
- **Several outposts can share one link.** Radio reaches everyone in range, so each post is sent once, and each outpost asks only for the parts it missed. Not everyone has to hear everyone.
- **News goes on from link to link**, whatever their kinds. If Alder is linked to Birch by radio and Birch to Cedar by cable, what Alder writes reaches Cedar.
- **Interruptions do no harm.** The exchange goes on where it stopped, over any link that comes back, or with a runner.

| Kind | For | Speed |
| --- | --- | --- |
| **MeshCore radio** | Kilometres, with a small LoRa radio at each outpost | A short post in two or three seconds, or several times longer with slow radio settings |
| **Serial line** | A cable between two serial ports, or radio modems that act like one | From a page of text in half a minute to several pages a second |
| **Sound** | A phone or another outpost in the same room, with a speaker and a microphone. See [Sending news by sound](SOUND.md). | A short post in 5 to 10 seconds |
| **Plugins** | [Plugins](PLUGINS.md#adding-a-kind-of-link) can add more kinds | Depends on the plugin |
| **A program of yours** | Anything else, through the serial line kind. See [below](#connecting-something-else). | Depends on the program |

**Links are new. Sound works between real devices, but radios and cables have only been tried with pretend ones.** If you use real ones, please tell the project how it went.

## What goes over a link

| | Slow links | Fast links, from 9600 bits a second |
| --- | --- | --- |
| Bulletins, first of all | Yes | Yes |
| Board posts and replies, with changes and removals | From the last 14 days, up to about a page long | All |
| Library pages, collections and places | With a runner | Yes |
| News that came here from other outposts | Yes | Yes |
| Pictures. The post says that one belongs there. | With a runner | With a runner |
| Posts with a PGP signature, profiles, reactions, market, jobs and other apps | With a runner | With a runner |

Nothing has to be sorted by hand. The next parcel holds everything, and what already came over a link is not added twice.

## Setting one up

1. Connect the radio or the cable.
2. Open Duties, **Links**, and choose the kind. Say where the device is, such as `/dev/ttyACM0`, `COM3` or `192.168.1.40`.
3. Press **Test it first**, and do the same at the other outposts.
4. When the test says that it works, press **Start using it**.
5. The outposts introduce themselves, and appear on the Links page with their codes. Compare each code with someone there, by voice if you can, and press **The code matches, trust it**. News goes over once both sides have done so. Outposts that trust each other already can skip this.

**Shared words** are optional. Outposts with different words ignore each other, so they keep strangers and their mistakes off your link. Without any, every outpost in reach can join, which is useful when you cannot agree on words first. Either way, only outposts you trust can bring you news.

The Links page shows who is in reach, who does not answer, and what is waiting for whom. An outpost that does not answer is called less and less often. That changes as soon as it is heard again. After a long silence it can take an hour or two on a bad link.

### Only sending

**What it does** in the settings of a link lets it only send: over and over, every 10 minutes or every hour. It then repeats bulletins and recent posts and replies for anyone who listens, and expects no answer. Use it for a [loudspeaker](SOUND.md#one-way), or for a radio channel on which others may not send. Outposts that listen need the same shared words, and have to trust the one that sends.

### Testing a link

A test sends ten messages, short and long, and every outpost that hears one sends it back. No news goes over the link meanwhile. The page shows for each outpost how much arrived, how long it took, and about how long a post would take.

The other outpost can be testing too, or have its link turned on. They do not have to trust each other yet. If nobody answers, the test keeps calling, so you can move the antenna and watch. It ends by itself after ten minutes. You can also test a link that is in use: its news waits until the test is done.

### MeshCore radios

Each outpost needs a radio that [MeshCore](https://docs.meshcore.io) supports, with the **companion** firmware, for USB or for Wi-Fi. Bluetooth does not work. Set all of them to the same frequency and settings in the MeshCore app, with the preset for your country. Use them only for this, because the outpost throws away the messages people send to them. The outposts put a private channel in a free place on the radio.

The air belongs to everyone, so an outpost sends for at most 10 minutes a day unless you choose otherwise. A fifth of that is kept for bulletins and for answering others. When the time is used up, the rest goes the next day. Time that repeaters spend on passing messages on is not counted.

**Let repeaters pass it on** is for radios that cannot hear each other. Every repeater in reach then repeats every message, so try without it first, with the antennas higher up.

Small groups work best. In simulations with one message in five lost, 20 posts took about half an hour to reach all of five outposts, and 48 posts more than an hour to reach all of twelve. Larger groups do better on two frequencies, with an outpost in the middle that has a radio for each.

You are responsible for following the radio rules where you are. They differ between countries, and so do the times a radio may send.

### Serial lines

Two computers can be joined with a null modem cable, or with two USB serial adapters whose TX and RX wires are crossed and whose ground is connected. Set the same speed at both ends.

Pairs of radio modems that pass on whatever they get at the serial port work in the same way. Set the speed that they manage over the air, and choose a daily limit if others use the same frequency.

What goes over a serial line is signed but not encrypted.

### If it does not work

| The page says | Try this |
| --- | --- |
| There is nothing at… | Check the cable. Some USB cables only charge. |
| This outpost may not use… | On Linux, run `sudo usermod -aG dialout USER` for the user that runs the outpost, and restart the computer. |
| Nothing answered like a MeshCore radio | The radio needs companion firmware for the way you connect it. Close other programs that use the port. |
| All channels are in use | Delete one in the MeshCore app. |
| No other outpost was heard here yet | Check that both ends have the same settings and the same shared words. Bring radios closer together, or swap the TX and RX wires of a cable. |
| Does not answer | It was heard before. It may be off or out of reach, or it has not trusted this outpost yet. |

### Trying it without equipment

One program can pretend to be three radios at their real speed, losing one message in five. It can also pretend to be a cable that damages a byte now and then, or a room with echoes:

```bash
openoutpost linktest meshcore
```

```bash
openoutpost linktest serial
```

```bash
openoutpost linktest sound
```

Each says which addresses to enter at outposts on the same computer.

## Is it safe?

Every contribution keeps the signature of the outpost that wrote it, as in a parcel, and whoever passes it on signs that too. So nobody can change news on the way or slip in some of their own, not even someone who knows the shared words.

What someone on the link can do is get in the way: disturb it, or claim that another outpost has something already, so that it is not sent. Use shared words against that. What was held back still arrives with the next parcel.

Do not rely on a link for secrets. Everything that is sent is public at the outposts anyway. Others may notice that something is being sent, and can disturb it.

## Connecting something else

The exchange does not depend on MeshCore. It only needs something that moves short messages, to one outpost or to many, and it copes with ones that get lost, come twice or come late. There are three ways to add one.

### With a plugin

A [plugin](PLUGINS.md#adding-a-kind-of-link) is easiest to share with others. It is written in JavaScript, and can use the speaker and microphone, a serial port or a network address.

### With a program of your own

This needs no change to OpenOutpost, and any language will do. Choose **Serial line** and enter the address of your program, such as `127.0.0.1:7000`. The outpost connects to it over TCP and treats it like a cable. Your program passes each message on to its twins at all the other outposts, in whatever way it likes.

Messages are framed as in SLIP: each one ends with the byte `C0`. Inside a message, `C0` is sent as `DB DC` and `DB` as `DB DD`. Skip empty messages. They are up to 200 bytes long at speeds below 9600, and up to 1000 bytes otherwise. The speed tells the outpost how long to wait for answers, so set it to what your program really manages.

### In OpenOutpost itself

A carrier is a small package like `internal/line`, which has about 150 lines. It provides a `link.Kind`: a name, the settings to ask the liaison for, and a function that connects. That returns a `link.Carrier`, which sends and receives messages and states its `Traits`: how long a message can be, how long it takes, how patient to be, and how much is too much. Then add it to `carriers` in `internal/server/links.go`. The operator page, daily limit, resending, groups, trust, choice of what to send and filling in for other links all follow from that.

`internal/link/carrier.go` explains every part. The tests in `internal/link` run the exchange over made-up carriers, so add the traits of yours there.

### Ideas

| Way | What it takes |
| --- | --- |
| FM or other voice radio | A sound modem. A program such as Dire Wolf can do the sound, with a small program between it and the outpost. Mind the rules: many licences forbid encryption, want a call sign in every message, or limit what may be sent. |
| QR codes, two screens facing each other | A program or carrier for a screen and a camera at each outpost. Messages of up to about 1000 bytes fit in one code. |
| One way only, such as a radio broadcast or a phone filming a screen of QR codes | A one-way mode, which does not exist yet. Nobody can answer, so the sender has to repeat all pieces in turn. The messages would stay the same, since each piece says what it belongs to. |
| Outposts on one network, or over the Internet | A carrier or program that connects them. It could also fetch whole parcels, which would be better for pictures. |

## What the messages look like

This part is for people who want to write another program that speaks it. The code is in `internal/link` and `internal/carry/compact.go`.

The secret for a purpose is the SHA-256 of `openoutpost PURPOSE v1`, a line break and the shared words, in lower case with single spaces between them. The one for `link messages` is used below.

### Messages

Every message starts with its type, one byte, and the sender's short name, 4 bytes. That is the start of the SHA-256 of `openoutpost peer v1`, a line break and the outpost's key in base64. The last 4 bytes of the message are the start of an HMAC-SHA-256 over the rest, with the secret.

| Type | Contents |
| --- | --- |
| 1, offer | How many outposts are asked, their short names, and up to 8 IDs of 6 bytes |
| 2, answer | The short name of the outpost that made the offer. Then for each ID: the ID and one byte. 255 means nothing is missing. Otherwise it is the length of a bitmap that follows, with a bit for each piece that arrived, lowest first. IDs that did not fit are left out, and offered again. |
| 3, piece | An ID, the number of the piece from 0, how many there are, and the bytes. All pieces but the last are as long as the carrier allows. |
| 4, hello | One byte: 1 to ask others for theirs, plus 2 if it is from the device of a runner, plus 4 if the sender does not listen. Then the outpost's key, 32 bytes, and its name. Repeated about once an hour for ever, for those who come into reach later. Runners send any 32 bytes instead of a key, and no name. |
| 5, test | A random name for the test, 4 bytes, the number of the message, and 1 if it is a long one. The rest is filled up at random. |
| 6, test answer | The short name of the outpost that tests, the same 6 bytes, and how many messages of this test have arrived. Filled up to the length of the message it answers. |

An ID is the start of the SHA-256 of the item's type, its outpost's key, the ID of the contribution and the stamp, with line breaks between them.

One outpost makes an offer. Those asked answer in turn, in the order of the list, and say what they lack. Others may answer after them. Every piece that someone lacks follows once, and then the offer is made again, until nobody lacks anything. Everyone who hears an answer learns what that outpost has.

When a runner hands something over, the pieces start with the key of the outpost it was collected from, 32 bytes. Its contents are as described below, as if that outpost had sent it.

A runner can also bring a [note](CARRYING.md#notes) that has no pictures. It is a byte with the value 2, and then the JSON of the note, compressed with raw DEFLATE without a dictionary. Its ID is the start of the SHA-256 of `note`, its `ref` and its `changed`, with line breaks between them.

An end that only sends repeats a hello before every eighth message, and every piece of everything it has. Nobody answers it.

### Over MeshCore

Messages are MeshCore channel data (command `0x3E`) with data type `0xFF4F`, at most 165 bytes long. That type is from the range for apps that are still being developed, and has to be registered with MeshCore before wide use. The first 16 bytes of the secret for `meshcore channel` are the channel's key. Without repeaters, messages are sent as direct ones with an empty path.

### Contributions

The pieces together hold one [signed item](CARRYING.md#contributions):

1. One byte: 1 for this format, plus 16 if the key is included
2. The signature, 64 bytes
3. The key, 32 bytes, if the sender did not write the item itself
4. Compressed with raw DEFLATE and the dictionary `words` from `compact.go`: the length of the path as a varint, the path as JSON, and `data` exactly as it was signed
