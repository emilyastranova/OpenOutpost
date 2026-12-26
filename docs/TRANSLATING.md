# Translating

OpenOutpost can be shown in other languages. Each visitor gets the one their browser asks for, and can choose another at the foot of every page. What people write, library files and these guides stay in the language they were written in.

You need a text editor, and no Internet.

## Correct a text

1. Run `openoutpost lang es`, with the code of the language. It writes `data/lang/es.json` with every text.
2. Find the text and change what is after the colon.
3. Start the outpost again. Your file counts more than what comes with the program.

## Add a language

1. Run `openoutpost lang fr`. Use a two-letter code such as `fr`, or one with a region such as `pt-BR`.
2. Put the name of the language, in the language itself, after `name`. Until then it shows as `?`.
3. Put translations between the empty quotation marks. Texts without one are shown in English, so you can start with the most important ones.
4. Start the outpost again. If the file has a mistake, the language is left out, and the outpost says why in its window.

Run the command again after an update. It adds new texts and keeps your work.

## Rules

- Keep numbers in braces, such as `{1}`. They stand for a name, an amount, or the start or end of a link or bold text. You may move them.
- `reply|replies` are the forms after a number: one, then more than one. Languages with more than two forms have to make do with two for now.
- Some texts are parts of a sentence. Keep the punctuation at both ends.
- Do not use `<`, `>`, backslashes or straight quotation marks.
- Leave a text empty if it is for the program, such as `button main` or a file name. When it reads like something people see, translate it.
- `status` is a line for visitors at the foot of the page. Use it to say that nobody has checked the translation yet. Empty it when someone has.
- Take special care with warnings, and with texts about privacy. A wrong word there can hurt someone.

`web/lang/en.json` in the source code says which file each text is in.

## Share it

Send the file as a pull request: put it in `web/lang/` and remove the empty lines if you like. Say who has read it through. Without the Internet, give someone the file: it works in the `data/lang/` folder of any outpost.

## In the code

The English text is the key, so there are no names to invent. Templates and scripts for browsers are translated before they run. After changing a text, run `go run ./tools/lang` to update the list. A test fails if you forget.

Text from users never passes through a translation. In Go, a message shown with `s.message`, as an API error or with `{{t .Error}}` in a template is looked up as a whole, with values filled in where `%s` was.

Languages that are written from right to left can be added, but the layout does not turn around yet.

For plugins, see [Writing plugins](PLUGINS.md#other-languages).
