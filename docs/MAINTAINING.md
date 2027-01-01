# Looking after an outpost

This guide needs no Internet. It is inside every outpost, under **More**, **Dev kit and guides**.

## Start it

OpenOutpost is one file. Put it in a folder of its own, because it makes a `data` folder next to where you start it. Get the file from **Dev kit and guides** at another outpost.

### Windows

1. Put the `.exe` file in a folder such as `C:\Outpost`.
2. Double-click it. If Windows says it protected your PC, choose **More info**, then **Run anyway**. This appears because the file is not registered with Microsoft.
3. If Windows asks about the network, allow private networks. Without this, only the computer itself can open the outpost.

The black window shows the addresses and, the first time only, the operator password. Closing the window stops the outpost.

### Mac

1. Open Terminal and go to the folder: `cd ~/Outpost`
2. Allow the file to run, with its real name in place of `openoutpost`:

```
chmod +x openoutpost
xattr -d com.apple.quarantine openoutpost
./openoutpost
```

The second line removes the mark macOS puts on downloads. If it says there is no such attribute, that is fine.

### Linux and Raspberry Pi

A Raspberry Pi can set itself up from a memory card, with its own Wi-Fi. See [Outpost on a Raspberry Pi](RASPBERRY.md). To only try it on any Linux computer:

```
chmod +x openoutpost
./openoutpost
```

`uname -m` tells which file you need: `x86_64` is amd64, `aarch64` is arm64, and `armv6l` or `armv7l` is arm.

### Android

