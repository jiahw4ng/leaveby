# LeaveBy design

Dec 14, 2026 · @Wang Jia Hua · updated Dec 16, 2026

LeaveBy is a single Go service that runs a Telegram bot, stores user data in Postgres, and rechecks each user's scheduled trips with live LTA data until their latest departures pass. This document covers the MVP: use cases UC01-UC05 and UC07-UC10. UC06 (sheltered routes) is a future idea and is out of scope.

## Overview

| Area | Choice |
| --- | --- |
| Language | Go |
| Database | Postgres, accessed with pgx v5; queries generated with sqlc; migrations with goose |
| Background jobs | river (Postgres-backed job queue) for rechecks and alerts |
| Telegram | go-telegram/bot, long polling |
| Routing | Google Routes API (`computeRoutes`, transit), through `cloud.google.com/go/maps/routing/apiv2` |
| Place search | OneMap search and reverse geocode |
| Stop and station codes | LTA DataMall bus stops, bus routes and train station codes, embedded in the binary |
| Live transport data | LTA DataMall: bus arrivals, train service alerts |
| Fares | data.gov.sg public transport fare tables, embedded in the binary |

Key decisions:

- **Several trips at once.** A user may have up to 10 scheduled trips (`bot.MaxScheduledTrips`), each with its own recheck job. `ScheduleTrip` checks the limit with the user's row locked, so two saves at once cannot pass it.
- **Use coordinates for maximum accuracy.** Every place is resolved to WGS84 coordinates before routing. Postal codes and addresses are only kept for display. For WGS84, 5-6 decimal places is accurate enough (0.11-1.1 m at the equator).
- **Route options, not a sort setting.** Planning an ad-hoc trip shows the best route for each of leave latest, cheapest, least walking and fewest transfers, and the user picks one. Preferences can differ from trip to trip, so no sort order is stored.
- **Plan conservatively.** The search may miss a run that Google did not return. That only makes the suggested departure earlier than strictly possible, never later. Precision near departure comes from live rechecks and the user's buffer, not from the search.
- **Pure core.** All planning logic sits in a package with no I/O, behind interfaces, so it can be tested with fakes.
- **Durable scheduling.** Rechecks and alerts are jobs stored in Postgres, not in-memory timers, so a restart loses nothing.
- **No acknowledgement.** Alerts follow a fixed schedule. Small changes edit the existing alert message instead of sending a new one.

## Architecture

One binary runs two loops: the bot loop handles Telegram updates, and the river worker runs recheck jobs. Both call the core through the same adapters and share one Postgres database.

```mermaid
flowchart LR
    TG[Telegram Bot API]
    subgraph LB[LeaveBy service]
        BOT[bot: handlers and flows]
        JOBS[jobs: river recheck worker]
        CORE[core: planning logic]
        GG[google adapter]
        TD[transitdata: LTA codes]
        OM[onemap adapter]
        LTA[lta adapter]
        STORE[store: sqlc queries]
    end
    PG[(Postgres: app tables and river jobs)]
    GAPI[Google Routes API]
    OMAPI[OneMap API]
    LTAAPI[LTA DataMall API]

    TG <-->|long polling, send and edit messages| BOT
    BOT --> CORE
    JOBS --> CORE
    JOBS -->|send and edit alerts| TG
    CORE -->|Router| TD
    TD --> GG
    CORE --> LTA
    BOT -->|place search| OM
    BOT --> STORE
    JOBS --> STORE
    STORE --> PG
    JOBS <-->|enqueue and fetch jobs| PG
    GG --> GAPI
    OM --> OMAPI
    LTA --> LTAAPI
```

Core depends only on interfaces. The google adapter implements Router; transitdata wraps it (`transitdata.Router`) to add LTA stop and station codes to each itinerary and to drop itineraries that leave Singapore. The lta adapter implements BusArrivals and TrainAlerts. The bot uses the onemap adapter for place search. main wires everything together.

## Packages

```
cmd/leaveby/main.go      config, wiring, starts bot loop and river worker
cmd/ltasnapshot/         refreshes the embedded LTA and fare data (make lta-data)
cmd/try/                 runs one plan against the live APIs (make try)
internal/core/           planning logic, no I/O
internal/fares/          embedded fare tables, bus categories and holidays; fare calculation, no I/O
internal/google/         routing against Google Routes API
internal/transitdata/    embedded LTA bus stops, bus routes and station codes; adds codes to itineraries
internal/onemap/         place search, reverse geocode, token refresh
internal/lta/            bus arrivals, train service alerts
internal/bot/            commands, conversation flows and buttons, with no Telegram library; MemStore for tests
internal/telegram/       Telegram Bot API adapter (go-telegram/bot): turns updates into bot.Update, sends and edits messages; checks Mini App launch data
internal/web/            route map Mini App (go-chi/chi): the map page and the chosen route as JSON
internal/store/          Postgres store; SQL in queries/, sqlc generates storedb/ from it and migrations/ (make gen)
internal/jobs/           river job definitions and recheck worker
internal/clock/          Clock interface, real and fake implementations
internal/dotenv/         loads .env for the commands run by hand
migrations/              goose SQL migrations, embedded and applied by store.Open
```

| Package | Responsible for | Depends on |
| --- | --- | --- |
| core | Latest departure, route options, safe departure, fallback, recheck decisions | Router, BusArrivals, TrainAlerts, Clock interfaces; a FareFunc |
| fares | Journey fare for a fare type and departure time | core types; embedded CSVs |
| google | Implements Router against Google Routes API | Google's Go client, API key |
| transitdata | Matches Google's stops to LTA bus stop and station codes; lists stops passed | core types; embedded CSVs |
| onemap | Place search and reverse geocode against OneMap; manages the OneMap token | net/http, TokenStore interface |
| lta | Implements BusArrivals and TrainAlerts against DataMall | net/http |
| bot | UC01, UC02, UC04, UC05, UC07, UC08, UC09, UC10 flows and buttons | core, store, onemap search, a Sender interface |
| telegram | Long polling, converting updates, sending and editing messages, answering button taps | go-telegram/bot, bot |
| jobs | UC03 rechecks and alert messages | core, store, Telegram client |
| store | Users, places, trips, trip checks, conversations, API tokens; implements TokenStore | pgx |
| clock | Current time, injectable for tests | none |

Core interfaces, in outline:

```go
type Query struct {
    From, To LatLng
    ArriveBy time.Time // exactly one of ArriveBy and DepartAt is set
    DepartAt time.Time
    Modes    Modes     // a hint; the router may still use other modes
}

type Modes struct{ Bus, MRT, LRT bool }

type Router interface {
    // Plan returns up to a few itineraries for the query, in no order.
    Plan(ctx context.Context, q Query) ([]Itinerary, error)
}

type BusETA struct {
    At   time.Time
    Live bool // Monitored == 1; false means the ETA comes from the schedule
}

type BusArrivals interface {
    // Next returns up to 3 ETAs. An empty slice means no live data, not an error.
    Next(ctx context.Context, stopCode, service string) ([]BusETA, error)
}

type Disruption struct {
    Line     string   // Train Service Alerts line code, e.g. NEL
    Stations []string // affected station codes, e.g. NE1, NE3
}

type TrainStatus struct {
    Disruptions []Disruption // Status 2 only, one per affected line
    Messages    []string     // free-text advisories, shown as notes only
}

type TrainAlerts interface {
    Status(ctx context.Context) (TrainStatus, error)
}

type Clock interface {
    Now() time.Time
}
```

## Core algorithms

All times are handled as `time.Time` in Asia/Singapore. Each algorithm takes the Router and Clock as arguments, so tests run them against fake timetables.

### Route key

An itinerary's route key is its ordered list of transit legs, each written as leg mode, line or service, boarding stop and alighting stop:

```
BUS:158:62071>62139|MRT:NE:NE12>NE17|LRT:PG:PTC>PE6
```

