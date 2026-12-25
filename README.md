# OpenOutpost

An offline knowledge hub for when the Internet is gone. Run it on almost any computer, and everyone in range can read its library, use its board, and take copies away with them.

- **One file, nothing to install.** The web interface and every library are inside the program. There is no database or runtime to set up.
- **Library.** Reads [Kiwix](https://kiwix.org) ZIM archives (Wikipedia, medical wikis, repair guides), Markdown, PDF, video and audio.
- **Clear origins.** Every page says whether it is a backup, was added by the operator, or came from the community. Checksums catch changed files.
- **Board and community pages.** Anyone can contribute without an account. Operators can pin, endorse, hide and remove. PGP signatures are optional.
- **Works out of range.** Save pages in the browser, or download them as a web page, e-book or plain text.
- **E-ink view** for e-readers, without needing scripts.
- **Plugins** in plain JavaScript, written with nothing but a text editor. See [docs/PLUGINS.md](docs/PLUGINS.md).
- **HTTP API** for apps on unusual devices. See [docs/API.md](docs/API.md).

## Run it

```
./build.sh
./openoutpost -library starter-library
```

Open http://localhost:8080. The operator password is printed the first time, and only then. `openoutpost help` lists the other commands.

Everything it saves goes in `data/`. Back up that folder and you have backed up the outpost.

| Path | Contents |
| --- | --- |
| `data/library/` | Reference files. Each folder is a shelf. |
| `data/library/sources.json` | Where files came from, and their checksums |
| `data/community/log.jsonl` | Every contribution, as readable text |
| `data/plugins/`, `data/plugin-data/` | Plugins and what they store |
| `data/kit/` | Copies of OpenOutpost for others to download |
| `data/certs/` | The outpost's certificate authority. Keep `ca.key` private. |
| `data/config.json` | Name, password hash, enabled plugins |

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
- Checksums show that a file has not changed since it was recorded. They do not show that it was right to begin with.

## Known limits

- ZIM archives are searched by how titles begin. Everything else is searched in full.
- Contributions are text only.
- Downloads leave out pictures.
- Two outposts cannot yet exchange contributions.

## License

OpenOutpost is under the [MIT license](LICENSE). The libraries in `vendor/` keep their own licenses. `./build.sh all` and `./build.sh kit` collect them in `dist/LICENSES.txt`, which should travel with the programs. Library content, such as Wikipedia archives, has its own terms.
