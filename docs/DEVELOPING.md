# Changing OpenOutpost

You can repair, change and rebuild OpenOutpost on Windows, Mac or Linux with no Internet. For small additions, a [plugin](PLUGINS.md) is easier and needs only a text editor.

New to code? [First steps in code](basics/CODE.md) starts from nothing. There are lessons on [Linux](basics/LINUX.md) and [networks](basics/NETWORKS.md) too.

## Get the dev kit

1. Open **Dev kit and guides** under **More** at an outpost, and download the dev kit for your computer.
2. Unpack it. On Windows, right-click it and choose **Extract All**. On Mac and Linux, `tar -xf` and its name.
3. Run the setup, which unpacks Go, checks the files and builds OpenOutpost once:

| | Set up, once | Start working |
| --- | --- | --- |
| Windows 10 or later | Double-click `setup.cmd` | Double-click `shell.cmd` |
| Mac, Linux | `sh setup.sh` | `sh shell.sh` |

It has the source code, all libraries, Go and these guides. Nothing is installed outside the folder. You also need a text editor, and any will do.

On a Mac, if setup says a file cannot be opened, run `xattr -dr com.apple.quarantine .` in the folder first.

## Build, run and test

Run these in the window that `shell` opens:

| | Windows | Mac, Linux |
| --- | --- | --- |
| Build | `build` | `sh build.sh` |
| Run with separate data | `openoutpost -data test-data` | `./openoutpost -data test-data` |
| Test everything | `go test ./...` | `go test ./...` |
| Look for mistakes | `go vet ./...` | `go vet ./...` |

Never try a change on an outpost's real `data` folder. To have something to look at, run `openoutpost demo -data test-data` first.

Pages, styles and scripts are built into the program, so build again after changing them.

`go doc` explains any part of Go or the libraries, for example `go doc net/http.Server`. The language itself is described in `go/doc/go_spec.html`.

## Where things are

| Path | Contents |
| --- | --- |
| `cmd/openoutpost/` | The command line |
| `internal/server/` | Pages, forms and the HTTP API. `server.go` lists every address. |
| `internal/store/` | Posts and pages, kept as a text file that only grows |
| `internal/accounts/` | People, passwords and passkeys |
| `internal/carry/` | Parcels and signatures |
| `internal/link/`, `meshcore/`, `line/`, `serial/`, `sound/` | Links between outposts, and the ways they can go |
| `internal/library/`, `zim/`, `search/`, `tiles/` | Reference files, archives, search and maps |
| `internal/plugins/` | What plugins can do |
| `internal/self/`, `names/` | What Android does differently: how programs start, and looking up Internet names |
| `internal/clean/` | Makes HTML from elsewhere safe |
| `web/templates/`, `web/static/` | Pages, styles and scripts |
| `plugins/` | The plugins that come with OpenOutpost |
| `docs/` | These guides |
| `vendor/` | Libraries. Do not change them. |
| `tools/build/` | Builds programs and kits |
| `.github/workflows/` | Tests and releases on GitHub |

Some rules keep it working on old and small devices:

- Every page works without scripts, and in the e-ink view.
- Nothing is loaded from the Internet.
- No new libraries, unless there is no other way.
- Text from people or other outposts goes through `internal/clean`.
- Keep reading old data. Add fields instead of changing what they mean.

## Make a kit

A kit is what an outpost needs to hand on OpenOutpost: programs for 16 kinds of computer, the source, and Go for Windows, Mac and Linux. Any one computer can make all of it.

1. Run `sh build.sh kit`, or `build kit` on Windows.
2. Copy what is inside `dist/` to `data/kit/` at the outpost.

The first time, this also rebuilds Go for the other systems from the source that comes with it, which can take half an hour. The results are kept in `toolchain/`. For Windows and Linux they are exactly the files on go.dev. For Mac they lack Apple's signature. You can also put [archives from go.dev](https://go.dev/dl/) there yourself.

A whole kit is about 900 MB. When packing a parcel, tick **OpenOutpost and the dev kit** to carry it to another outpost.

## Check a program you were given

The same source and version of Go always give exactly the same program. To see if a shared program was really made from this source, build it yourself with `sh build.sh all`, or `build all` on Windows, and compare `dist/SHA256SUMS` with the one from the kit.

## Pass on a change

Give the new version a number of its own. Outposts tell versions apart by it.

```
VERSION=0.1.2 sh build.sh kit
```

On Windows, run `set VERSION=0.1.2` first, then `build kit`.

Copy `dist/` to `data/kit/` at your outpost and carry it from there. The other outposts must have agreed to new versions from you, and nothing is installed until they press the button.

If you have Git, `openoutpost-VERSION-history.bundle` in the kit holds the project's history. `git clone` it like any address, commit your changes, and give others a bundle made with `git bundle create my-changes.bundle HEAD`.

## Make a release on GitHub

This part needs the Internet, and the right to push to the project. GitHub tests every change to `main` and every pull request by itself. For a release:

1. Change `version` in `tools/build/main.go`, such as to `0.2.0`, and commit it to `main`.
2. Tag that commit with a `v` in front, and push the tag:

```
git tag v0.2.0
git push origin v0.2.0
```

3. GitHub runs the tests, builds the programs for all 16 platforms and makes a draft under **Releases**. Nobody else sees it yet.
4. Read the draft, say at the top what is new, and press **Publish release**.

A tag that does not match the version, or is not on `main`, is refused. A version with a dash, such as `0.2.0-beta1`, is marked as a pre-release.

A release has the programs, the source, the history and the checksums. It leaves out Go, which is on go.dev. To take a release to an outpost, copy its files to `data/kit/`. For the whole dev kit, run `sh build.sh kit` instead.
