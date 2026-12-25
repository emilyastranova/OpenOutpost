# Writing plugins

A plugin is a folder with two files. No build step or tools are needed.

```
data/plugins/hello/
  plugin.json
  main.js
  assets/        optional images and CSS, served at /x/hello/assets/
```

`openoutpost plugin hello` creates one to start from. Turn it on from the operator page. After editing, turn it off and on again to reload it. The plugins that come with OpenOutpost are inside the program, and their source is in `plugins/`. `plugins/jobs` is a good one to read first. A folder in `data/plugins/` with the same name as one of them takes its place.

## plugin.json

```json
{
  "id": "hello",
  "name": "Hello",
  "version": "0.1.0",
  "description": "Shown to the operator.",
  "api": 1,
  "permissions": ["storage"]
}
```

`id` must match the folder name. `api` is the plugin API version, currently 1.

| Permission | Allows |
| --- | --- |
| `storage` | `outpost.storage` |
| `accounts` | `req.user` and `outpost.owner`, so people can own what they add |
| `board.read` | `outpost.board.list`, the `post.created` event |
| `board.write` | `outpost.board.create` |
| `library.search` | `outpost.library.search` |
| `search.provide` | `outpost.search.provide` |
| `news.provide` | `outpost.news` and `outpost.upcoming`, for the What's new page and Coming up |
| `map.read` | `outpost.places`, the names of places on the map |
| `share` | `outpost.share`, which sends entries to other outposts and reads theirs |
| `browser.scripts` | Serving `.js` files from `assets/`. They can do anything a visitor can, including an operator. |

## Pages

```js
outpost.page("/", { title: "Hello", nav: true }, function (req) {
  return "<h1>Hello</h1>";
});
```

The address is `/x/<id>` plus the path. `nav: true` adds it to the site menu. `offline: true` lists it on the Offline page, so people can save and download it. With `also: fn`, a function that returns `[{path, version, time}]`, further pages such as single entries are saved along with it. Change `version` when the page changes. Paths match exactly.

`req` has `method` ("GET" or "POST"), `path`, `query`, `form`, `body` (for JSON posts), `operator` (true if an operator is signed in), `user` (with `accounts`: the account signed in, or null, with `id`, `username`, the `name` to show, `pronouns`, `picture` (an address, or "") and `contact`, the first way to reach them), `download` (true if the page is going into a file, so forms are no use), and `from` and `to` (with `download`, the dates to include, in milliseconds, or 0 for no limit).

Return a string of HTML, shown inside the site layout, or an object:

| Field | Effect |
| --- | --- |
| `html`, `title` | A page with its own title |
| `redirect` | Go to another path in this plugin |
| `json` | A JSON answer |
| `text` | A plain text answer |
| `status` | An HTTP status code |
| `download` | A file name. With `text`, the visitor gets a file to save. Names ending in `.ics` open in calendar apps. |

**Escape anything a person typed** with `outpost.escape(text)`. Inline scripts and styles are blocked. Use plain HTML, and the site's own look applies, including the e-ink view. Useful classes: `form`, `list`, `item`, `meta`, `hint`, `error`, `button`, `code`.

## Who can change what

Anyone can send your plugin a form, whatever buttons you show. Check every change. With the `accounts` permission, `outpost.owner` does this for accounts and guests alike. It keeps what it needs in the entry itself, so save the entry afterwards.

```js
var own = outpost.owner, code = own.claim(req, entry);   // when adding
return "<h1>Added</h1>" + own.receipt(code, "the entry");

if (!own.may(req, entry)) error = own.refusal(entry);    // when changing
```