Two itineraries with the same key are the same route at different times. The key covers the modes, the services and lines, the first and last stops, every interchange and the direction of travel (bus stop codes differ on opposite sides of a road, and the stop order gives a train's direction).

- **Stops are LTA codes.** Google gives stops only a name and a location, so transitdata matches them to LTA bus stop and station codes (see Stop and station codes). A stop it cannot match is written as its location to 4 decimal places (about 11 m), so the key stays stable between calls.
- **Leg modes are core's own:** BUS, MRT, LRT. The google adapter maps Google's vehicle types to them.
- **Walk legs and times are left out.** Each walk runs between points already in the key, and times change between runs.

### Latest departure (UC01)

Google takes an arrival time and returns up to 6 itineraries: the latest on-time run of each of a few routes, often with earlier runs of the same routes, in no particular order. The search:

1. **Arrive-by request:** itineraries arriving by the arrival time. Drop runs that have already left (departure before now) and itineraries that fail the itinerary filters below.
2. **From-now request**, only if nothing left is on time: itineraries departing now. This gives the earliest arrival for the no-route message, and catches routes whose arrive-by runs had all left.
3. **Refine:** request itineraries departing 1 minute after the latest on-time departure found. If the answer holds a later on-time run, it becomes the latest and the request is repeated, at most 3 times. A failed refine request keeps what was found.
4. **Per route:** pool everything, remove duplicates by route key and departure time, and keep each route key's latest on-time run.
5. If nothing remains, see No route below.

A search usually costs 2 Google requests: the arrive-by request and one refine that finds nothing later. On all four test trips the arrive-by answer already held the latest on-time run; the refine stays because that is not guaranteed.

An itinerary's departure time is when the user leaves home, so it includes the walk to the first stop: the first transit departure minus the walks before it.

**Worked example** (Sungei Gedong Camp to Changi Naval Base, arriving by 13:10 on 17 Dec 2026): the arrive-by request returned bus 975, DT, EW and bus 35 leaving 10:13:07, with 3 transfers. OneMap, which never returned more than 2 transfers, had said 09:54:48. That route walks 2,343 m in all, over the default maximum of 1,000 m, and nothing within the maximum arrives on time, so the search also asked from now, refined once (nothing later), and Plan offers the route with a walking warning: 3 requests.

**Accuracy:** the search can miss a run that Google left out, so a route's latest departure may be earlier than strictly possible. It is never later, because every time shown comes from a real itinerary that arrives on time.

### Route options

From each route key's latest on-time run, core picks:

| Option | Best route |
| --- | --- |
| Leave latest | Latest departure |
| Cheapest | Lowest fare (routes without a fare rank last) |
| Least walking | Lowest `walkDistance` |
| Fewest transfers | Fewest `transfers` |

Ties go to the later departure. A route that wins several options is shown once, labelled with each. Every route shows its latest departure, rides, walking distance and fare. The route the user picks becomes the trip's route: its route key and the derived times in Storing trips.

### Itinerary filters

Google does not take most of these limits, so core checks every itinerary after each call:

1. **Planning horizon:** the arrival must be today or tomorrow. The time picker only offers these, and core rejects anything else before any call.
2. **Walk-only routes:** drop an itinerary with no bus, MRT or LRT leg unless its walk is within the user's maximum walking distance. After the last train and bus, routers return long walks (OneMap gave 6.9 km for Bartley to Novena at 2 AM).
3. **Walking distance:** drop itineraries whose walking distance (the sum of walk steps) exceeds the user's maximum (default 1,000 m). Google has no walking limit and suggests walks of 1.8-2.3 km. Itineraries dropped only for walking are kept aside: when nothing else is on time, Plan offers them with a warning.
4. **Mode filters:** drop itineraries with a leg on a mode the user turned off. Google's mode hint is not binding ("routes may still use other modes"), so this filter stays.

### No route (UC01 extensions 7a and 7b)

If no on-time itinerary survives:

- **All modes on:** extension 7a. Show the earliest arrival among the pooled itineraries that pass filters 2-4, and suggest ride-hailing.
- **A mode is off:** run the search once more with all modes on. If it finds an on-time route, this is extension 7b: say the filters exclude every on-time route and offer the all-modes result. Otherwise it is 7a.

### Modes

Every request sends the user's modes as Google's `allowedTravelModes`: bus as `BUS`, MRT as `SUBWAY`, LRT as `LIGHT_RAIL`. Google treats them as a preference, so the mode filter above still drops legs on modes that are off. With OneMap the request mode had to be chosen per filter combination, because its `transit` answer could hide every route a filter allowed; Google's hint makes that unnecessary.

### Reading itineraries

The google adapter asks only for the fields it reads (field mask `routes.legs.steps.travelMode`, `distanceMeters`, `staticDuration`, `startLocation`, `endLocation`, `transitDetails`), which keeps requests on the Essentials price.

- **Legs:** each transit step becomes a leg. Walk steps that follow each other merge into one walk leg.
- **Leg modes:** `SUBWAY` is MRT; `TRAM` and `METRO_RAIL` are LRT; `BUS`, `INTERCITY_BUS` and `TROLLEYBUS` are bus.
- **Line or service:** `transitLine.nameShort`: the MRT line code (`NE`, `CC`, `EW`, `DT`, `NS`, `TE`), the LRT system (`PG` for Punggol) or the bus service (`975`, `34A`; kept as strings). If `nameShort` is empty, `name` is used.
- **Times:** transit steps carry departure and arrival times in UTC, converted to Asia/Singapore. Walk steps carry only `staticDuration`. A leading walk ends at the first departure; a later walk starts at the previous arrival. The route-level `duration` is ignored: it was 12 minutes longer than the steps on every Sungei Gedong route.
- **Transit steps without times** are dropped with their itinerary.
- **Stops:** only `name` and a location; codes come from transitdata. Station names are plain ("Serangoon"); bus stop names are LTA's descriptions.
- **Stop count:** `stopCount` is the number of stops after boarding, the alighting stop included. It checks the stations passed (see below).
- **Station names in messages:** shown as Google gives them. Bus stop names are shown as given.
- **Bus times are estimates.** LTA publishes bus dispatch frequencies and first and last bus times, not bus timetables, so Google's bus times are probably generated from frequencies. A bus-first route's latest departure is an estimate until a live recheck covers it. Train times follow published timetables.

### Stop and station codes

Bus Arrival, the route key and the train disruption check all need LTA codes, which Google does not give. `internal/transitdata` adds them to every itinerary from three LTA files embedded in the binary:

| File | Source | Used for |
| --- | --- | --- |
| `bus_stops.csv` | DataMall API, BusStops (5,212 stops) | Stop names and locations |
| `bus_routes.csv` | DataMall API, BusRoutes (26,950 rows) | Each service's stops in order, per direction |
| `stations.csv` | DataMall static data, Train Station Codes and Chinese Names (Geospatial copy, 27 Jan 2025), plus Circle Line stage 6 | Station codes, names and lines |

- **Bus legs:** among the stops the service calls at in each direction, the boarding stop is the one whose description matches Google's stop name; failing that, the nearest within 250 m. The alighting stop is matched the same way and must come after the boarding stop. Between stops that tie on name, the one Google's stop count points at wins over the nearer one: 160 calls at W'lands Checkpt 46101 on its way into Johor Bahru and at 46109, 53 m away, on its way back, and Google's location for 46101 is nearer 46109. The stops in between are the stops passed, and the leg's distance becomes LTA's (for fares). Matching by distance alone is wrong: Google's stop location can be 167 m from LTA's, and the stop across the road is often 27-75 m away.
- **Train legs:** the station with Google's name, among the station code prefixes of the leg's line (EW also covers CG, CC also covers CE, PG covers PTC, PE and PW). On a CC leg a CC code is preferred, so Bayfront is `CC34`, not its old code `CE1`, which LTA's file still lists.
- **Stations passed:** the codes numbered between boarding and alighting on the same prefix (NE12 to NE17 passes NE13-NE16), kept only when their number agrees with Google's stop count. Code order is not travel order on loops (the Circle Line runs CC34 Bayfront to CC4 Promenade; the LRT lines are loops), and a disagreeing list is dropped rather than reported wrong.
- **No match:** the stop keeps an empty code; the route key uses its location, and the stop takes no part in Bus Arrival or the disruption check.
- **Singapore only:** `transitdata.Router`, which wraps the Google router, drops every itinerary that leaves Singapore, since Google routes through Johor Bahru when that is quicker (Tuas Checkpoint to Woodlands Checkpoint by Causeway Link CW6 and J33, then 170X back). A bus ride must be on an LTA service and must not board, alight or pass an LTA stop in Malaysia. Those stops (Johor Bahru Checkpt, JB Sentral and Larkin, on 160, 170, 170X and 950) share latitudes with Senoko, so they are found by route order: the Johor Bahru checkpoint stops and the stops beyond them. 160 and 950 go across and come back, so a ride between two Singapore stops can still pass through Johor Bahru. A train ride must board and alight at LTA stations, which rules out the RTS Link to Bukit Chagar. Other modes (ferries, KTM) are dropped too.
- **Refreshing:** `make lta-data` runs `cmd/ltasnapshot`, which fetches bus stops and routes from the DataMall API (needs `LTA_ACCOUNT_KEY`) and the station spreadsheet. It writes sorted CSVs, so the git diff shows only LTA's changes, and refuses data far smaller than expected. LTA's file lacks Circle Line stage 6 (CC30 Keppel to CC34 Bayfront), which the tool adds; it reports when LTA's file catches up. Run it when LTA announces route changes or a station opens.

### Safe departure

The safe departure is the chosen route's latest on-time run for the arrival time minus the user's buffer. Do not subtract the buffer from the latest departure, because public transport runs at fixed times.

- **From the pool:** with a small buffer the search's pool often holds that run already, since Google's arrive-by answer includes a few earlier runs. On Bugis to Senja by 18:00 it did for a 10-minute buffer, not for 30.
- **Otherwise one arrive-by request** for the arrival time minus the buffer, with no from-now or refine requests. Take the chosen route's latest on-time run from it and the pool, or the leave-latest route if the chosen one is absent. A run Google leaves out only makes the safe departure earlier, which is the safe side.
- **None:** if the buffered arrival time has passed, there is no safe departure.

So planning an ad-hoc trip costs 2 requests with a small buffer and 3 with a large one. At most it is 12: 5 for the search, 5 for an all-modes search (7b), 1 for the safe departure and 1 for a fallback that cannot reuse the refine. Those last two are per route the user opens: every route shows its fallback, and each one opened costs up to 2 more requests.

### Fallback (UC04)

Request itineraries departing 1 minute after the latest departure, or from now during a recheck (UC03 extension \*d). Take the earliest-arriving one that passes the filters and report how many minutes after the arrival time it arrives. If none exists, report that only ride-hailing remains.

For the leave-latest route this is the question the search's last refine request already asked, so while the user is still planning the trip its answer is reused and the fallback costs no request. The search keeps each request with its answer for this, only as long as the route options. Runs that have left since are dropped from a reused answer. Any other route, or a fallback during a recheck, costs one request.

### Fares

Google returns no fare in Singapore (`transitFare` is empty), so `internal/fares` computes card fares from PTC's tables on data.gov.sg, embedded in the binary. core gets them as a `FareFunc` for the user's fare type, so core does not import fares.

| Data | Source | Embedded as |
| --- | --- | --- |
| Trunk bus fares | `d_828dcf144fe4f82c85c53d15a19e920f` | `fares.csv`, table `basic`: one row per distance band, one column per fare type |
| Express bus fares | `d_bf2ed06b8fcda382b0f83133b174e07f` | `fares.csv`, table `express` |
| Feeder bus fare | `d_5c9bcc72089fb094f654ebf10854feda` | `fares.csv`, table `feeder`: one flat fare per fare type |
| MRT and LRT fares | `d_2ca29f673b89e0cfddbb7c74516fa4d3` | Not embedded: checked when refreshing (below) |
| Bus service categories | DataMall BusServices: `TRUNK`, `FEEDER`, `EXPRESS`, `CITY_LINK` | `bus_services.csv` |
| Public holidays | data.gov.sg collection 691, one dataset per year | `holidays.csv` |

- **Fare types:** card fares for adult, student, senior citizen, workfare transport concession and persons with disabilities. The user's type is `users.fare_type`.
- **Whole-journey distance:** a journey is charged once, on the total distance of its rides (walking excluded), not per ride. Each ride's distance is rounded to 0.1 km, the bands' unit. Bus distances are LTA's: transitdata replaces a matched bus leg's distance with BusRoutes' `Distance` between its stops. Google's runs longer (bus 35, Tanah Merah to Changi Naval Base: 10.6 km against LTA's 9.7 km, a band apart). Train distances are Google's step `distanceMeters`. Adding per-ride fares roughly doubles the price: for 158, NE and PE from Bartley to Oasis, they add up to $4.24, while the 10.0 km total gives $1.86, matching OneMap.
- **Bus and rail:** the MRT and LRT table at "All other timings" equals the trunk bus table for every fare type and band, so one `basic` table covers both. A feeder bus counts its distance like any ride; a journey on feeder buses alone pays the flat fare.
- **Express and City Direct buses:** a journey that includes one is charged on the express table for its whole distance. That is the basic fare plus a fixed premium ($1 adult, 50–70 cents concession), but whether the premium applies once per journey or per express ride is not published, so the fare is marked approximate (shown as "~$2.49").
- **Morning pre-peak discount:** tapping in at a rail station before 7.45am on a weekday that is not a public holiday takes up to 50 cents off the rail part of the journey, never more than that part's fare. Bus rides are charged in full.
- **Free morning off-peak rides** (since 27 Dec 2025, no end date announced): tapping in at an NEL station from Kovan to Punggol Coast (NE13–NE18) or at any Sengkang or Punggol LRT station, before 7.30am or from 9.00am to 9.45am on such a weekday, makes the journey's first rail trip free. From 7.30am to 7.44am these stations get the pre-peak discount instead.
- **Rail part:** the journey's first run of train rides with no bus between them. Its fare is what it adds to the journey: the fare up to its end minus the fare before it. This reproduces PTC's worked examples. Feeder 232 then 2.6 km of NS: $1.49, or $1.28 before 7.45am, because the train's share was only 21 cents. Compassvale LRT and the NEL (3.2 km), then bus 325: $1.49, or $0.99 from 7.30am. The tap-in is taken as the train's departure; the real tap-in is a few minutes earlier, so a departure just after a cut-off may still get a discount that is not shown.
- **Approximate fares:** a journey that includes an express bus, a bus not matched to LTA's stops (charged on Google's distance) or a service LTA does not list, or a morning discount in a year whose holidays are not published yet (it assumes a working day).
- **No fare:** a ride other than bus, MRT or LRT, or one without a distance. The route then ranks last for cheapest. A walk-only route is free.
- **Refreshing:** `make lta-data` fetches all of the above. It refuses to embed the fares if the rail table stops matching the trunk table at "All other timings", or if its "Before 7.45am" band stops being the normal fare less the discount (up to 50 cents). Either means the fare rules changed and `internal/fares` needs updating. Run it after each year's fare review (fares change in late December) and when next year's holidays are published.
- **Checking:** tests use PTC's four pre-peak examples (adult, senior and student, regular and discounted) and the Bartley to Oasis fare. Live: Bartley to Oasis $1.86; Punggol to Dhoby Ghaut boarding before 7.30am, $0.00; Sungei Gedong Camp to Changi Naval Base, $2.57, the over 40.2 km cap.

### Rechecks (UC03)

A recheck is cheap by default and only becomes a full re-route when the plan breaks.

- **Cheap recheck:** uses only what the trip stores (see Storing trips) and LTA, never Google. If the route key's first transit leg is a bus, fetch Bus Arrival v3 for that stop and service, and compare the ETAs with the stored boarding deadline. Then run the train disruption check on the stored stations.
- **Boarding deadline:** the latest time the user can board the planned bus and keep the planned connections, worked out once when the trip is saved. It is the planned boarding time plus the planned wait at the next boarding: the next transit leg's start, minus the bus's arrival there and any walk between. If the bus is the last transit leg, use the slack before the arrival time instead.

| Live ETAs vs boarding deadline | Meaning | Outcome |
| --- | --- | --- |
| At least one ETA at or before the deadline, and at least one after it | Live data covers the deadline | New latest departure = latest ETA at or before the deadline, minus the walk to the stop (stored) |
| Every ETA after the deadline | No bus arrives in time | Full re-route |
| Every ETA at or before the deadline, or no data | Live data does not reach the deadline yet | Keep the scheduled latest departure; messages not live |

- **Live flag:** an ETA with `Monitored` 0 comes from the schedule, and messages built from it are marked as not live.
- **Full re-route:** run the latest-departure search again from now, drop itineraries affected by the disruption that triggered it, and take the leave-latest option.
- **First leg by train:** DataMall has no live train arrival API, and its GTFS Realtime trip updates only cover disruptions. So keep the stored latest departure and rely on the disruption check.
- **No bus data:** Bus Arrival returns no data at all when a service is not running. Treat that as no live ETA, not as an error.

The recheck returns one of: unchanged, moved later, moved earlier by less than 2 minutes, moved earlier by 2 minutes or more, re-routed, or no on-time option. The jobs package maps each outcome to a message, as in UC03.

### Train disruption check

Train Service Alerts reports major disruptions as `Status` 2, with one `AffectedSegments` entry per affected line. Minor delays keep `Status` 1 and appear only as free-text `Message` entries, which also carry non-train advisories such as bus diversions.

A trip is affected when all three hold:

1. `Status` is 2.
2. An `AffectedSegments` entry's `Line` maps to the line of a rail leg on the trip's route, using the table below.
3. That entry's `Stations` list shares at least one station code with the leg's boarding, alighting or passed stations (stored with the trip). When the stations passed are unknown (see Stop and station codes), any affected station on the leg's line counts, which can re-route unnecessarily but never misses a disruption.

Before matching, alert station codes `CE1` and `CE2` are mapped to `CC34` (Bayfront) and `CC33` (Marina Bay). LTA's Train Station Codes file still lists the old Circle Line Extension codes, while leg stops use CC34 and CC33, so an alert in either form matches.

`Direction` is ignored in the MVP. A disruption in the opposite direction can cause an unnecessary re-route, but a real one is never missed. `Message` entries never trigger a re-route. One whose text contains a line code on the trip (e.g. NEL, or a loop code such as SWL) is added to the alert as a note.

| Leg line (Google `nameShort`) | Train Service Alerts `Line` |
| --- | --- |
| EW, CG | EWL |
| NS | NSL |
| NE | NEL |
| CC (CC1 Dhoby Ghaut to CC34 Bayfront; the loop closed in 2026) | CCL |
| DT | DTL |
| TE | TEL |
| BP | BPL |
| SK | STL |
| PG | PTL |

Google names the three LRT systems `BP` (Bukit Panjang), `SK` (Sengkang) and `PG` (Punggol), as checked on live answers.

Station Crowd Density uses different codes for the same LRT lines (SLRT, PLRT), so the mapping comes from Train Service Alerts only.

## Data model

Six app tables: users, places, trips, trip checks, conversations and API tokens. No Google route results are stored (see Storing trips). river creates its own job tables in the same database.

`users` and `places` reference each other, so `users` is created first without its home foreign key, which is added with `ALTER TABLE` once `places` exists.

```sql
CREATE TABLE users (
    id                bigserial PRIMARY KEY,
    telegram_user_id  bigint  NOT NULL UNIQUE,  -- candidate key
    telegram_chat_id  bigint  NOT NULL,
    home_place_id     bigint,                   -- NULL until onboarding sets a home (UC08)
    bus_on            boolean NOT NULL DEFAULT true,
    mrt_on            boolean NOT NULL DEFAULT true,
    lrt_on            boolean NOT NULL DEFAULT true,
    fare_type         text    NOT NULL DEFAULT 'adult'
        CHECK (fare_type IN ('adult','student','senior','workfare','disability')),
    buffer_minutes    int     NOT NULL DEFAULT 10   CHECK (buffer_minutes BETWEEN 0 AND 60),
    lead_minutes      int     NOT NULL DEFAULT 15   CHECK (lead_minutes BETWEEN 5 AND 120),
    max_walk_m        int     NOT NULL DEFAULT 1000 CHECK (max_walk_m BETWEEN 100 AND 5000),
    created_at        timestamptz NOT NULL DEFAULT now(),
    CHECK (bus_on OR mrt_on OR lrt_on)          -- at least one mode on
);

CREATE TABLE places (
    id           bigserial PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    label        text,                      -- the place's name
    saved_label  text,                      -- the user's own name for it, e.g. 'Work'; NULL unless saved (UC10)
    lat          double precision NOT NULL,
    lng          double precision NOT NULL,
    address      text,
    postal_code  text,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX places_user_saved_label
    ON places (user_id, lower(saved_label)) WHERE saved_label IS NOT NULL;

ALTER TABLE users
    ADD CONSTRAINT users_home_place_fk
    FOREIGN KEY (home_place_id) REFERENCES places(id);

CREATE TABLE recurring_trips (
    id               bigserial PRIMARY KEY,
    user_id          bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    origin_place_id  bigint NOT NULL REFERENCES places(id),
    dest_place_id    bigint NOT NULL REFERENCES places(id),
    arrive_minute    smallint NOT NULL CHECK (arrive_minute BETWEEN 0 AND 1439), -- minutes after midnight, SGT
    days             smallint NOT NULL CHECK (days BETWEEN 1 AND 127), -- a bit per day, 64 for Monday to 1 for Sunday
    next_arrive_by   timestamptz NOT NULL, -- the arrival to be planned next
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (origin_place_id <> dest_place_id)
);
CREATE INDEX recurring_trips_user ON recurring_trips (user_id);

CREATE TABLE trips (
    id                 bigserial PRIMARY KEY,
    user_id            bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    origin_place_id    bigint NOT NULL REFERENCES places(id),
    dest_place_id      bigint NOT NULL REFERENCES places(id),
    arrive_by          timestamptz NOT NULL,
    route_key          text NOT NULL,       -- see Route key; the chosen route
    latest_departure   timestamptz NOT NULL,
    safe_departure     timestamptz,
    first_board_at     timestamptz NOT NULL, -- planned boarding of the first bus or train
    board_deadline     timestamptz,         -- first leg by bus only; see Rechecks
    rail_stations      text[] NOT NULL DEFAULT '{}', -- LTA codes ridden through, for the disruption check
    alert_at           timestamptz NOT NULL,
    alert_message_id   bigint,              -- Telegram message to edit
    alert_sent_at      timestamptz,
    leave_now_sent_at  timestamptz,
    recurring_trip_id  bigint REFERENCES recurring_trips(id) ON DELETE SET NULL,
    plan_version       integer NOT NULL DEFAULT 0, -- goes up when a moved place replans the trip
    fallback_sent_at   timestamptz,
    status             text NOT NULL DEFAULT 'scheduled'
        CHECK (status IN ('scheduled','on_the_way','cancelled','missed','expired')),
    created_at         timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX trips_user_scheduled
    ON trips (user_id) WHERE status = 'scheduled';

-- One trip per arrival of a recurring trip, however often its job is retried
CREATE UNIQUE INDEX trips_recurring_arrival
    ON trips (recurring_trip_id, arrive_by) WHERE recurring_trip_id IS NOT NULL;

CREATE TABLE trip_checks (
    id                bigserial PRIMARY KEY,
    trip_id           bigint NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    checked_at        timestamptz NOT NULL,
    kind              text NOT NULL CHECK (kind IN ('cheap','full')),
    live              boolean NOT NULL,
    outcome           text NOT NULL,
    latest_departure  timestamptz
);

CREATE TABLE conversations (
    user_id     bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    flow        text NOT NULL,              -- e.g. 'plan_trip', 'set_home'
    step        text NOT NULL,
    data        jsonb NOT NULL DEFAULT '{}',
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_tokens (
    name        text PRIMARY KEY,           -- e.g. 'onemap'
    token       text NOT NULL,
    expires_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now()
);
```

Notes:

- **users.home\_place\_id:** NULL until onboarding is done. `/start` creates the user row first, so the set-home conversation has a user to belong to. A user without a home is sent to UC08 before the menu or a new recurring trip.
- **users.lead\_minutes:** `bot.User.LeadMin`, not part of `core.Prefs`, since routing does not use it. Always used for the alert time; trips do not store their own, and UC02 does not ask for one. It is set in `/prefs` (UC05). The minimum of 5 keeps the alert before the leave-now message, which goes 2 minutes before the latest departure.
- **places.saved\_label:** set on a saved place, at most 10 per user (`bot.MaxSavedPlaces`). A trip from or to a saved place points at that row, so `DeletePlace` can refuse while a trip uses it. Deleting only clears the label, since past trips may refer to the row. Editing a location, home's included (`MovePlace`), updates the row, so what points at it follows. The bot first plans the trips still to leave again (`Planner.Replan`), and saves them in the same transaction, with their alerts due again and their jobs run at once. If one cannot be planned, nothing is saved. Trips under way or over get a copy of the old place.
- **trips.alert\_at:** latest departure minus `users.lead_minutes`, recomputed whenever either changes.
- **trips.status:** `scheduled` while alerts are active. It becomes `on_the_way`, `cancelled` or `missed` from the user's buttons, and `expired` once the latest departure passes. Past trips are kept.
- **trip\_checks:** one row per recheck. This records how the latest departure moved, which supports the accuracy measurement for the portfolio write-up.
- **conversations:** holds the user's place in a multi-step flow, including place candidates from UC07 and route options from UC01, so a restart mid-conversation loses nothing.
- **Storing trips:** Google's terms forbid storing route results (see Google pricing, quotas and terms), so a trip keeps no itinerary. It keeps:
  - **the route key**, made of LTA codes, service numbers and line names: public facts, not Google content;
  - **times we worked out** from the chosen run: latest and safe departure, planned first boarding, and the boarding deadline. The walk to the first stop is `first_board_at` minus `latest_departure`;
  - **`rail_stations`**: the LTA station codes the route boards, alights at or passes on MRT and LRT legs;
  - **the places**, through `origin_place_id` and `dest_place_id`. Their coordinates come from OneMap or the user's shared location, not Google, so the 30-day limit does not apply.

  `core.NewTripPlan` works these out from the chosen run. Rechecks use only these and LTA. Where the full route is shown again (a trip opened from `/trips`, the alert's leg summary), the bot asks Google again from the places and `arrive_by`, 1 request, and shows the run whose route key matches, the one leaving nearest the stored latest departure (`Planner.TripRun`). The trip first shows the stored times and the route key's lines and services, then edits the steps in; if no run matches or Google is down, the first message stands. After the latest departure `/trips` still shows the trip until `arrive_by`, so `TripRun` keeps runs that have left; Google still returns them (checked 19 Dec 2026). A full re-route replaces all of these values.
- **conversations.data and route options:** the options shown for an ad-hoc trip are Google results, held only until the user picks one or leaves the flow, then cleared, so they live for minutes.
- **api\_tokens:** one row per external API that issues expiring tokens; for now only OneMap, for reverse geocode. A restart reuses a stored token that is still valid instead of fetching a new one.

## Rechecks and alerts

> **Built so far** (`internal/jobs`, `internal/lta`, `core.Rechecker`): everything in this section except the trip buttons (I'm on my way, Cancel trip, Missed it), which alerts do not carry yet. `/trips` offers Cancel trip, but not Missed it. Two choices made while building it: the alert gives times only, no "in 5 min", since it is edited in place and a relative time would go stale between edits; and a new route found when the alert is due is sent as the alert, rather than as a second message.

Each scheduled trip has exactly one pending river job, `RecheckTrip{TripID}`. Each run rechecks the trip, sends any messages that are due, and schedules the next run. This one job type covers rechecks, the alert, the leave-now message and the fallback.

### When the job runs

- **First run:** when the trip is saved (UC02), at whichever is earlier: the alert time, or 30 minutes before the latest departure.
- **Next run:** the earliest of the next recheck (5 minutes later, or 1 minute later in the last 10 minutes), the alert time if the alert is unsent, and the leave-now time if that message is unsent.
- **Last run:** when the latest departure passes, or a recheck finds no on-time option. The job sets the trip to `expired` or sends the fallback, and schedules nothing more.
- **Cancelled trips:** the job loads the trip first and exits if its status is no longer `scheduled`. This covers the I'm on my way, Cancel trip and Missed it buttons.

Each run reads `users.lead_minutes` to compute the alert time, so a change in `/prefs` applies to every scheduled trip. Saving a new lead time also makes the job of each trip whose alert is unsent run at once, since it may be waiting for a time that is now too late. A run before rechecks are due to start only waits again, until the first-run time above. The job is enqueued as unique per trip, so a retry or a double save cannot create two.

### Planning recurring trips

A recurring trip (UC11) stores no route, since Google's terms forbid it. Each arrival has a river job, `PlanRecurring{SeriesID, ArriveBy}`, due 2 hours plus the user's lead time before it (`core.PlanAhead`). It takes the route that leaves latest (`Planner.PlanTrip`), schedules an ordinary trip with its own `RecheckTrip` job, then moves `next_arrive_by` on and adds the job for the next arrival, in one transaction (`store.AdvanceSeries`).

- **A job per arrival,** not one that snoozes for ever: river counts a job's failures over its whole life, waits longer after each and gives up in the end.
- **Retries:** `ScheduleTrip` returns the trip already saved for an arrival, even a cancelled one, so a retry never makes a second. A job whose arrival is no longer `next_arrive_by` ends.
- **Failures:** while Google is down the job retries 3 times, a few minutes in all. After that, or if nothing arrives on time or the user has 10 trips, it tells the user and goes on to the next arrival.
- **Moved places:** a trip planned from a place that moved meanwhile is refused, and planned again at once.
- **Changed lead time:** runs the waiting jobs at once, as for `RecheckTrip`; each waits again if it is early.
- **Downtime:** arrivals that passed while the bot was down are skipped.

### What each outcome does

| Recheck outcome | Telegram action |
| --- | --- |
| Unchanged | None |
| Moved later, or earlier by less than 2 minutes | Edit the sent alert silently |
| Moved earlier by 2 minutes or more | Send an update with sound, or send the alert now if its new time has passed |
| Re-routed after disruption | Send the new route and latest departure |
| No on-time option | Send one fallback message with the next option, how late it arrives and a ride-hailing suggestion, then stop |
| Live data unavailable | Keep the stored times and mark messages as not live |

The job records `alert_sent_at`, `leave_now_sent_at` and `fallback_sent_at` straight after each send, and checks them before sending. Telegram sits outside the database transaction, so a crash between sending and recording can resend one message on retry. That is preferred over the opposite order, which could lose an alert.

A moved place can replan a trip while its job is running (UC10 5a). `trips.plan_version` goes up when that happens, and the job's updates name the version it loaded, so they change nothing if it is out of date. The job checks the version before it sends anything and before it snoozes, and starts over at once if the trip was replanned.

### One recheck

```mermaid
sequenceDiagram
    participant R as river
    participant J as RecheckTrip job
    participant S as store
    participant C as core
    participant L as LTA DataMall
    participant T as Telegram
    R->>J: run at scheduled time
    J->>S: load trip
    alt status is not scheduled
        J-->>R: done, no next run
    else scheduled
        J->>C: recheck trip
        C->>L: bus arrivals, train alerts
        L-->>C: live data
        C-->>J: outcome and new latest departure
        J->>S: save trip check and new times
        J->>T: send or edit message, if due
        J->>R: schedule next run
    end
```

## Telegram interaction

The bot uses long polling for the MVP, so it needs no public HTTPS endpoint. Each update is handled by command, by a button tap, or by the user's current conversation step.

### Commands

| Command | Use case |
| --- | --- |
| `/start` | UC12 Use Menu, and from there UC01 Find Latest Departure and UC02 Set Up Trip Alert. Registers a new user, and runs UC08 first if they have no home. There is no `/plan`: it could only mean an ad-hoc trip, when the user may want a recurring one |
| `/trips` | UC09 View Scheduled Trips: a list, then one trip with Cancel trip and Missed it buttons |
| `/recurring` | UC11 Manage Recurring Trips |
| `/places` | UC10 Manage Places, and from there UC08 Change Home. |
| `/prefs` | UC05 Set Route Preferences |
| `/cancel` | Leave the current conversation flow |

### Conversation state

Multi-step flows such as planning a trip keep their state in the `conversations` table: the flow name, the current step, and data collected so far. When a text message or location arrives, the bot loads the user's conversation and passes the input to that step's handler. A new command replaces the current conversation.

Everything that differs between steps is in one `stepBehaviour` per step (`internal/bot/stepbehaviour.go`): the message it shows, what its buttons do, and what typed text or a location does, if the step takes any. Shared code looks the current step up with `behaviourOf` instead of switching on it. `session.showNextStep` and `session.redoStep` are the only ways to change step, so the stored step always matches the message shown. To add a step, add its constant in `state.go`, a function building its behaviour in its flow's file, and a case in `behaviourOf`.

A conversation untouched for an hour is abandoned. The bot deletes these at start-up and every 10 minutes after (`Bot.RunCleanup`), using `updated_at`, which every save sets. Abandoned planning conversations hold Google results (the route options, safe departures and fallbacks), and these are kept only while the user chooses. The abandoned prompt's buttons then answer "This button has expired". A step in progress during a cleanup run saves the conversation again with a new `updated_at`, so the run cannot cut it short.

### Arrival time picker

The arrival time is picked with buttons in three steps:

1. **Day:** Today or Tomorrow.
2. **Hour:** a 4 by 6 grid. For today, hours that have passed are hidden.
3. **Minute:** 00, 10, 20, 30, 40 or 50. For the current hour, minutes that have passed are hidden.

The time is checked again on submit, since the clock moves while the user picks (UC01 extension 6a).

### Buttons

Telegram limits a button's callback data to 64 bytes, so buttons carry only short references:

| Button | Callback data | Looked up from |
| --- | --- | --- |
| Day | `day:0` (today), `day:1` (tomorrow) | none |
| Hour | `hr:<0-23>` | none |
| Minute | `min:<00-50>` | none |
| Back (hour and minute pickers, chosen route, entering a location) | `back` | the current conversation step |
| Home or a saved place, as a start or destination (UC01 3) | `sp:0`, `sp:<place id>` | `users`, `places` |
| Other location (UC01 3a) | `other` | none |
| Change start, Change destination (UC01 8a), Change arrival time (8b) | `from`, `to`, `when` | none |
| Place candidate (UC07) | `pick:<index>` | candidates stored in `conversations.data` |
| None of these | `pick:none` | none |
| Route option (UC01) | `opt:<index>` | options stored in `conversations.data` |
| Home or a saved place (UC10) | `sp:0`, `sp:<place id>` | `users`, `places` |
| Add place (UC10) | `add` | none |
| Edit label, Edit location, Delete (UC10) | `label`, `move`, `del` | the place open, in `conversations.data` |
| A recurring trip, Add, Delete (UC11) | `rt:<id>`, `add`, `del` | `recurring_trips` |
| Day of the week, Select all, Clear all, Done (UC11) | `wd:<0 Monday to 6 Sunday>`, `wd:all`, `wd:none`, `wd:done` | the days picked, in `conversations.data` |
| Set alert (UC02) | `alert` | the chosen option and its safe departure in `conversations.data` |
| Yes / No | `yes`, `no` | the current conversation step: confirm a place, use the saved place there, save a location, set an alert, replace home, search with all modes, keep new preferences |
| Preference | `pref:<field>:<value>`, e.g. `pref:bus:off`, `pref:buffer:15` | `users` |
| I'm on my way | `trip:<id>:going` | `trips` |
| Cancel trip | `trip:<id>:cancel` | `trips` |
| A trip in the `/trips` list | `trip:<id>:show` | `trips` |
| Back to the `/trips` list | `trip:list` | `trips` |
| The same, in a list opened from the menu | `trip:<id>:mshow`, `trip:mlist` | `trips` |
| Back from that list to the menu | `trip:menu` | none |
| Menu (UC12) | `menu:<button>` | the menu to go back to, in `conversations.data` |
| Missed it | `trip:<id>:missed` | `trips` |

Every handler checks that the trip belongs to the user who tapped it.

Telegram cuts long button text in the middle, so lists (place candidates, route options, trips) are numbered in the message, and their buttons carry only the numbers.

A button tap never sends a new message: whatever the bot says in answer is edited into the tapped message, and what one tap says in several steps (the answer, a notice such as "Home set", the next prompt) is joined into it. Only typed text, a shared location or a command sends a new message, so the chat grows by one message per thing the user types.

Trip buttons, including the `/trips` list, work whatever the conversation is doing, and leave it as it is. Cancel trip works for as long as its trip is scheduled. Of the rest, only the buttons of the conversation's current prompt message are live: the conversation stores that message's ID, and a tap on any other message's buttons is refused with "This button has expired" and its buttons removed. The arrival time picker is one message, edited in place from day to hour to minute. So are the route options: tapping one edits the message into that route, and Back edits it into the options again. The route shows its UC04 fallback as its own section, below the legs. Each option's safe departure and fallback are kept in `conversations.data` once found, so picking it again costs no request.

### Messages

- **Route options:** each distinct route with the options it wins, its latest departure, rides, walking distance and fare, and an `opt:` button.
- **Alert:** destination, latest departure, safe departure, ETA of the first bus or train (live from Bus Arrival, or the stored planned boarding), the lines and services from the route key, and the trip buttons. Times not yet covered by live data are marked as estimates. Its message ID is saved so later changes can edit it.
- **Silent edits:** small changes edit the alert's text in place, with no new notification.
- **Updates, leave now and fallback:** sent as new messages with sound.

### Route map

When `MAP_URL` is set, a chosen route (UC01 9) gets a **🗺 Map** button beside Set alert. It is a Telegram Mini App button: it opens `MAP_URL/map?m=<message ID>` inside Telegram, a page served by `internal/web` from the bot's own process.

1. The page sends Telegram's signed launch data (`Telegram.WebApp.initData`) to `/api/route`, in an `Authorization: tma <initData>` header.
2. The server checks its HMAC-SHA256 hash, keyed with the bot token (Telegram's "Validating data received via the Mini App"), and that it is under an hour old. That gives the Telegram user, so no one can read another user's route.
3. It answers that user's chosen route, read from their conversation, but only while message `m` still shows it: once the user goes back, picks another route, sets an alert or starts another command, the button's route is gone (404). An old button never shows a different route.
4. The page draws each leg with Google's polylines (walks dotted, buses blue, trains in their line's colour), the stops passed, and a list of legs that zooms to each.

The route stays a Google result held only while the user chooses, as before: nothing new is stored.

## External APIs

| API | Used for | Auth | Called by |
| --- | --- | --- | --- |
| OneMap search (`/api/common/elastic/search`) | UC07: place name, postal code or address to coordinates | None | bot |
| OneMap reverse geocode | UC07: Telegram location to nearest address | Token | bot |
| Google Routes API, `computeRoutes` (transit) | UC01, UC04, full re-routes: up to 6 itineraries for an arrival or departure time | API key (`X-Goog-Api-Key`), field mask header | core via google adapter |
| LTA DataMall BusStops, BusRoutes, BusServices | Bus stop codes, service stop order and distances, service categories, snapshotted by `make lta-data` | AccountKey header | cmd/ltasnapshot only |
| LTA DataMall static data, Train Station Codes | Station codes, snapshotted by `make lta-data` | None | cmd/ltasnapshot only |
| data.gov.sg fare tables and public holidays | Card fares, holidays, snapshotted by `make lta-data` | None (rate limited; it retries on 429) | cmd/ltasnapshot only |
| LTA DataMall Bus Arrival | Cheap rechecks: live ETAs at the first bus stop, with Monitored (1 = bus location, 0 = schedule). Path /ltaodataservice/v3/BusArrival | AccountKey header | core via lta adapter |
| LTA DataMall Train Service Alerts | Rechecks: Status and AffectedSegments (line and stations); Message as notes only. Path /ltaodataservice/TrainServiceAlerts | AccountKey header | core via lta adapter |
| Telegram Bot API | Receiving updates, sending and editing messages | Bot token | bot, jobs |

### Adapter rules

- **OneMap token:** tokens expire after 3 days, so none is stored in config. `.env` holds only the account's email and password. The token is kept in the `api_tokens` table and cached in the process, so most requests do not touch the database:
  - **Start-up:** load the stored token. If it has at least an hour left, use it; otherwise fetch a new one.
  - **Fetch:** request a token with the email and password (`POST /api/auth/post/getToken`), then save it with the expiry time from the response.
  - **Refresh:** fetch a new token when less than an hour remains, or after a 401.
  - **Concurrency:** a mutex makes parallel requests share one refresh.
- **Google requests:** every request sends `travelMode: TRANSIT`, `computeAlternativeRoutes: true`, `regionCode: SG`, `languageCode: en`, metric units, and either `arrivalTime` or `departureTime`. The client is the REST one, since API keys work only over REST.
- **Search results:** OneMap search is fuzzy and can return hundreds of matches. It has no popularity or score, and sorts each page of 10 by name. The adapter returns the raw matches of up to 3 pages and the found count; core ranks them by name (exact, MRT and LRT stations, names whose initials are the query, names starting with it, others, and last minor places such as viaducts and taxi stands) and removes duplicates within 20 metres. At most 2 places with one name stay near the top, as a name can belong to a whole estate. One match is confirmed with the user, 2 to 5 are shown as buttons, and for more than 5 the best 5 are shown with an invitation to add detail.
- **Search retry:** a search that finds nothing is tried once more without "blk" before a block number, and with "NUS" spelled out, since OneMap understands neither. A search that names an MRT or LRT station (from the bundled LTA list) without finding it is followed by one for its full name, e.g. "Jurong East MRT" for "Jurong East".
- **Timeouts:** Google calls time out after 10 seconds, other calls after 5. A search's requests run one after another, since each depends on the last.
- **Retries:** one retry after 300 ms for network errors, timeouts and 5xx responses. No retry for 4xx, including Google's 429 (quota).
- **Caching:** train service alerts are cached for 60 seconds and shared across trips. Bus arrivals are not cached across stops.

### Google pricing, quotas and terms

- **Price:** with the field mask above (no polylines), requests bill as Compute Routes Essentials: 10,000 free a month, then US$5 per 1,000. A plan usually costs 2 requests and a full re-route 2 more, so the free tier covers a few thousand plans a month.
- **Quotas set on the project:** ComputeRoutes 300 a day and 60 a minute; Route Matrix 0. A quota error (429) is not retried, and the user is told routing is unavailable.
- **Attribution:** every message showing a Google route ends with "Routes: Google Maps".
- **No other map:** Google results must not be shown on a non-Google map. The route map (see Route map) draws them with the Maps JavaScript API, on a Google map.
- **Polylines:** asked for only when the route map is on (`MAP_URL`). They may move requests to a higher SKU than Essentials: check the Routes API billing page before turning the map on.
- **No caching:** results must not be stored, except latitude and longitude for up to 30 days. Trips store only the route key, LTA codes and times we worked out (see Storing trips).
- **No text-to-speech** of the results.

### Findings from OneMap tests (15 Dec 2026)

OneMap routing is no longer used; its rows are kept for the record. OneMap search, reverse geocode and the LTA rows still apply.

| API | Finding | Design consequence |
| --- | --- | --- |
| OneMap routing | `arriveBy=true` is ignored; the response still echoes `arriveBy: false` | Search forwards from several departure times |
| OneMap routing | `numItineraries` must be 1 to 3; larger values return an error | At most 3 itineraries per call |
| OneMap routing | Each call returns the first run of each of 1 to 3 routes after the requested time; the same run can appear in consecutive calls | Pool several calls; remove duplicates by route key and departure time |
| OneMap routing | A route can be missing from one call and back in a later one (bus 158 at 12:16, back at 12:25), even when nothing returned is clearly better | A missing route says nothing; the search stays conservative |
| OneMap routing | Responses include OpenTripPlanner 2 paging fields, but paging is not supported and the values are inconsistent | Ignore `metadata` and page cursors |
| OneMap routing | `transit` can return only the best route: the LRT alone for Keat Hong to Bukit Panjang and Punggol Point to Waterway Point, though buses also work | Choose OneMap's mode from the user's filters |
| OneMap routing | `mode` expands to: transit → `TRANSIT,WALK`; bus → `BUS,WALK`; rail → `TRAM,RAIL,SUBWAY,FUNICULAR,GONDOLA,WALK` | Rail requests include LRT |
| OneMap routing | LRT legs are `TRAM` with `routeType` 0 on all three systems (BP, PE/PW, SE/SW); MRT legs are `SUBWAY` with `routeType` 1 | LRT filter checks for TRAM legs |
| OneMap routing | `startTime` is timed so the user reaches the first stop just as the bus or train is due | The search can compare `startTime` values directly |
| OneMap routing | `route` varies: "BP", "PUNGGOL LRT SYSTEM", "28", "SMRT BUS 67"; `routeShortName` is consistent | Use `routeShortName` everywhere |
| OneMap routing | Bus service numbers include letters: 34A, 84W, 84G | Store service numbers as strings |
| OneMap routing | Transit legs use the station code of their own line (`CC9` and `EW8` at Paya Lebar, `NE17` and `PTC` at Punggol), with a walk leg between them; `PTC` and `STC` are LRT station codes | Route keys and the disruption check use leg stop codes directly; no code mapping table |
| OneMap routing | Changi Airport trips have a separate CG leg boarding at `EW4`, with its own `tripId` and a wait at Tanah Merah | A real transfer; the line comes from the leg, not the stop code |
| OneMap routing | `showIntermediateStops=true` returns each intermediate stop with its `stopCode` | The disruption check reads intermediate stops directly |
| OneMap routing | `walkDistance`, `transfers` and `fare` are the same for every run of a route; `tripId` numbers are not in time order; `stopIndex` differs between trip patterns of one line | Route attributes belong to the route key; keep `tripId` and `stopIndex` out of the key |
| OneMap routing | `duration` = `walkTime` + `transitTime` + `waitingTime` | Walking plus riding is a route's minimum duration |
| OneMap routing | `fare` is a string and sometimes "info unavailable", with no clear pattern: bus 67 had none, bus 974 had $1.28 | Compute fares from the data.gov.sg tables |
| OneMap routing | Bus legs carry `stopCode` (e.g. 62081) and `routeShortName` (e.g. 129) | These feed LTA Bus Arrival directly |
| OneMap routing | `start` and `end` must be `lat,lng`, with the comma URL-encoded as `%2C` | Build query strings with `url.Values`, which encodes the comma |
| OneMap routing | Times are Unix milliseconds | Convert to Asia/Singapore |
| OneMap routing | After the last train and bus, the only result is a walk-only route, e.g. 6.9 km and 83 minutes at 2 AM | Itinerary filter 2 drops long walk-only routes |
| OneMap routing | A date a year ahead is accepted, despite the documented 1-month limit, and returns today's timetable | Itinerary filter 1 limits trips to today and tomorrow |
| OneMap routing | `maxWalkDistance` is not echoed and is ignored; `walkLimitExceeded` stays false on a 6.9 km walk | Itinerary filter 3 enforces the user's maximum |
| OneMap search | Typos such as "Bedpk" still match; "Bedok" returns 866 results; The Interlace returns all its blocks; "216B Bidadari" returns one | Confirm single matches; offer the best 5 above that |
| OneMap reverse geocode | Returns nothing along Lim Chu Kang Road; returns several blocks at The Interlace | Route from the user's own pin; show the nearest address or "Shared location" |
| LTA Train Service Alerts | Normal service returns `Status` 1 with empty `AffectedSegments`; `Message` held a bus 170 diversion | Detect disruptions only from `Status` 2 and `AffectedSegments` |
| LTA Train Service Alerts (guide v6.11) | Minor delays appear only as `Message` text with `Status` 1, e.g. "SWL - Additional travelling time of 15 minutes" | Show matching messages as notes; never re-route on them |
| LTA Train Service Alerts (guide v6.11) | Line codes are EWL, NSL, NEL, CCL, DTL, TEL, BPL, STL, PTL; CCL includes the Bayfront and Marina Bay extension | Map from `routeShortName` in the train disruption check |
| LTA Bus Arrival v3 (guide v6.11) | Each ETA has `Monitored` (1 = bus location, 0 = schedule); no response at all outside operating hours; `NextBus2` and `NextBus3` blank near the last bus | Mark scheduled ETAs as not live; treat an empty response as no live ETA |
| LTA Train Station Codes (DataMall static data, saved Jan 2025) | `PTC` and `STC` are Punggol and Sengkang on the LRT, as in OneMap; Bayfront and Marina Bay are still listed as `CE1` and `CE2`, while OneMap returns `CC34` for Bayfront | Prefer CC codes on CC legs; map `CE1` and `CE2` to `CC34` and `CC33` in the disruption check |
| LTA Bus Services (guide v6.11) | Only dispatch frequency ranges (e.g. 10-16 min) and first and last bus times are published, not bus timetables | OneMap's bus times are probably estimates; rely on live rechecks for bus-first routes |
| LTA DataMall (guide v6.11) | No live train arrival API; GTFS Realtime trip updates cover disruptions only | Train legs use the schedule plus the disruption check |
| data.gov.sg fare tables | Five card fare types; the MRT and LRT table has an early-morning weekday band, exactly the normal fare less up to 50 cents; the feeder bus table is one flat fare; trunk bus and MRT/LRT card fares are identical by distance for every fare type; express fares are trunk fares plus a fixed premium per fare type; the rail table spells "Persons with diabilities" | `users.fare_type` uses these five types; fares depend on departure time; one lookup on total journey distance |
| OneMap routing vs fare tables | Looking up the total transit distance matched OneMap's fare for 4 of 5 itineraries; the fifth was 4 cents lower | Compute fares on whole-journey distance |
| PTC fare rules (16 Dec 2026) | The pre-peak discount is "$0.50 or the fare for the train trip of the journey, whichever is lower", and bus rides keep their fare; since 27 Dec 2025 NE13–NE18 and the Sengkang and Punggol LRT give a free first rail trip before 7.30am and 9.00–9.45am; City Direct services charge express fares | Discount only the rail part; model the free rides |

### Findings from Google Routes API tests (16 Dec 2026)

Routing moved from OneMap to Google Routes API (`computeRoutes`, `travelMode: TRANSIT`), through the Go client `cloud.google.com/go/maps/routing/apiv2` (REST client, API key, field mask sent as the `X-Goog-FieldMask` header). Tested on four trips for the next day:
- Sungei Gedong Camp → Changi Naval Base by 13:10
- Bartley → Oasis by 13:00
- Serangoon → Punggol by 15:00
- NUS School of Computing → Aviation Park by 13:00

| Area | Finding | Consequence |
| --- | --- | --- |
| Arrive-by | `arrivalTime` works. On all four trips, the latest departure in the arrive-by answer was the latest on time: asking for departures one minute later gave only late arrivals | A search is one arrive-by request plus one refine request, not a probe, a window and a refine |
| Transfers | Routes with 3 transfers come back. Sungei Gedong: 975 → DT → EW → 35, leaving 10:13:07 (OneMap's best was 09:54:48) | Fixes OneMap's 2-transfer limit |
| Alternatives | `computeAlternativeRoutes` returns up to 6 itineraries, not 3. They mix different routes and the same route at different times, in no particular order | Pool them as before; the earlier runs often already cover the safe departure |
| Timetable | Times differ from OneMap's by a few minutes (Bartley 12:22:34 vs 12:27:02; Serangoon 14:41:45 vs 14:44:30). By Google's own data the next run is late | Google's times are the source; no comparison with OneMap |
| Walking | Google suggests routes with long walks (1.8–2.3 km on NUS → Aviation Park) | Our walk filter and the walk-exceeds plan result stay |
| Leg modes | MRT is `SUBWAY`, LRT is `TRAM`, bus is `BUS`. `nameShort` is the line code (`NE`, `CC`, `EW`, `DT`, `NS`) or the bus service (`975`). The LRT systems are `BP`, `SK` and `PG` (OneMap said `PE`/`SW` and so on, by loop) | Map to core's own leg modes; LRT station codes come from station names |
| Stops | Only `name` and a location; no stop codes or intermediate stops (`stopCount` only). Station names are plain ("Serangoon", "Bukit Panjang"). Bus stop names are LTA's descriptions, which matched for 18 of 19 stops; the exception is "Punggol Interchange" vs LTA's "Punggol Int" | Codes come from LTA data |
| Stop locations | Usually within 5 m of LTA's bus stop, but up to 167 m (Tanah Merah Stn Exit 2 → 85091, with another stop 169 m away). The stop across the road is often 27–75 m away | Match among the stops the service calls at (LTA BusRoutes), by name first, then by distance, never by distance alone |
| Times | Transit steps give UTC departure and arrival times. Walk steps give only `staticDuration`. Leave = first departure − walks before it; arrive = last arrival + walks after it. The leg's `duration` matches this; the route's `duration` was 12 min longer on every Sungei Gedong route, unexplained | Derive times from the steps; ignore the route `duration` |
| Fares | `travelAdvisory.transitFare` is an empty object | Fares come only from the data.gov.sg tables |
| Billing | The field mask without polylines bills as Compute Routes Essentials (10,000 free a month). Quotas: 300 a day, 60 a minute, Route Matrix 0 | About 2–3 requests per plan |
| Quota per user | "ComputeRoutes per minute per user" started at 0, which made every call fail with 429 | Set to 60; check it on a new project |
| Stop count | `stopCount` agreed with LTA code order on every NE, DT, EW, NS and CC ride tested (DT1 to DT14: 13). HarbourFront to Bayfront on the CC is 5 stops, through CC30-CC33 | Check stations passed against it |
| Circle Line stage 6 | Google routes through Keppel, Cantonment and Prince Edward Road (open 2026); LTA's station file does not list them | Added to the station table by `cmd/ltasnapshot` |
| Station file | DataMall's PublicTransportRelated copy of Train Station Codes is from Jun 2023 (no TEL stage 4, Punggol Coast, Hume or Teck Lee); the Geospatial copy is from Jan 2025 | Snapshot the Geospatial copy |
| Bus static files | DataMall's BusStops, BusRoutes and BusServices zips are samples (4 stops, 148 route rows, 7 services) | Snapshot buses from the API |
| Cross-border routes | Google routes Singapore trips through Johor Bahru when quicker: Tuas Checkpoint to Woodlands Checkpoint by CW6 and J33 (Causeway Link), then 170X from JB Sentral. LTA's data lists the Johor stops of 160, 170, 170X and 950 | Drop itineraries that leave Singapore |
| Bus distances | A bus step's `distanceMeters` runs longer than LTA's route distance: 975, 16.6 km against 16.4 km; 35, 10.6 km against 9.7 km | Charge bus fares on BusRoutes distances |

### Failure handling

| Failure | Behaviour |
| --- | --- |
| Google routing down or over quota while planning an ad-hoc trip (the first request fails) | Tell the user to try again later (UC01 extension 7c) |
| A later request of a search fails (from-now or refine) | Keep what the earlier requests found |
| Google routing down during a full re-route | Keep the stored route and times, mark messages as not live |
| OneMap search down | Tell the user to try again later, or to share a location |
| LTA DataMall down during a recheck | Keep the stored times, mark messages as not live (UC03 extension \*e) |
| Telegram send fails | river retries the job; sent-at timestamps prevent most duplicates |

## Testing strategy

Most tests run against core with fakes and need no network. Only contract tests call real APIs.

| Layer | What is tested | How |
| --- | --- | --- |
| core | Latest departure, route keys, route options, safe departure, fallback, recheck outcomes, mode filters | Unit tests with a fake router built from small hand-made timetables, and a fake clock. Like Google, it answers arrive-by and depart-at queries with up to 6 itineraries, can ignore the mode hint, and can hide runs or fail at given times |
| fares | Fare per fare type, distance, bus category and morning discount | PTC's worked examples as expected values; hand-built itineraries |
| google | Request building, parsing into itineraries, retries | Responses built by hand in Go, shaped like real ones but not saved Google output, because of the caching terms; a local HTTP server for the field mask, key and retry behaviour |
| transitdata | Stop and station matching | Real LTA data and stop names and locations from live Google answers: bus stops matched on 7 services, and stations passed agreeing with Google's stop counts |
| onemap, lta | Parsing responses into domain types | Saved real JSON responses in `testdata/`, including no-ETA buses and disruption alerts |
| store | Queries, the one-trip-at-a-time index | Tests against a throwaway Postgres in Docker, e.g. testcontainers-go |
| jobs | Message schedule: alert, silent edit, update, leave now, fallback, stop | Fake clock advanced step by step, fake core, fake Telegram client that records messages |
| bot | Conversation flows and button handling | Fake Telegram updates fed to handlers, asserting replies and stored state |
| Contract | Real API formats have not changed | `make try` against real Google, OneMap and LTA, run by hand, never in CI |

Example of a fake timetable test:

```go
// Bus every 10 min from 07:00, 25 min ride, 5 min walk at each end.
r := fakes.NewRouter(fakes.Every(10*time.Minute), 25*time.Minute, 5*time.Minute)
got, err := core.LatestDeparture(ctx, r, home, dest, at("08:00"), prefs)
// Leave 07:25, catch the 07:30 bus, arrive 08:00.
require.NoError(t, err)
require.Equal(t, at("07:25"), got.Depart)
```

## Deployment and configuration

The service builds to one static binary in a small Docker image (`Dockerfile`). Docker Compose runs it with Postgres locally and on a small VM (`docker-compose.yml`); `docs/deploy.md` has the steps for an Oracle Cloud Always Free machine. Only one copy may run per bot token, since two long-polling copies take each other's updates. CI (`.github/workflows/ci.yaml`) runs `make check` on every push and pull request.

On start-up the app runs goose migrations, then river's migrations, then starts the bot loop and the river worker.

| Variable | Purpose |
| --- | --- |
| `DATABASE_URL` | Postgres connection string |
| `TELEGRAM_BOT_TOKEN` | Bot token from BotFather |
| `GOOGLE_MAPS_API_KEY` | Google Cloud API key, restricted to the Routes API |
| `ONEMAP_EMAIL`, `ONEMAP_PASSWORD` | OneMap account, used to fetch tokens for reverse geocode |
| `LTA_ACCOUNT_KEY` | DataMall AccountKey, for live data and `make lta-data` |
| `TZ` | `Asia/Singapore` |
| `LOG_LEVEL` | `info` by default |
| `MAP_URL` | Optional: the route map's public `https://` address. Turns the map on |
| `GOOGLE_MAPS_BROWSER_KEY` | With `MAP_URL`: Maps JavaScript API key, restricted to `MAP_URL`'s site |
| `WEB_ADDR` | With `MAP_URL`: where the route map listens, `:8080` by default |

Secrets live in `.env`, which is git-ignored. Logs are structured JSON via `log/slog`, with the trip ID on every recheck log line.

## Decisions on earlier open questions

- **Storing trips:** no Google itinerary is stored; a trip keeps its route key, the times we worked out and its places, and is planned again when the full route is shown (see Storing trips). Decided 16 Dec 2026.
- **Routing provider:** Google Routes API, from 16 Dec 2026. OneMap never returned routes with more than 2 transfers and ignored `arriveBy`, `maxTransfers` and `maxWalkDistance`. OneMap stays for place search and reverse geocode; OneMap routing was deleted, with no fallback router.
- **Fares:** computed from the data.gov.sg tables (see Fares), rather than dropping the cheapest option.
- **Transfer stops:** cheap rechecks do not check live arrivals for a second bus leg.
- **DataMall rate limits:** not documented; keep it simple, no batching across users.
- **Train Service Alerts format:** the JSON API, not GTFS Realtime.
- **Circle Line:** CC1 (Dhoby Ghaut) to CC34 (Bayfront), mapped to CCL; the loop closed in 2026.
- **`/trips`:** has its own use case, UC09 View Scheduled Trips.
- **Telegram library:** go-telegram/bot.
- **Fare combination:** one lookup on whole-journey distance (see Fares).
- **Public holidays:** a hard-coded list, updated yearly.
- **Bus times from frequencies:** not investigated; bus-first plans are treated as estimates until a live recheck.
- **LRT and Circle Line codes:** `PTC` and `STC` match LTA's codes; CC legs use `CC33` and `CC34`, and alert codes `CE1` and `CE2` are mapped to them.
- **Lead time:** set only in `/prefs`; UC02 shows the alert time and does not ask for a lead time.

## Open questions

- [x] What is the exact fare rule for a journey that includes an express bus? Decided: the express table for the whole journey, marked approximate.

## Future improvements

- **Hidden routes:** Google returns only the routes it prefers, which can leave out one that would win cheapest or least walking. Extra requests with a narrower mode hint (bus only, rail only) could find them, at 1-2 requests each.
- **Place search at interchanges:** for a station shared by several lines (e.g. Dhoby Ghaut), OneMap returns one result per line plus nearby buildings. Ignoring "MRT"/"LRT" in exact matching and dropping tenants within the station would narrow to one place sooner.
- **Disruption direction:** use `Direction` to avoid re-routing for disruptions in the opposite direction.
