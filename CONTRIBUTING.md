# Contributing

Thank you for helping. OpenOutpost is meant for places where the Internet is down, slow or far away, so it has to stay small, clear and repairable. Much of what it needs is not code.

## Ways to help

- **Try it on real devices.** Links by radio and cable, news by sound, and Safari and Firefox have hardly been tried outside of tests. The [field test](docs/FIELD-TEST.md) is a checklist you can follow and send back.
- **Read a translation, or add one.** Nobody who speaks Spanish as a first language has checked it yet. [Translating](docs/TRANSLATING.md) needs only a text editor.
- **Check the lessons** in `docs/basics/`. If you know about water, electricity, radio, fishing, hunting, networks, Linux or code, tell us what is wrong or missing, and name a source.
- **Write a plugin.** [Plugins](docs/PLUGINS.md) are small apps in JavaScript. They can be shared as a zip file without being part of this project.
- **Report a problem, or suggest something**, as an [issue](https://github.com/emilyastranova/OpenOutpost/issues).
- **Change the code.** See below.

## Report a problem

Say what you did, what you expected and what happened. Add the version, the kind of computer the outpost runs on, and the device and browser you used. Text from the window where OpenOutpost runs often helps.

Leave out passwords, recovery codes and what other people wrote. Do not attach your `data` folder or a backup. They hold private keys.

**If you found a way to get at things you should not**, do not describe it in a public issue. Use the [private form](https://github.com/emilyastranova/OpenOutpost/security/advisories/new) instead. It needs a GitHub account, and only the people who look after the project can read it.

## Change the code

For anything large, open an issue first, so that nobody writes something that does not fit.

[Changing OpenOutpost](docs/DEVELOPING.md) explains where things are, and how to work with no Internet. With the Go version named in `go.mod` or a newer one, this is enough:

```
git clone https://github.com/emilyastranova/OpenOutpost.git
cd OpenOutpost
go build ./cmd/openoutpost
./openoutpost demo -data test-data
./openoutpost -data test-data
```

Never try a change on an outpost's real `data` folder.

### What a change has to keep

- Every page works without scripts, and in the e-ink view.
- Nothing is loaded from the Internet.
- No new libraries, unless there is no other way. Ask first.
- Text from people or other outposts goes through `internal/clean`.
- Old data can still be read. Add fields instead of changing what they mean.
- It is always clear where something came from: a backup of a source, the outpost, or the community.
- What someone may do is checked where a form arrives, not only by hiding a button. See [the roles](docs/ROLES.md).

### Words

People may read these pages in a hurry, tired or in a second language. Use short sentences and plain words. Say what happened and what to do next.

### Before you send it

```
gofmt -l cmd internal tools
go vet ./...
go test ./...
go run ./tools/lang
```

The first should print nothing. The last updates the list of texts for translators, so commit `web/lang/en.json` if it changed. Add a test for what you fixed or built, and change the guides if they no longer fit. If a page looks different, look at it on a narrow screen and in the e-ink view.

Then open a pull request against `main`. Say what it changes and why, and what you could not test. GitHub runs the tests, builds for every platform, and starts the program on Linux, Mac and Windows.

### Without the Internet

Commit your changes, make a bundle, and give it to someone who can pass it on:

```
git bundle create my-changes.bundle HEAD
```

## Take care of each other

Be kind, and assume that others mean well. Talk about the work, not the person. Do not post anything private about someone else.

## License

OpenOutpost is under the [MIT license](LICENSE), and what you contribute will be too. Only send what you wrote yourself or are allowed to share. For anything from elsewhere, name its source and license.