| | |
| --- | --- |
| `claim(req, x)` | Makes whoever sent the form the owner. Returns a code for guests, and "" for others. |
| `receipt(code, what)` | HTML that tells them how to change it later. The code cannot be shown again. |
| `may(req, x)` | Whether they may change it: the operator, the owner, a helper, or the right `code` in the form |
| `controls(req, x)` | The same without helpers, for removing it |
| `possible(req, x)` | Whether to show a form for changing it at all. Guests see it once they enter their code on the page `/code`. |
| `field(req, x)` | An input for the code, if this visitor sent one with the form. Usually "". |
| `only(x)` | A line for everyone else, saying who can change it |
| `settings(req, x)`, `save(req, x)` | A form for choosing helpers, and what applies it when `req.form.action` is `"owner"`. `save` returns an error or "". |
| `keep(from, to)` | Copies the owner when you replace an entry with a new object |
| `label(x, name)` | The name to show, with guests marked. This is text, so escape it. |
| `person(x, name, plain)` | The same as HTML, with pronouns and a link to their page. Pass `true` for no link, as in downloads. |
| `nameError(req, name)` | An error if a guest typed the name of an account |
| `open(x)` | A copy without owner, helpers and code. Use it for JSON answers and for sharing. |
| `list(fn)` | `fn(id)` returns what an account has added, as `{title, path, snippet}`, for their account page |

## Everything else

| Call | Result |
| --- | --- |
| `outpost.storage.get(key, fallback)` | A stored value |
| `outpost.storage.set(key, value)` | Stores anything JSON can hold, up to 8 MB in total |
| `outpost.storage.remove(key)`, `outpost.storage.keys()` | |
| `outpost.board.list(limit)` | Recent posts: `id`, `title`, `text`, `author`, `category`, `time`, `url`, `provenance` |
| `outpost.board.create({title, body, category})` | Posts under the plugin's name and returns the ID. `body` is Markdown. |
| `outpost.library.search(query, limit)` | Results with `title`, `url`, `snippet`, `in`, `provenance` |
| `outpost.search.provide(fn)` | `fn(query)` returns `[{title, path, snippet}]` to add to site search |
| `outpost.on("post.created", fn)` | Called after someone posts. Plugin posts do not trigger it. |
| `outpost.share.provide(fn)` | `fn()` returns `[{id, data, time}]`, the entries that may travel to other outposts. An entry that is no longer returned is taken back there too. |
| `outpost.share.others()` | Entries from the same plugin elsewhere, as `[{id, data, from, code, trusted, via, time, received}]`. Always show `from`, and say so if `trusted` is false. |
| `outpost.news.provide(fn)` | `fn()` returns `[{id, title, path, changed, kind, text, html, from, trusted}]` for the What's new page. `changed` is in milliseconds: when it was added, or `received` for entries from elsewhere. `html` is what people read there, so escape it. An entry becomes unread again when its words change. |
| `outpost.upcoming.provide(fn)` | `fn()` returns `[{title, path, day, text}]`, with `day` like `2026-12-25`, for Coming up on the front page |
| `outpost.places()` | Places on the map, as `[{name, url}]` |
| `outpost.asset(name)` | The text of a file in `assets/` |
| `outpost.token()` | A random code that is easy to write down, such as `k7m2p-x9wtd` |
| `outpost.hash(text)` | A fingerprint of a code. Store this instead of the code itself. |
| `outpost.markdown(text)` | Safe HTML from Markdown. A new line stays a new line, `#` becomes a second-level heading, and pictures from other sites become links. |
| `outpost.markdownHelp` | A folded list of what can be typed. Put it after the label of a text box, and add `data-md` to the `textarea` to give it formatting buttons and a preview. |
| `outpost.escape(text)`, `outpost.url(path, query)`, `outpost.log(text)` | |

## Forms that work out of range

Add `data-later="event"` to a form, naming what it sends, and a script sends it in the background. Out of range it is kept on the device and sent on the next visit. The form then arrives with `later=1` and a random `once`. Answer with `json`: `{ok: true, title, url, message, code}`, or status 400 and `{error}`. The same form can arrive twice if the signal drops, so compare `once`. The calendar shows how. Without scripts it is an ordinary form.

To mark an entry as read when someone opens a page that shows it, put `data-news="x:<plugin id>:<entry id>"` on an element there.

## Sharing with other outposts

What a plugin shares goes along in every [parcel](CARRYING.md), signed by this outpost. Leave out anything private, such as owners and code hashes. `outpost.owner.open` does that. Treat what `others()` returns like something a stranger typed, even from a trusted outpost: check its type and escape it.

## Limits

- Each call may take up to 3 seconds. A plugin handles one call at a time.
- Language support is ES5 plus most of ES6. There is no `require`, `fetch` or `setTimeout`, and no access to files or the network.
- An error in one plugin shows a message on its page and is logged. The rest of the outpost keeps working.
