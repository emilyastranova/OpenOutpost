# Linux from the start

Many outposts run on Linux, such as a Raspberry Pi. You steer it by typing commands in a terminal. These are the ones that you need most.

## Get to a terminal

- **At the computer:** open the program called Terminal, or log in on the black screen.
- **From another computer:** `ssh name@192.168.1.20`, with your user name and its address. This works from Linux, Mac and Windows 10 or later. SSH must be turned on there first.

Type a command and press Enter. Capital letters matter. The Tab key completes names, the up arrow brings back earlier commands, and Ctrl with C stops what is running.

## Look around

| Command | What it does |
| --- | --- |
| `pwd` | Shows which folder you are in |
| `ls -l` | Lists what is in it |
| `cd data` | Goes into the folder `data` |
| `cd ..` | Goes one folder up |
| `less notes.txt` | Shows a file. Leave with `q` |
| `nano notes.txt` | Edits a file. Save with Ctrl and O, leave with Ctrl and X |
| `man ls` | Explains a command. Leave with `q` |

`/` is the top of everything. `~` is your own folder. Drives that you plug in often appear under `/media` or `/run/media`.

## Copy, move and delete

| Command | What it does |
| --- | --- |
| `cp -a data /media/backup/` | Copies a folder with everything in it |
| `mv old.txt new.txt` | Moves or renames |
| `mkdir photos` | Makes a folder |
| `rm notes.txt` | Deletes a file, for good. There is no trash |
| `rm -r photos` | Deletes a folder and everything in it |

Read a line with `rm` twice before you press Enter. Look with `ls` first at what you are about to delete.

## Who may do what

Every file belongs to someone. `ls -l` shows who, and what they may do: `r` read, `w` write, `x` run.

- `chmod +x openoutpost` allows a file to be run as a program.
- `sudo` in front of a command runs it as the administrator, who may do anything. Use it only when a command needs it, and never for one that you do not understand.

## Is the computer well

| Command | What it shows |
| --- | --- |
| `df -h` | Space left on each drive |
| `du -sh *` | What takes up the space here |
| `free -h` | Memory |
| `top` | What is busy. Leave with `q` |
| `ip address` | Network addresses |
| `date` | The clock. Certificates fail if it is wrong |
| `sudo dmesg` | Messages about drives and other hardware |
| `uptime` | How long it has been running |

Set the clock with `sudo date -s "2027-01-31 14:05"`. A Raspberry Pi before model 5 has no clock of its own, and even model 5 needs a battery to keep the time when it is off.

Turn a computer off with `sudo poweroff`, and wait until the lights stop. Pulling the plug can damage the files.

## Programs that start by themselves

Most systems use `systemd` for this. For a service called `openoutpost`:

| Command | What it does |
| --- | --- |
| `systemctl status openoutpost` | Is it running? |
| `sudo systemctl restart openoutpost` | Starts it again |
| `sudo systemctl enable openoutpost` | Starts it whenever the computer starts |
| `journalctl -u openoutpost -e` | Shows its latest messages |

[Looking after an outpost](../MAINTAINING.md) shows how to make this service.

## When something fails

1. Read the message, all of it. It often names the file or the cause.
2. "Permission denied": the file belongs to someone else, or is not marked to run.
3. "No such file or directory": check the spelling and where you are, with `pwd` and `ls`.
4. "No space left on device": look with `df -h`, then find what is large with `du -sh *`.
5. "Read-only file system": the drive may be failing. Copy what matters to another one now.

Write down what you changed. The next person will thank you.

## Learn more

The library may have the **Linux manual pages**, the **ArchWiki** and **Unix & Linux Q&A**. The ArchWiki is written for one kind of Linux, but most of it is true for the others. A librarian can add them under **Library content**, while there is Internet.
