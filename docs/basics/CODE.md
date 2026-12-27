# First steps in code

OpenOutpost is made of four languages. You can learn them with this outpost, a computer and any text editor.

- **HTML** says what is on a page.
- **CSS** says how it looks.
- **JavaScript** makes it react.
- **Go** is the program that runs the outpost.

## A page

Make a file called `page.html` and write this in it. Then open it in a browser.

```html
<!DOCTYPE html>
<html lang="en">
<meta charset="utf-8">
<title>Water log</title>
<style>
  body { font-family: sans-serif; max-width: 30em; margin: 2em auto; }
  button { padding: 0.5em 1em; }
</style>
<h1>Water log</h1>
<p>Buckets today: <strong id="count">0</strong></p>
<button id="add">One more</button>
<script>
  let buckets = 0;
  document.getElementById("add").addEventListener("click", function () {
    buckets = buckets + 1;
    document.getElementById("count").textContent = buckets;
  });
</script>
</html>
```

- `<h1>` starts a heading and `</h1>` ends it. That is HTML.
- Between `<style>` and `</style>` is CSS. It picks things on the page and changes how they look.
- Between `<script>` and `</script>` is JavaScript. `let buckets = 0` keeps a number under a name. The part after `"click"` runs each time someone presses the button.

Change something, save, and load the page again. Try another color with `color: darkgreen;` in `body`. Add a button that takes one bucket away.

When nothing happens, press F12 in the browser on a computer and open **Console**. It names the line with the mistake.

## A program

Go comes with the dev kit, under **Dev kit and guides**. Unpack the kit, run its setup, and open its shell as [Changing OpenOutpost](../DEVELOPING.md) says. Make a new folder with a file `main.go`:

```go
package main

import "fmt"

func litres(buckets int) int {
	return buckets * 10
}

func main() {
	for day := 1; day <= 3; day++ {
		fmt.Println("Day", day, "needs", litres(day+2), "litres")
	}
}
```

Run it with `go run main.go`.

- `func` makes a piece of work with a name. `main` is where the program starts.
- `for` repeats. `day++` adds one each time.
- `fmt.Println` writes a line. `fmt` comes with Go, and `go doc fmt` explains it.

Go refuses to run a program with a mistake, and says in which file and line it is.

## An outpost of your own

The outpost is the same two things together: a Go program that sends pages. This one is a very small outpost:

```go
package main

import (
	"fmt"
	"net/http"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "Hello from my outpost")
	})
	fmt.Println(http.ListenAndServe(":9000", nil))
}
```

Run it, and open `http://localhost:9000`. Stop it with Ctrl and C.

## A good order to learn in

1. The page above, until you can change it without looking.
2. JavaScript: names, numbers and text, `if`, loops, lists, functions.
3. [A plugin](../PLUGINS.md). It is a small app for your outpost, and needs no Go.
4. Go, with small programs that do something useful for you.
5. [Linux](LINUX.md) and [networks](NETWORKS.md), to keep the computer running and reachable.
6. [Changing OpenOutpost](../DEVELOPING.md) itself. Start with a word on a page, build it, and look at it on test data.

Keep copies of what works before you change it. Git does that well, and is worth an afternoon.

## What the library can have

A librarian can add these under **Library content**, in the part on computers and networks, while there is Internet:

| To learn | Look for |
| --- | --- |
| HTML and CSS from the start | MDN Web Docs |
| JavaScript with exercises | freeCodeCamp |
| Go from examples | Go by Example |
| Looking up one detail | The HTML, CSS, JavaScript, Go and Git references |
| How programs work inside | Open Data Structures, Wikibooks |

Every set to download has some of these. The two larger courses, MDN and Wikibooks, start with the set called Solid start.
