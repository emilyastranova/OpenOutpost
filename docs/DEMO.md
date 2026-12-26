# On the Internet

OpenOutpost is made for a local network, where people can find each other if something goes wrong. The Internet is different. This guide is for a public demo that strangers may try, and for an outpost behind a web server.

## A public demo

```
openoutpost -demo 6h -data demo -http 127.0.0.1:8080 -https "" -proxy 127.0.0.1
```

- The demo runs on a copy of the data folder, in `demo/demo-copy/`. Every six hours the copy is deleted and made again. What is in `demo/` stays as it is.
- An empty folder is first filled with sample content. To prepare your own, start once without `-demo`, sign in with the operator password, set everything up, and stop it. Sample content is made anew at each reset, so that its dates are not in the past. Changes to it are lost, unless you take it away with `openoutpost demo remove` first.
- Nobody has a role, not even with the right password. A technician can install plugins and accept new versions of the program, which is too much to give to strangers.
- Parcels can be picked up but not handed over. Links to other outposts are off.
- Visitors can write, react and make accounts. All of them together can add up to 100 MB until the next reset.
- A line on every page says that it is a demo, and search engines are asked to stay away.

If someone posts something that must go at once, restart the demo. That is also a reset.

Use a separate small server or container that holds nothing else, never one with private data. Give it a limit for memory, such as 1 GB, and let it run as a user without other rights. For systemd:

```
[Service]
User=openoutpost
WorkingDirectory=/srv/openoutpost
ExecStart=/srv/openoutpost/openoutpost -demo 6h -data demo -http 127.0.0.1:8080 -https "" -proxy 127.0.0.1
Restart=always
MemoryMax=1G
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/srv/openoutpost/demo
```

Someone still has to answer for what strangers post. Look at it now and then, and offer a way to reach you.

## Behind a web server

A web server in front, such as Caddy or nginx, gives visitors a certificate that their browsers already know. The offline app and passkeys need that. For Caddy this is enough:

```
demo.example.org {
	reverse_proxy 127.0.0.1:8080
}
```

- Start OpenOutpost with `-proxy` and the address that the web server connects from. Without it, all visitors count as one, so one person with wrong passwords would lock everybody out for a while. Several addresses are separated by commas, and ranges such as `10.0.0.0/8` work too.
- Name only web servers that you run. OpenOutpost believes what they say about who is visiting.
- The web server has to pass on the original `Host`, and set `X-Forwarded-For` and `X-Forwarded-Proto`. Caddy does. In nginx, use `proxy_set_header` for all three and raise `client_max_body_size`.
- Listen only on `127.0.0.1`, so that nobody gets around the web server.

OpenOutpost limits how fast one visitor can post, upload and sign in, and how many parcels it reads at once. It does not protect against a flood of requests from many computers. That is a job for the web server or the hosting company.

An ordinary outpost can run like this as well, but think twice. Nobody has checked OpenOutpost from outside for weaknesses. Turn on **Only people with an account** under **Duties**, **Accounts and roles**, use a long operator password, and keep backups.
