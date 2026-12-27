# Writing plugins

A plugin is a folder with two files. No build step or tools are needed.

```
data/plugins/hello/
  plugin.json
  main.js
  assets/        optional images and CSS, served at /x/hello/assets/
```

`openoutpost plugin hello` creates one to start from. Turn it on under Duties, **Plugins**. After editing, press **Start again** there. Only that plugin restarts, never the outpost. The plugins that come with OpenOutpost are inside the program, and their source is in `plugins/`. `plugins/jobs` is a good one to read first. A folder in `data/plugins/` with the same name as one of them takes its place.

## Passing it on

Zip the folder, and any technician can add it under Duties, **Plugins**. Adding a zip file with the same `id` updates the plugin. It keeps what it stored, so read old data with care. If the new version does not start, the old one runs again, and **Back to** returns to it later. A version that asks for more permissions stays off until the operator agrees. **Download** makes a zip file of any plugin.

A zip file can have up to 500 files and 32 MB.

## plugin.json

```json
{
  "id": "hello",
  "name": "Hello",
  "version": "0.1.0",
  "description": "Shown to technicians.",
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
| `links` | `outpost.link`, which adds a kind of [link](LINKS.md) |
| `sound` | Links that use the speaker and microphone |
| `devices` | Links that use a serial port or a network address a liaison enters |
| `browser.scripts` | Serving `.js` files from `assets/`. They can do anything a visitor can, including someone on duty. |

## Pages

```js
outpost.page("/", { title: "Hello", nav: true }, function (req) {
  return "<h1>Hello</h1>";
});
```

The address is `/x/<id>` plus the path. `nav: true` adds it to the Apps page and to **More** in the menu. `offline: true` lists it on the Offline page, so people can save and download it. With `also: fn`, a function that returns `[{path, version, time}]`, further pages such as single entries are saved along with it. Change `version` when the page changes. `carry: "By sound"`, with `about: "…"`, lists the page under **Runner** as a way for runners to carry news. Use it instead of `nav` for that. The app keeps such pages for use out of range, as it does with those in the menu, and if the plugin adds a kind of link, the list shows whether one is on here. `keep: ["/add"]` names further pages that every device should have out of range, up to ten, such as a [form](#forms-that-work-out-of-range). They are stored on the device, so leave out what others who use it must not see. Paths match exactly.

`req` has `method` ("GET" or "POST"), `path`, `query`, `form`, `body` (for JSON posts), `operator` (true if a moderator is on duty, who may change any entry), `roles` (every [role](ROLES.md) they act with, such as `["librarian"]`), `user` (with `accounts`: the account signed in, or null, with `id`, `username`, the `name` to show, `pronouns`, `picture` (an address, or "") and `contact`, the first way to reach them), `download` (true if the page is going into a file, so forms are no use), and `from` and `to` (with `download`, the dates to include, in milliseconds, or 0 for no limit).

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
| `may(req, x)` | Whether they may change it: a moderator, the owner, a helper, or the right `code` in the form |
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
| `outpost.share.provide(fn)` | `fn()` returns `[{id, data, time, until}]`, the entries that may travel to other outposts. An entry that is no longer returned is taken back there too. With `until`, in milliseconds, every outpost and runner's device erases it at that time by itself. |
| `outpost.share.others()` | Entries from the same plugin elsewhere, as `[{id, data, from, code, trusted, via, time, received}]`. Always show `from`, and say so if `trusted` is false. |
| `outpost.news.provide(fn)` | `fn()` returns `[{id, title, path, changed, kind, text, html, from, trusted, by}]` for the What's new page. `changed` is in milliseconds: when it was added, or `received` for entries from elsewhere. `html` is what people read there, so escape it. An entry becomes unread again when its words change. `by` is the account ID in its `owner`, so that people are not told about what they added themselves. |
| `outpost.upcoming.provide(fn)` | `fn()` returns `[{title, path, day, text}]`, with `day` like `2026-12-25`, for Coming up on the front page |
| `outpost.places()` | Places on the map, as `[{name, url}]` |
| `outpost.asset(name)` | The text of a file in `assets/` |
| `outpost.token()` | A random code that is easy to write down, such as `k7m2p-x9wtd` |
| `outpost.hash(text)` | A fingerprint of a code. Store this instead of the code itself. |
| `outpost.markdown(text, code)` | Safe HTML from Markdown. A new line stays a new line, `#` becomes a second-level heading, pictures from other sites become links, and `@username` links to that person. For an entry from `outpost.share.others()`, pass its `code`, so that `@ann` is the Ann at the outpost it came from. |
| `outpost.markdownHelp` | A folded list of what can be typed. Put it after the label of a text box, and add `data-md` to the `textarea` to give it formatting buttons and a preview. |
| `outpost.escape(text)`, `outpost.url(path, query)`, `outpost.log(text)` | |

