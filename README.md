<img src="docs/images/logo.svg" alt="OpenOutpost" width="420">

An offline knowledge hub for when the Internet is gone. Run it on almost any computer, and everyone in range can read its library, use its board, and take copies away with them.

![The front page of an outpost set up for a sample town](docs/images/home.png)

- **One file, nothing to install.** The web interface and every library are inside the program. There is no database or runtime to set up.
- **Library.** Reads [Kiwix](https://kiwix.org) ZIM archives (Wikipedia, medical wikis, repair guides), Markdown, PDF, video and audio. Operators can download Wikipedia and other essentials from inside the site, with sizes shown before anything is fetched.
- **Search inside everything.** Build an index to search every word at once, or save the space and let visitors run a slower deep search.
- **Clear origins.** Every page says whether it is a backup, was added by the operator, or came from the community. Checksums catch changed files.
- **Board and community pages.** Anyone can contribute without an account. Posts can have pictures, which are made small unless someone needs the full detail. Operators can pin, endorse, hide and remove. PGP signatures are optional.
- **Directory and job board.** White and yellow pages, and work wanted and offered. Both are plugins, so they can be turned off.
- **Your own name on it.** Towns, clinics and clubs can add their seal, colour and official contacts.
- **Works out of range.** Save pages in the browser, or download them as a web page, e-book or plain text, with or without pictures. A .zip adds video and sound.
- **E-ink view** for e-readers, without needing scripts.
- **Plugins** in plain JavaScript, written with nothing but a text editor. See [docs/PLUGINS.md](docs/PLUGINS.md).
- **HTTP API** for apps on unusual devices. See [docs/API.md](docs/API.md).

| | |
| --- | --- |
| ![An archive article, marked as a backup copy with its source](docs/images/article.png) | ![Search results from inside articles](docs/images/search.png) |
| ![The directory of people, businesses and services](docs/images/directory.png) | ![Choosing what to download, with sizes and free space](docs/images/content.png) |
| ![The same outpost on an e-reader](docs/images/eink.png) | ![A community page with a picture, on a phone](docs/images/phone.png) |

## Run it

```
./build.sh
./openoutpost -library starter-library
```

Open http://localhost:8080. The operator password is printed the first time, and only then. `openoutpost help` lists the other commands.

To look around with something in it, run `./openoutpost demo` before starting. It adds a made-up town with posts, pictures, contacts and jobs. `./openoutpost demo remove` takes it all away and leaves anything real.

## Fill the library

Sign in as operator and open **Library content**. Pick a set that fits your drive, or tick items one by one. Downloads can be paused, continue after a restart, and are checked against the publisher's checksums.

| Set | Download | Fits |
| --- | --- | --- |
| Bare essentials | 0.9 GB | A 2 GB card or an old phone |
| Solid start | 7 GB | A 16 GB card |
| Town library, with all of Wikipedia's text | 72 GB | A 128 GB drive |
| Everything listed, with Wikipedia's pictures | 152 GB | A 256 GB drive |

On a machine without a screen, `openoutpost get` lists the same choices and `openoutpost get small` downloads a set. You can also copy files into the library folder yourself.

Search indexes are optional and add up to about 1.2 KB per article. Build them from the same page, or with `openoutpost index`.

Everything it saves goes in `data/`. Back up that folder and you have backed up the outpost.

| Path | Contents |
| --- | --- |
| `data/library/` | Reference files. Each folder is a shelf. |
| `data/library/sources.json` | Where files came from, and their checksums |
| `data/community/log.jsonl` | Every contribution, as readable text |
| `data/community/images/` | Contributed pictures |
| `data/index/` | Search indexes. Safe to delete. |
| `data/branding/` | The outpost's seal or logo |
| `data/plugins/`, `data/plugin-data/` | Plugins and what they store |
| `data/kit/` | Copies of OpenOutpost for others to download |
| `data/certs/` | The outpost's certificate authority. Keep `ca.key` private. |
| `data/config.json` | Name, contacts, password hash, enabled plugins |

To use files on another drive, pass `-library /path/to/files`.

## Rebuild it without the Internet

All libraries are in `vendor/`, so Go is the only thing needed to build. To prepare for losing that too, put the [Go archives](https://go.dev/dl/) for your machines in `toolchain/` and run:

```
./build.sh kit
```

Copy `dist/` to `data/kit/`. The outpost then offers programs for 15 platforms, its source and the Go toolchain to anyone who visits "Start another outpost".

## Offline use in browsers needs HTTPS

Browsers only allow offline web apps on secure sites, and public certificates need the Internet. OpenOutpost makes its own certificate authority, limited to its own names and private network addresses. Visitors who want the app accept it once, following the steps on "Take it with you". Everyone else can use the downloads, which need no setup.

## Security

- The plain HTTP address is not encrypted. Operators should sign in over HTTPS or on the outpost itself.
- Archive pages are stripped of scripts. The original layout opens in a sandbox that cannot act as the visitor.
- Plugins are limited by permission and running time, but not by memory. Only turn on plugins you trust.
- Where and when a photo was taken, and other details hidden in it, are removed when it is uploaded.
- The outpost only contacts the Internet when an operator starts a download or searches Kiwix. Kiwix sends large files through mirror sites run by others, so the checksum comes from Kiwix itself.
- Checksums show that a file has not changed since it was recorded. They do not show that it was right to begin with.

## Known limits

- A deep search reads every article, so it is slow on large archives. An index avoids that, but building one needs about 300 MB of memory. On a small computer, build it elsewhere with `openoutpost index` and copy the `data/index/` folder over.
- A PGP signature covers the words of a contribution, not its pictures.
- Pictures can be JPEG, PNG or GIF. Browsers with scripts turned on convert other kinds first.
- Web page and e-book downloads hold up to 30 MB of pictures. The .zip has no limit.
- Many e-readers cannot show the WebP pictures that Kiwix archives use.
- Two outposts cannot yet exchange contributions.

## License

OpenOutpost is under the [MIT license](LICENSE). The libraries in `vendor/` keep their own licenses. `./build.sh all` and `./build.sh kit` collect them in `dist/LICENSES.txt`, which should travel with the programs. Library content, such as Wikipedia archives, has its own terms.
