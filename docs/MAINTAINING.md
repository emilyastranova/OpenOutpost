# Looking after an outpost

This guide needs no Internet. It is inside every outpost, under **Dev kit and guides** at the foot of each page.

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

```
chmod +x openoutpost
./openoutpost
```

`uname -m` tells which file you need: `x86_64` is amd64, `aarch64` is arm64, and `armv6l` or `armv7l` is arm.

### Android

There is no app yet, but the program runs in [Termux](https://termux.dev). Use 0.1.1 or newer, as 0.1.0 only shows its help there. In Termux, with the file in Downloads:

```
termux-setup-storage
cp ~/storage/downloads/openoutpost-0.1.1-android-arm64 ~/openoutpost
chmod +x ~/openoutpost
./openoutpost
```

The copy is needed, because Android does not run programs from Downloads. `outpost.local` may not work, so use the number address that it prints. Android can stop it in the background: run `termux-wake-lock` first, and turn off battery saving for Termux.

## Start it with the computer

### Linux

Save this as `/etc/systemd/system/openoutpost.service`, with your own user name and folder:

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

## Back it up

**In the app.** Under Operator, **Backup**, press **Download a backup**. The outpost keeps running. Give the file a password, because it holds the key the outpost signs with, its certificate key and everyone's accounts. Write the password down. Without it nobody can open the file.

A backup holds everything that cannot be replaced: posts, pages, pictures, accounts, settings and plugins. It leaves out the library unless you tick it. Search indexes, the dev kit and waiting parcels are never inside.

**By itself, every night.** The same as a command, which also works while the outpost runs. The password is the first line of a file that only you can read:

```
openoutpost backup -secret password.txt /media/usb/outpost.backup.zip.gpg
```

On Linux, `crontab -e` and a line that starts with `0 3 * * *` run it at three every night. Go to the outpost's folder first, or name the data folder with `-data`. Use a different file name for each day of the week, so that a mistake does not replace your only good backup.

Keep a copy in another building. Try restoring one on another computer before you need it.

**Without OpenOutpost.** The file is an ordinary zip. With a password, `gpg -d FILE > backup.zip` opens it first. You can also stop the outpost and copy the whole `data` folder.

## Restore a backup

**In the app.** Under Operator, **Backup**, choose the file. It is checked first, and you see which outpost it is and from when. Nothing changes until you press **Restore and restart**. Afterwards, the passwords are the ones from then.

**By command.** Stop the outpost, then run `openoutpost restore FILE` in its folder. This also works in an empty folder on a new computer.

Library files in a backup are only added if they are missing. What was there before goes to a folder that starts with `before-restore-`, inside `data`. The Backup page can go back to it or delete it.

If the power fails in the middle, start the outpost again. It carries on where it stopped.

## Move it to another computer

1. Make a backup, with the library files if the new computer does not have them. Then stop the old one.
2. Start OpenOutpost on the new computer, sign in with the password it shows, and restore the backup there. The two can have different systems.

People stay signed in, and other outposts still recognise it. Do not keep running both, because they would sign as the same outpost.

Drives formatted as FAT32 cannot hold files over 4 GB, which many archives are. Use exFAT to move between systems.

## Update it

**From a parcel.** Under Operator, **Other outposts**, agree to new versions from an outpost you trust. When one arrives, press **Install and restart**.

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
| Certificate warnings on every device | The clock may be wrong. A Raspberry Pi has no clock battery, so set the time after a power cut. |

`data/community/log.jsonl` holds every contribution as readable text, one per line. If all else fails, any text editor can open it.