## Adding a kind of link

A plugin can add a way for outposts to exchange news. It turns messages into sound or bytes and back. The outpost does the rest: the device, resending, trust, daily limits, tests and the page for liaisons. `plugins/sound` is a full example.

```js
outpost.link.provide({
  name: "Pigeon", about: "Shown when choosing it.", note: "To read before turning it on.",
  over: "stream",                 // or "sound"
  minutes: 0,                     // of sending a day to begin with, 0 for no limit
  fields: [{ id: "loft", label: "Loft", options: [["n", "North"], ["s", "South"]], value: "n" }],
  open: function (set, secret) {  // the settings, and secret("purpose") for 32 bytes that all on the link share
    return {
      size: 200,                          // most bytes in a message, 64 to 4000
      time: function (n) { return n / 100; }, // seconds that sending n bytes takes
      encode: function (bytes) { … },     // what to send
      decode: function (chunk) { … }      // a list of the messages that are complete now
    };
  }
});
```

With `"stream"`, a liaison enters a serial port or an address, and `encode` and `decode` work with a `Uint8Array`. If a field has the ID `speed`, a serial port is opened at that speed. With `"sound"`, they work with a `Float32Array` of samples from -1 to 1, 48000 a second. Fields have either `options` or `check: true`. A second kind in the same plugin needs an `id`.

Messages may get lost or damaged. The outpost notices, and sends them again. `open` can also return:

| | |
| --- | --- |
| `answer`, `pause` | Seconds to wait for an answer at least, and between calls to an outpost that is silent at most |
| `turn` | Seconds of silence before answering |
| `rest` | Silence after each message, as a multiple of its time |
| `most` | Most bytes of one post. Longer ones wait for a runner. |
| `fast` | `true` if it is quick enough for library pages |
| `quiet` | `true` to say nothing until someone calls |
| `relayed` | `true` if others pass messages on, so answers can take longer |
| `busy()` | `true` while a message is arriving |
| `facts()` | `[[label, text]]` for liaisons, such as how strong the signal is |

`outpost.sound.fft(re, im)` and `outpost.sound.find(samples, pattern)` do the slow parts of a modem outside the interpreter. The first is a Fourier transform in place, for lengths that are a power of two. The second returns where a pattern fits best and how well, from 0 to 1.

On a page, `<script src="' + outpost.static("carry.js") + '" defer>` loads what a runner's phone needs to take part in the exchange by itself. `plugins/sound/assets/sound.js` shows how to use it.

## Forms that work out of range

Add `data-later="event"` to a form, naming what it sends, and a script sends it in the background. Out of range it is kept on the device and sent on the next visit. The form then arrives with `later=1`, a random `once`, and `written`, the time by the clock of that device, in milliseconds. Answer with `json`: `{ok: true, title, url, message, code}`, or status 400 and `{error}`. The same form can arrive twice if the signal drops, so compare `once`. The calendar shows how. Without scripts it is an ordinary form.

To mark an entry as read when someone opens a page that shows it, put `data-news="x:<plugin id>:<entry id>"` on an element there.

## Other languages

Write your plugin in English. To translate it, add a file such as `lang/es.json` to its folder:

```json
{"name": "Español", "texts": {"Add a tool": "Añadir una herramienta", "Lent to {1}": "Prestado a {1}"}}
```

The outpost finds the texts in your code and replaces them for visitors who use that language. Bits of HTML are fine: only the text between the tags is looked up. The rules are in [Translating](TRANSLATING.md#rules).

- `outpost.t(text)` translates a text that is not written where it is shown.
- `outpost.lang()` is the code of the visitor's language, such as `en` or `es`.
- Texts in lists outside of your functions, such as `var KINDS = ["Tools", "Books"]`, are left alone everywhere, because you may store them. Translate them where you show them: `"<h2>" + outpost.t(kind) + "</h2>"`.
- Never store or compare a text that is written inside a function. It can be in any language. Use a short name such as `lent` for that.

## Sharing with other outposts

What a plugin shares goes along in every [parcel](CARRYING.md), signed by this outpost. Leave out anything private, such as owners and code hashes. `outpost.owner.open` does that. Treat what `others()` returns like something a stranger typed, even from a trusted outpost: check its type and escape it.

## Limits

- Each call may take up to 3 seconds, or 10 for links. A plugin handles one call at a time.
- Language support is ES5 plus most of ES6. There is no `require`, `fetch` or `setTimeout`, and no access to files or the network.
- An error in one plugin shows a message on its page and is logged. The rest of the outpost keeps working.
