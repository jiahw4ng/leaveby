# LeaveBy

[![CI](https://github.com/jiahw4ng/leaveby/actions/workflows/ci.yaml/badge.svg)](https://github.com/jiahw4ng/leaveby/actions/workflows/ci.yaml)

A Telegram bot for Singapore that tells you the latest time you can leave and
still arrive on time by bus, MRT or LRT. It then watches your trip with live
transport data and messages you when it's time to go.

## What it does

- **Finds your latest departure.** Give it a start, a destination and an arrival time. It shows the routes that leave latest, cost least, walk least and have the fewest transfers, each with its fare.
- **Gives you a margin.** For the route you pick, it also shows a safe departure time that gets you there early, and what happens if you miss the latest one.
- **Alerts you before you need to leave.** It rechecks a scheduled trip against live bus arrivals and train service alerts every 5 minutes, then every minute in the last 10. If buses run early or a line is disrupted, it sends you the new time or a new route.
- **Plans your regular trips.** Set a start, destination, arrival time and days once. It finds the route on each of those days and alerts you.

You can have up to 10 scheduled trips and 5 recurring ones at a time.

| Command | Use |
| --- | --- |
| `/start` | Open the menu, which leads to everything below |
| `/plan` | Find the latest time to leave, and set an alert |
| `/trips` | See your trips until their arrival times, or cancel one before you leave |
| `/recurring` | Set trips that repeat every week, planned and alerted on the days you choose |
| `/places` | Change your home, and save other places to start from or go to |
| `/prefs` | Change transport modes, maximum walk, buffer, alert time and fare type |
| `/cancel` | Stop what you are doing |

Not built yet: the "I'm on my way", "Cancel trip" and "Missed it" buttons on
alerts. The
[use cases](<docs/LeaveBy use cases.md>) have the full list.

## Run it locally

You need Go 1.26 or later, Docker, and these credentials:

| Variable | Where to get it |
| --- | --- |
| `TELEGRAM_BOT_TOKEN` | [@BotFather](https://t.me/BotFather), with `/newbot` |
| `GOOGLE_MAPS_API_KEY` | [Google Cloud](https://console.cloud.google.com/), with the Routes API enabled (needs billing) |
| `LTA_ACCOUNT_KEY` | [LTA DataMall](https://datamall.lta.gov.sg/) |
| `ONEMAP_EMAIL`, `ONEMAP_PASSWORD` | A [OneMap](https://www.onemap.gov.sg/apidocs/) account |

The route map is optional. It needs `MAP_URL`, its public `https://` address,
and `GOOGLE_MAPS_BROWSER_KEY`, a Maps JavaScript API key. To run it on your
machine, see [docs/development.md](docs/development.md); on a server,
[docs/deploy.md](docs/deploy.md#route-map-optional).

1. Create `.env` in the project root. Git ignores it.

   ```sh
   DB_PASSWORD=<any password>
   DATABASE_URL=postgres://leaveby:<the same password, URL-encoded>@localhost:5434/leaveby?sslmode=disable
   TELEGRAM_BOT_TOKEN=
   GOOGLE_MAPS_API_KEY=
   LTA_ACCOUNT_KEY=
   ONEMAP_EMAIL=
   ONEMAP_PASSWORD=
   LOG_LEVEL=info
   ```

2. Start Postgres, then the bot. Migrations run when the bot starts.

   ```sh
   make db
   make bot
   ```

Run only one copy per bot token: two copies take each other's updates. Use a
separate bot for development if you also have one deployed.

To try the planner without Telegram or a database:

```sh
make try FROM="Bartley MRT" TO="Oasis LRT" ARRIVE=13:00 ARGS=-tomorrow
```

This calls the live Google and OneMap APIs, so it uses your Google quota.

## Develop

```sh
make tools     # install the pinned golangci-lint and sqlc
make test      # run the tests
make check     # everything CI runs: generated code, formatting, lint, race tests, the map app
make gen       # regenerate the store code after changing SQL or migrations
make web       # rebuild the route map app into internal/web/dist (needs Node 22)
make lta-data  # refresh the embedded bus, station, fare and holiday data
```

The store tests start a throwaway Postgres, so Docker must be running.
`make help` lists every target.

The route map is a React app in `frontend/`. Its build is committed, so the
Go build needs no Node; after changing it, run `make web` and commit
`internal/web/dist`. [docs/development.md](docs/development.md) covers the
whole local setup: the tunnel Telegram needs, the dev loop for the map in a
browser and in Telegram, and fixes for common problems.

## How it works

One Go binary runs the Telegram bot and a background worker that rechecks
trips. Both share a Postgres database, and scheduled rechecks are stored there
too, so a restart doesn't lose alerts.

| Package | Role |
| --- | --- |
| `cmd/leaveby` | Entry point: configuration and wiring |
| `internal/core` | Planning and recheck logic, with no I/O |
| `internal/bot`, `internal/telegram` | Conversation flows, and the Telegram adapter |
| `internal/jobs` | Rechecks and alerts, on [River](https://riverqueue.com/) |
| `internal/google`, `internal/onemap`, `internal/lta` | Routing, place search, and live bus and train data |
| `internal/transitdata`, `internal/fares` | Embedded LTA stops, stations and fare tables |
| `internal/store`, `migrations` | Postgres storage, with sqlc and goose |
| `internal/web`, `frontend` | The route map Mini App: its server, and its React app |

## Deploy

Docker Compose runs the bot and Postgres on one small Linux machine, with no
open ports except SSH. [docs/deploy.md](docs/deploy.md) covers setup, updates
and backups.

## More documentation

- [Local development](docs/development.md): running the bot and the route map on your machine
- [Deploy](docs/deploy.md): running it on a server
- [Design](<docs/LeaveBy design.md>): architecture, algorithms, data model and API findings
- [Use cases](<docs/LeaveBy use cases.md>)
- [User stories](<docs/LeaveBy user stories.md>)
