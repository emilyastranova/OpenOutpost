# Writing plugins

A plugin is a folder with two files. No build step or tools are needed.

```
data/plugins/hello/
  plugin.json
  main.js
  assets/        optional images and CSS, served at /x/hello/assets/
```

`openoutpost plugin hello` creates one to start from. Turn it on from the operator page. After editing, turn it off and on again to reload it. `plugins/supplies` in the source is a short, complete example. `plugins/directory` and `plugins/jobs` are larger ones.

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
| `board.read` | `outpost.board.list`, the `post.created` event |
| `board.write` | `outpost.board.create` |
| `library.search` | `outpost.library.search` |
| `search.provide` | `outpost.search.provide` |
| `browser.scripts` | Serving `.js` files from `assets/`. They can do anything a visitor can, including an operator. |

## Pages

```js
outpost.page("/", { title: "Hello", nav: true }, function (req) {
  return "<h1>Hello</h1>";
});
```

The address is `/x/<id>` plus the path. `nav: true` adds it to the site menu. `offline: true` lists it on "Take it with you", so people can save and download it. Paths match exactly.

`req` has `method` ("GET" or "POST"), `path`, `query`, `form`, `body` (for JSON posts), `operator` (true if an operator is signed in) and `download` (true if the page is going into a file, so forms are no use).

Return a string of HTML, shown inside the site layout, or an object:

| Field | Effect |
| --- | --- |
| `html`, `title` | A page with its own title |
| `redirect` | Go to another path in this plugin |
| `json` | A JSON answer |
| `text` | A plain text answer |
| `status` | An HTTP status code |

**Escape anything a person typed** with `outpost.escape(text)`. Inline scripts and styles are blocked. Use plain HTML, and the site's own look applies, including the e-ink view. Useful classes: `form`, `list`, `item`, `meta`, `hint`, `error`, `button`, `code`.

Visitors have no accounts. To let someone change their own entry later, show them a code once and store its hash, as the directory does.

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
| `outpost.token()` | A random code that is easy to write down, such as `k7m2p-x9wtd` |
| `outpost.hash(text)` | A fingerprint of a code. Store this instead of the code itself. |
| `outpost.markdown(text)` | Safe HTML from Markdown |
| `outpost.escape(text)`, `outpost.url(path, query)`, `outpost.log(text)` | |

## Limits

- Each call may take up to 3 seconds. A plugin handles one call at a time.
- Language support is ES5 plus most of ES6. There is no `require`, `fetch` or `setTimeout`, and no access to files or the network.
- An error in one plugin shows a message on its page and is logged. The rest of the outpost keeps working.
