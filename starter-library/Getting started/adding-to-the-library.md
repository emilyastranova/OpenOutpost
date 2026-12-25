---
title: Adding to the library
---
This page is for the operator.

## Download while you have Internet

Sign in, then open [Library content](/operator/content). It suggests Wikipedia, medical guides and more, and shows how much space they need. The same page can build search indexes, so people can find words inside articles.

## Add your own files

Copy files into the library folder, then open [Operator](/operator) and choose "Scan for new files". Each folder becomes a shelf.

| File | What happens |
| --- | --- |
| `.zim` | Opened as an archive. Kiwix publishes these for Wikipedia, medical wikis, repair guides and more. |
| `.md`, `.txt` | Shown as pages and searched in full. |
| `.pdf`, `.epub` | Listed, to open or download. |
| `.mp4`, `.webm`, `.mp3` | Played in the browser. MP4 works on the most devices. |

## Record where files came from

Without a recorded source, a file is labelled "Outpost". To mark it as a backup and remember its checksum, run:

```
openoutpost source data/library/Medical/guide.pdf https://example.org/guide.pdf
```

The outpost then warns readers if the file ever changes. Run `openoutpost check` to test everything, including archives.
