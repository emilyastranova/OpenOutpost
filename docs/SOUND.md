# Sending news by sound

The **Sound link** plugin sends news through the air, from a speaker to a microphone. A runner with a phone can take news from one outpost to the next this way, without a cable, a file or either outpost's Wi-Fi. Two outposts in the same room can use it as a [link](LINKS.md) too.

**This is new, and has only been tried in simulated rooms.** Please tell the project how it went with real speakers and phones.

## Setting it up

1. Connect a speaker and a microphone to the outpost's computer. A USB conference speaker has both. The outpost has to run on Linux, with the package `alsa-utils`.
2. Open Operator, **Plugins**, and turn on **Sound link**.
3. Open **Links**, choose **Sound, by speaker and microphone**, and turn it on. **Test it first** also shows whether the outpost hears itself, so you can check the equipment without a second one.

Set the speaker to the volume of someone talking. It sounds like a soft rushing noise after a short whistle. With **Stay silent until someone calls**, the outpost only makes a sound when a phone or another outpost does.

## Try it step by step

Think of two devices talking out loud. The outpost plays a rushing noise, and the phone turns it back into posts. Then the phone answers in the same way. You need an outpost with a speaker and a microphone, and a phone.

### 1. Set up the outpost

1. Sign in as operator and write a new post on the Board. Sample posts do not travel.
2. Open Operator, **Plugins**, and turn on **Sound link**.
3. Open **Links**, choose **Sound, by speaker and microphone**, and leave the settings as they are.
4. Press **Test it first**. You should hear noise.
5. Wait about a minute for "This outpost hears its own messages". The speaker and the microphone work. It also says that nobody has answered, because phones do not answer tests.
6. Press **Start using it**. The outpost is now silent until a phone calls.

### 2. Pick up the news

1. On the phone, join the outpost's Wi-Fi and open its secure address, which starts with `https://`. Browsers block the microphone anywhere else. For a first try, you can continue past a warning about the certificate.
2. Open **Carry updates**, at the foot of every page, and choose **By sound**.
3. Turn the volume up, and hold the phone within a step or two of the outpost.
4. Press **Start listening** and allow the microphone. The two take turns making noise.
5. When the number after "Received" goes up, press **Read what you carry** to see the post.

### 3. Deliver it to another outpost

1. Set up the second outpost as in part 1. Its operator has to trust the first one, under **Other outposts**. If both are in the same room, turn off the link at the first one.
2. On the phone, stay in the app of the **first** outpost. If it is still listening, press **Stop**. Then press **Start listening** again next to the second outpost.
3. The post appears on the Board there.

To walk out of range between parts 2 and 3, install the first outpost's certificate on the phone beforehand. Its **Offline** page explains how. Without it, the app does not open out of range.

## For runners

1. While you are in range of your own outpost, open **Carry updates**, **By sound**, in the app from its secure address. The app keeps the page for later.
2. At the outpost, turn your volume up, hold the phone a step or two away and press **Start listening**. Allow the microphone.
3. Wait until it says **Done**. A short post takes about 5 to 10 seconds, so 20 posts take a few minutes.
4. At the next outpost, do the same. It takes what you carry, and gives you its own news.

You use the app of your own outpost everywhere, so it does not matter that phones keep the app of each outpost apart. What you receive is saved in the app like other offline pages, so out of range it is on the Board and under **Bulletins**.

Files and sound work together. Recent news from a parcel that you [loaded into the app](CARRYING.md#for-runners) goes by sound as well. What you got by sound goes into a file with **Make a parcel file**, under **Read what you carry**.

| Goes by sound | Goes in a parcel |
| --- | --- |
| Bulletins, posts and replies of the last 14 days, up to about a page long | Everything, with pictures, pages and files |

Things that people wrote out of range go by sound too, if they have no pictures. See [Without going to an outpost](CARRYING.md#without-going-to-an-outpost).

## One way

Sound can also go one way only, for any number of listeners. Nobody answers, so everything is played over and over. Those who missed a part get it the next time round, and it does not matter when they begin to listen.

**To listen,** open **By sound**, choose **Only listen** and press **Start listening**. The page says what has come, and whether something has only come in part.

**To send, choose one:**

- **From an outpost.** Under Operator, **Links**, open the settings of the sound link and set **What it does** to **Only sends, over and over**, or every 10 minutes or every hour. It repeats bulletins and the newest posts and replies, up to 60.
- **From a phone.** Choose **Only play** on the same page. It plays what you carry for as long as the page is open. This also brings news from one runner's phone to another's.
- **From a loudspeaker.** Choose **Only play**, then **Save as a sound file**. Play the file on repeat with anything that plays sound, such as an old phone. It is a WAV file of about 6 MB a minute. Do not turn it into an MP3 with a low quality, which removes parts of the signal.

A phone plays the most important news first, for up to 10 minutes. For a noisy place or a longer way, choose **Careful** in the settings. It takes a little more than twice as long. An outpost with an ordinary sound link also takes in what a phone or a recording near it plays.

## Is it safe?

Every item keeps the signature of the outpost that wrote it, so a runner cannot change it. An outpost only takes in news that comes from, or was passed on by, an outpost its operator trusts. Runners need no account. They get what anyone can read on the site. Anyone in earshot can record it.

## If it does not work

| Problem | Try this |
| --- | --- |
| No outpost answers | Move closer, turn the volume up, and check that the link is on |
| Many messages are damaged | Choose **Careful** at the outpost. Hold the phone still. |
| It works close by, but not across the room | Echoes are the limit, not loudness. Choose **Careful**, or move closer. |
| The browser does not allow the microphone | Browsers only allow it on a secure address, `https://` |
| The page about links says the microphone hears nothing | Choose another device in the settings of the link, or raise the level with `alsamixer` |

`openoutpost linktest sound` pretends to be a room, to try it without a speaker. Enter the addresses it shows as the sound device.

## How it works

The modem is in `plugins/sound/assets/modem.js`. The same file runs in the outpost and on the phone. It is plain JavaScript without any library.

| Part | |
| --- | --- |
| Start | A chirp from 1200 to 6800 Hz in 50 ms, then 10 ms of silence |
| Symbols | 128 tones, 46.875 Hz apart, from 1125 Hz. Each symbol has 1024 samples at 48000 a second, after a copy of its last 384. |
| Bits | One for each tone and symbol: the phase stays, or turns by half |
| Header | 3 symbols after one to compare with: length (10 bits), speed (2 bits) and a CRC-8 |
| Message | A new symbol to compare with, then the bytes and a CRC-16 |
| Protection | A convolutional code of rate 1/2 and length 7 (133, 171 octal), then copies, scattered over tones and time |

| Speed | Copies | Bytes a second, long messages | In simulations |
| --- | --- | --- | --- |
| Quick | 1 | about 190 | Phone next to the outpost |
| Normal | 2 | about 110 | Within a step or two, also in some noise |
| Careful | 5, in symbols twice as long | about 50 | Across a furnished room, held still |

None of them worked in a simulated hall with long echoes, except close up.

Other projects influenced the choice. [ggwave](https://github.com/ggerganov/ggwave) is simple and sturdy, at 8 to 16 bytes a second. [Quiet](https://github.com/quiet/quiet-js) is faster, and needs a large compiled library.
