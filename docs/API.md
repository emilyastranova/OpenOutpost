# HTTP API, version 1

For apps on devices that need their own software, such as a reMarkable or a jailbroken Kindle. The base address is `http://OUTPOST:8080/api/v1/`. Reading needs no key, and answers are JSON unless noted. Within version 1, fields may be added but not changed or removed.

Errors have a matching HTTP status and look like `{"error": "add a title"}`.

## Which outpost is this?

Different outposts can have the same address. Every answer has an `X-Outpost` header with the short ID of the outpost that gave it. If you keep anything between visits, file it under that ID.

Send the same header with a request to make sure it reaches the right outpost. Any other one answers 409 and does nothing. Do this for everything you send later.

To leave out what came from certain outposts, send their codes in an `X-Hide` header, with dots between them.

## Reading

| Address | Returns |
| --- | --- |
| `GET status` | `name`, `handle` (what follows the `@` in usernames from here), `about` (what it is for), `outpost` (a short ID), `address` (one that no other outpost has, or empty), `version`, `api`, `app` (changes when pages and scripts do), `time`, `cursor`, `pulse` (differs when anything that pages show may have changed, so ask for this often and for the rest only then), `space` with the bytes that are `free` for more and the `total` of the drive, if known |
| `GET library` | `documents` and `archives`. `collection` is the ID of the collection a document is in, if any. `class` is where the library shows it: `books`, `documents`, `pages`, `videos`, `sound`, `pictures` or `files`. Where a file says so, there are also `author`, `isbn`, `subjects`, `series`, `publisher`, `published` and `summary` |
| `GET docs/PATH` | A library page, or details of a file |
| `GET articles/ARCHIVE/NS/PATH` | An archive article |
| `GET search?q=WORDS&limit=20` | `results`. Each has an `api` address that fetches it. Add `&deep=1` for a [deep search](#deep-search). |
| `GET posts?limit=50` | Board posts, newest first |
| `GET posts/ID` | A post with `replies`, a community page, or a collection with the IDs of its `pages` and the paths of its `files`. `reactions` says how many there are of each kind, such as `{"like": 3}` |
| `GET pages` | Community pages |
| `GET keys` | PGP public keys, and whether someone at the outpost has confirmed them |
| `GET changes?since=CURSOR` | What is new. See below. |
| `GET people` | People to mention, latest writers first, up to 300: `handle` (what to type after the `@`), `name`, `url` and `picture`. Whoever has an account but wrote nothing is not listed. `?q=ann` finds the one person here with exactly that username. |
| `GET news` | What the What's new page lists, newest first: `key`, `version`, `kind`, `title`, `url`, `changed` (when it was added or arrived here) and `from`, if it came from another outpost. `mine` is there if the person asking is signed in and wrote it, and `you` if it mentions them. Anything else is unread if you have not seen that `key` with that `version`. Send `If-None-Match` to ask again cheaply. With an operator's cookie it also lists parcels that wait, and for people who chose to see unconfirmed news, that too. |
| `GET packs` | Sets of page addresses for offline copies. In `pages`, each address has a `version` that changes with the page, and `time`, `category` and `keep` for deciding what to store. |
| `GET bulletins` | Official notices, from here and from trusted outposts |
| `GET places` | Places on the map, as GeoJSON |
| `GET apps` | Installers on the app shelf |
| `GET outposts` | This outpost's `name`, `handle`, `about`, `key` and `code`, and the others it knows |
| `GET parcel` | A [parcel](#parcels) |

Files are at `/files/PATH`, and support range requests for resuming and seeking.

Posts, replies and pages with pictures have `images`. Each has `url`, `caption`, `width`, `height` and `bytes`, plus `full_url` and `full_bytes` if the full-size version was kept.

### Deep search

This also reads the articles of archives that have no index. It runs in the background, so ask again every few seconds with the same words while `running` is true. `percent` shows how far it is, and `results` grows as it goes. If `busy` is true, too many others are running and yours has not started. `partial` means it stopped early. A search stops two minutes after anyone last asked about it.

### Choosing a format

`docs`, `articles` and `posts/ID` accept `?format=`:

- `json` (default): `title`, `html`, `text`, `provenance`, and `markdown` where it exists
- `text`: plain text. The first line states the origin.
- `html`: one page with no outside files

For ready-made files, `/export?what=WHAT&format=FORMAT` takes a pack ID, `doc:PATH`, `post:ID` or `page:ID`, and `html`, `epub`, `txt` or `zip`. Add `&pictures=1` to include pictures in `html` and `epub`. A `zip` always has everything, including files, video and sound. Whole archives are at `/archive/NAME.zim`.

## Provenance

Everything readable has a `provenance` object. **Show it to the reader.**

| Field | Meaning |
| --- | --- |
| `kind` | `source` (backup of something published elsewhere), `outpost` (added by the outpost) or `community` |
| `origin`, `retrieved`, `license` | For backups |
| `integrity` | `verified`, `changed` or `checking`. Missing if no checksum was recorded. |
| `author`, `endorsed` | For community items |
| `user`, `pronouns` | The username and pronouns of an author with an account. `author` is the name to show. |
| `handle` | `username@outpost`, if that account is at another outpost. Show it next to the name. |
| `guest` | `true` if the author was not signed in, so the name could be anyone's. Say so next to the name. |
| `signature` | `signed` (valid, but the key's owner is unconfirmed) or `vouched` (someone there confirmed the owner) |
| `fingerprint` | The signing key |

## Keeping a copy up to date

1. Call `changes?since=0`. Store `items` by `id`, and keep `cursor`.
2. Later, call `changes?since=CURSOR`. Replace items that appear again, and delete every ID in `removed`.

## Posting

```
curl http://OUTPOST:8080/api/v1/posts -H 'Content-Type: application/json' \
  -d '{"title": "Well is dry", "body": "Use the one by the school.", "author": "Sam", "category": "notice"}'
```

| Field | |
| --- | --- |
| `kind` | `post` (default), `reply`, `page`, `collection` or `place` |
| `title` | Needed for posts and pages, up to 140 characters |
| `body` | Markdown, or a clearsigned PGP message. For signed posts and pages, the first signed line is the title. |
| `author` | Optional. Names that belong to an account are refused. |
| `category` | Posts: `news`, `notice`, `need`, `offer` or `note`. Places: `water`, `food`, `health`, `shelter`, `power`, `radio`, `meeting`, `outpost`, `hazard`, `closed` or `other`. Places with a `line`: `walk`, `bike`, `horse`, `drive`, `boat` or `closed`. |
| `lat`, `lon` | Places: the position in degrees |
| `line` | Places: the course of a trail or route, as an [encoded polyline](https://developers.google.com/maps/documentation/utilities/polylinealgorithm) with five decimals. Spaces divide separate parts. `lat` and `lon` are then taken from its start. Lines over 2,000 points are thinned out. |
| `days` | Places: how long to show it, if not for good |
| `parent` | Replies: the post's ID. Pages: the ID of the collection it goes in. When changing a page, leave it out to keep the page where it is, or send `none` to take it out. |
| `adding` | Collections: `helpers` if only the person who started it and their helpers may add pages. Everyone may otherwise. |
| `replaces` | The ID of the one being changed. Send everything it should have, not only what is new. Only the author can change a post or reply, and the answer is the same post with its new text. `edited` says when it last changed, and `history_url` is a page with every version. |
| `code` | The code for changing it, with `replaces` |
| `images` | Up to 6 pictures, as `[{"id": "...", "caption": "..."}]` |
| `ref`, `proof`, `written` | For apps that may send the same thing twice, such as after a lost answer. `ref` is 32 random hexadecimal digits and decides the ID, `proof` stands for a code that the app chose itself, and `written` says when it was written, in seconds. See [Notes](CARRYING.md#notes). If it is there already, the answer has status 200 and `known`, and `differs` if its text is not the same. With `owned`, the code of the app works. |
| `brought` | `true` if someone else wrote it. It is then posted as a guest's, and the answer only has `ref`, `title`, `url` and `known`. |

The answer is the new item, with status 201. If it has a `code`, show it to the person and ask them to write it down. It is the only way for a guest to change the item later, and it is not given again. If the status is 429, wait and try again.

`POST preview` with `{"body": "…"}` answers with the `html` that text would have, and keeps nothing. In posts a new line stays a new line, `#` becomes a second-level heading, and pictures from other sites become links.

Requests with an account's cookie post under that account, and get no code. A steward can turn guests away. `status` then has `"guests": false`, and posting needs an account.

To add pictures, send each file first, then use the `id` from the answer:

```
curl http://OUTPOST:8080/api/v1/images -H 'Content-Type: image/jpeg' --data-binary @map.jpg
```

JPEG, PNG and GIF work, up to 40 MB. The outpost keeps a copy of at most 1600 pixels. Add `?quality=full` to keep the original as well, for maps and documents. Pictures that are not used in a post within a day are deleted.

Before signing, register a key with `POST keys` and `{"public_key": "-----BEGIN PGP..."}`.

## Maps

Maps are `.pmtiles` files in the library, and can be fetched whole from `/files/PATH`. Single tiles are at `/maps/tiles/VERSION/Z/X/Y/PATH`, as gzipped Mapbox vector tiles in the [Protomaps layout](https://docs.protomaps.com/basemaps/layers). `VERSION` can be any word and only serves to refresh caches. Places and routes are also at `/maps/places.gpx`, and a single one at `/maps/gpx/ID`.

## Parcels

An app can carry news between outposts. [CARRYING.md](CARRYING.md) describes the format.

- `GET parcel` packs one. Add `for=KEY` for an outpost listed in `outposts`, to leave out what it already has, and `pictures=1` for pictures. `since=NUMBER` leaves out posts and pages that had not changed after that `cursor`.
- `POST parcels?runner=NAME` delivers one, with the file as the body. A page from another address may do this too, and then cookies do not count. The answer counts what was `added`, `updated`, `withdrawn`, `known`, `refused` and `waiting`. `trust` says whether the operator trusts the sender, and `held` is true if the parcel waits for the operator. `posted` lists what people wrote out of range: each with `ref`, `title`, and `url`, `known` or `error`.
