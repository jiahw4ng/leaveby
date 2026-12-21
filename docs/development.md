# Local development

How to run LeaveBy on your own machine, with the route map working in
Telegram, and how to work on each part. The [README](../README.md#run-it-locally)
lists the credentials; this page assumes `.env` already has them.

## What runs where

| Piece | Runs on | How |
| --- | --- | --- |
| Postgres | Docker | `make db` |
| The bot, the worker and the route map's server | Your machine, port 8080 | `make bot` |
| A tunnel to port 8080 | Your machine | `cloudflared tunnel run ...` |
| The map | Your phone, in Telegram | Tapping 🗺 Map in the chat |

Telegram opens the map on your phone, not on your machine, and only from an
`https://` address. So `MAP_URL` can't be `localhost`: the tunnel gives
port 8080 a public address that stays the same across restarts.

## One-time setup

### 1. A bot for development

Make a second bot with [@BotFather](https://t.me/BotFather) (`/newbot`) and
put its token in `.env`. Two copies of the bot can't share a token, because
they take each other's updates, so keep your deployed bot's token for the
deployed bot.

### 2. A fixed address for the route map

You need a domain on Cloudflare (Free plan). If you bought it elsewhere,
add it in the Cloudflare dashboard and switch its nameservers to the two
Cloudflare gives you. Pick a subdomain for development, e.g.
`leaveby-dev.example.com`. Use one level only: Cloudflare's free
certificate covers `*.example.com` but not `*.*.example.com`.

```sh
cloudflared tunnel login                # pick the domain in the browser
cloudflared tunnel create leaveby-dev
cloudflared tunnel route dns leaveby-dev leaveby-dev.example.com
```

The last command adds the DNS record, so you don't make one.

### 3. A browser key for the map

In Google Cloud, enable the **Maps JavaScript API** and create an API key
for the browser, separate from `GOOGLE_MAPS_API_KEY`. Restrict it to
the Maps JavaScript API, and to these **Websites**:

```
https://leaveby-dev.example.com/*
http://localhost:5173/*
```

The second one is for working on the map's design with `npm run dev` (see
below).

### 4. Settings

Add to `.env`:

```sh
MAP_URL=https://leaveby-dev.example.com
GOOGLE_MAPS_BROWSER_KEY=<the browser key>
```

And to `frontend/.env.local`, which git ignores:

```sh
VITE_MAPS_KEY=<the same browser key>
```

### 5. Tools

Go 1.26, Docker, and, for the map app, Node 22 (`frontend/.nvmrc`).
`make tools` installs the pinned golangci-lint and sqlc.

## Every session

In three terminals:

```sh
make db                                                     # Postgres; once per boot is enough
make bot                                                    # the bot; Ctrl-C and rerun after changing Go code
cloudflared tunnel run --url http://localhost:8080 leaveby-dev
```

When the bot starts, its log says `route map started ... url=https://leaveby-dev.example.com/map`.
Check the whole path with:

```sh
curl http://127.0.0.1:8080/healthz                # the bot: ok
curl https://leaveby-dev.example.com/healthz      # through the tunnel: ok
```

Then plan a route in the chat with your development bot and tap 🗺 Map.

Don't also run the `app` service of Docker Compose while `make bot` runs:
it would take the same port and the same bot token. `make db` starts only
Postgres. If Compose's `app` is running, stop it with `docker compose stop app`.

## Working on the bot (Go)

Edit, then Ctrl-C and rerun `make bot`. To try the planner without Telegram:

```sh
make try FROM="Bartley MRT" TO="Oasis LRT" ARRIVE=13:00 ARGS=-tomorrow
```

## Working on the route map (React, `frontend/`)

There are two loops: a fast one in a desktop browser, and a real one in
Telegram.

**In a browser, for design.** This needs no bot, tunnel or Telegram:

```sh
cd frontend
npm install        # first time, and after package.json changes
npm run dev
```

Open `http://localhost:5173/?sample`. It draws a made-up trip
(`src/sampleRoute.ts`) and reloads as you save. Use the browser's device
toolbar to see it at phone size, and switch the system to dark mode to see
the dark map. `?sample` works only in `npm run dev`; the real page always
asks the bot for the route.

**In Telegram, with real routes.** The bot serves the map from
`internal/web/dist`, which is built into its binary. So after changing the
app:

```sh
make web           # build frontend/ into internal/web/dist
```

then Ctrl-C and rerun `make bot`, and tap 🗺 Map again. Until you do both,
Telegram shows the old map.

To see the console and network requests of the map inside Telegram, open
the chat in [Telegram Web](https://web.telegram.org) in a desktop browser:
the Mini App opens in a frame there, and the browser's developer tools work
on it.

**Commit the build.** `internal/web/dist` is committed, so the Go build and
the Docker image need no Node. Commit it with your `frontend/` changes. CI
fails if it doesn't match a fresh build.

## Before you commit

```sh
make check
```

This is what CI runs: generated code, formatting, lint, the Go tests with
the race detector (the store tests need Docker running), and the map app's
tests with its build up to date. `make test` alone runs only the Go tests;
`cd frontend && npm test` runs only the map app's.

## When something's wrong

| What you see | Likely cause |
| --- | --- |
| No 🗺 Map button on a chosen route | `MAP_URL` isn't set, or the bot wasn't restarted after setting it |
| The bot exits with `MAP_URL must be an https:// address` | `MAP_URL` is `http://` or `localhost` |
| `curl` through the tunnel gives 502, and cloudflared logs `connection reset by peer` | Nothing is serving port 8080. With Docker Compose this is usually an old image: run `docker compose up -d --build`. With `make bot`, check that it's running and logged `route map started` |
| `curl` through the tunnel can't connect at all | cloudflared isn't running, or the DNS record is missing (rerun `cloudflared tunnel route dns`) |
| The map says "The map could not load" | The browser key's website restriction doesn't include `MAP_URL`, or the Maps JavaScript API isn't enabled for it |
| The map says "This map has expired" | Telegram's launch data is old: close the map and tap 🗺 Map again |
| The map says "This route is no longer shown in the chat" | The chat has moved on (Back, another route, an alert or another command): plan again |
| Your map changes don't show in Telegram | Run `make web`, then restart the bot |
| `npm run dev` shows "For development purposes only" and ignores the map's styles | `VITE_MAPS_KEY` is missing from `frontend/.env.local`, or the key isn't allowed for `http://localhost:5173/*` |