There is no app yet, but the program runs in [Termux](https://termux.dev). Use 0.1.1 or newer, as 0.1.0 only shows its help there. In Termux, with the file in Downloads:

```
termux-setup-storage
cp ~/storage/downloads/openoutpost-0.1.8-android-arm64 ~/openoutpost
chmod +x ~/openoutpost
./openoutpost
```

The copy is needed, because Android does not run programs from Downloads. `outpost.local` may not work, so use the number address that it prints. Android can stop it in the background: run `termux-wake-lock` first, and turn off battery saving for Termux.

## Start it with the computer

### Linux

`sudo ./openoutpost setup` does it all: the outpost starts with the computer, as a user of its own, at the usual web addresses. On a Raspberry Pi it also [looks after the Wi-Fi](RASPBERRY.md).

To do it by hand instead, save this as `/etc/systemd/system/openoutpost.service`, with your own user name and folder:

```
[Unit]
Description=OpenOutpost
After=network.target

[Service]
User=outpost
WorkingDirectory=/home/outpost
ExecStart=/home/outpost/openoutpost
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

Then run `sudo systemctl enable --now openoutpost`. `journalctl -u openoutpost` shows what it said, including the first password.

### Windows

Open **Task Scheduler** and choose **Create Task**. Pick **Run whether user is logged on or not**, add the trigger **At startup**, and add an action that starts the `.exe` file. Set **Start in** to its folder, or the outpost starts with an empty `data` folder somewhere else. Under Settings, turn off **Stop the task if it runs longer than**.

Start the outpost by hand once first, to see the password.

### Mac

Save this as `~/Library/LaunchAgents/openoutpost.plist`, with your own folder. It starts when you log in.

```
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>openoutpost</string>
  <key>ProgramArguments</key><array><string>/Users/you/Outpost/openoutpost</string></array>
  <key>WorkingDirectory</key><string>/Users/you/Outpost</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
</dict></plist>
```

Then run `launchctl load ~/Library/LaunchAgents/openoutpost.plist`. In System Settings, stop the Mac from sleeping.

## Share one certificate in a town

Before the app and passkeys work, people accept a certificate on their device. If your town has several outposts, they can share one, so that people do this once. It is optional. Each outpost works just as well with its own certificate, and can join later.

**Start it.** Choose one outpost that is backed up and that few people can get at. Under Duties, **Certificate**, open **One certificate for the town**. Give it the name of the town, and press **Start**. Then make a backup, because only this outpost has the key.

**Add the others with runners.** This takes three parcels, and a button at each end:

1. The other outpost has to trust the first one, under Duties, **Outposts**. When a parcel from the first one arrives, it shows the offer. Press **Join** there.
2. Its next parcel brings the request to the first outpost. Compare the code, and press **Add** there.
3. The next parcel from the first outpost brings the answer. Nothing more to press.

**Add one by hand.** This is quicker if you look after both. The page has the same buttons at each outpost:

1. At the other outpost, download its file.
2. At the first outpost, open that file, press **Add**, and download the file there.
3. Back at the other outpost, open that file.

The files hold no secrets, so you can carry them on your phone.

Devices that accepted an outpost's own certificate before keep working. An outpost that gets a new name asks again by itself, and needs no new permission.

**If the first outpost is lost,** the others go on working, but nobody can be added. Restore it from its backup, or start a new certificate somewhere else and let the others join that.

**If someone may have copied a key,** from the first outpost or any other, the certificate cannot be trusted any more, and there is no way to call it back. Start over on the same page, let the others join the new one, and ask people to remove the old certificate from their devices.

Whoever looks after the certificate could pretend to be any outpost in the town, but not a site on the Internet.

## Print sheets

Open **Outpost resources** in the library or the menu. It has a poster for the wall, cards to hand out, and sheets on setting up a phone, contacts, checking in and carrying news. All of them are filled in with the outpost's own addresses and QR codes.

Write the name and password of the Wi-Fi there first, and where people can ask for help. Only people on duty see the password, so go on duty before you print.

**Print with other details** changes what the sheets say for one printout and saves nothing. You can leave the password off a poster there, or make sheets for another outpost: pick it, or choose **Another one**, and fill in its name, Wi-Fi and address. The outpost does not know the Wi-Fi of others, so ask for it first. Official contacts and the sheet for keepers can only be printed at the outpost that they belong to.

**Blank sheets** have lines instead of the details, to fill in with a pen or pencil. Print a stack while you have a printer and paper. They have no QR codes, and nothing about your outpost, so anyone can use them for any outpost.

One sheet is for you: **For the people who look after it**. It has the codes and addresses, what to do after a power cut, and lines to write where things are. Print it before you need it, because you cannot when the outpost is down.

Print the sheets again if the name, the address or the Wi-Fi changes. The address with a number changes most easily. Most Wi-Fi boxes can be told to always give the outpost the same one.

## Back it up

**In the app.** Under Duties, **Backup**, press **Download a backup**. The outpost keeps running. Give the file a password, because it holds the key the outpost signs with, its certificate key and everyone's accounts. Write the password down. Without it nobody can open the file.

A backup holds everything that cannot be replaced: posts, pages, pictures, accounts, settings and plugins. It leaves out the library unless you tick it. Search indexes, the dev kit and waiting parcels are never inside.

**By itself, every night.** The same as a command, which also works while the outpost runs. The password is the first line of a file that only you can read:

```
openoutpost backup -secret password.txt /media/usb/outpost.backup.zip.gpg
```

On Linux, `crontab -e` and a line that starts with `0 3 * * *` run it at three every night. Go to the outpost's folder first, or name the data folder with `-data`. Use a different file name for each day of the week, so that a mistake does not replace your only good backup.

Keep a copy in another building. Try restoring one on another computer before you need it.

**Without OpenOutpost.** The file is an ordinary zip. With a password, `gpg -d FILE > backup.zip` opens it first. You can also stop the outpost and copy the whole `data` folder.

## Restore a backup

**In the app.** Under Duties, **Backup**, choose the file. It is checked first, and you see which outpost it is and from when. Nothing changes until you press **Restore and restart**. Afterwards, the passwords are the ones from then.

**By command.** Stop the outpost, then run `openoutpost restore FILE` in its folder. This also works in an empty folder on a new computer.

Library files in a backup are only added if they are missing. What was there before goes to a folder that starts with `before-restore-`, inside `data`. The Backup page can go back to it or delete it.

If the power fails in the middle, start the outpost again. It carries on where it stopped.

## Move it to another computer

1. Make a backup, with the library files if the new computer does not have them. Then stop the old one.
2. Start OpenOutpost on the new computer, sign in with the password it shows, and restore the backup there. The two can have different systems.

People stay signed in, and other outposts still recognise it. Do not keep running both, because they would sign as the same outpost.

Drives formatted as FAT32 cannot hold files over 4 GB, which many archives are. Use exFAT to move between systems.

## Update it

**From a parcel.** Under Duties, **Other outposts**, agree to new versions from an outpost you trust. When one arrives, press **Install and restart**.

**By hand.** Stop the outpost, replace the program and start it again. Keep the old file until you know the new one works.

**Go back.** After an update from a parcel, the old program is next to the new one, with `.old` at the end of its name. Stop the outpost, remove `.old` from that name so that it replaces the new one, and start it. If the new version changed something in `data`, the old one may not understand it, so make a backup before updating.

## When something is wrong

| What you see | What to do |
| --- | --- |
| Nobody knows the operator password | Stop the outpost, run `openoutpost password` in the same folder, and start it again |
| `address already in use` | It is already running, or something else uses the port. Choose another with `-http :8090 -https :8444` |
| It opens on the computer itself, but not on phones | Check that both are on the same Wi-Fi, then allow OpenOutpost in the firewall. Some guest networks keep devices apart. |
| `outpost.local` does not open | Use the number address it prints at the start. Some networks and older Android versions do not support these names. |
| It started empty | It was started from another folder. Start it where `data` is, or name the folder with `-data`. |
| An archive does not open or looks damaged | Run `openoutpost check`. It compares every library file with its recorded checksum. |
| Search is odd or fails | Delete `data/index` and build the indexes again under Library content |
| The drive is full | Remove archives under Library content, delete other files in `data/library` yourself, and look for old parcels in `data/incoming` |
| It stops after a power cut | Start it from a terminal and read the message. Take the file it names from a [backup](#back-it-up), or restore all of it. |
| Certificate warnings on every device | The clock may be wrong. A Raspberry Pi has no clock battery, so set the time after a power cut, under Duties, **This computer**. |

`data/community/log.jsonl` holds every contribution as readable text, one per line. If all else fails, any text editor can open it.
