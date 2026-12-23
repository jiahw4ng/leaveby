# Plan: /start button menu, several trips at once, recurring trips, saved places

## 1. Allow several scheduled trips per user (do this first)
- Migration 00002 drops the `one_scheduled_trip_per_user` index. `ScheduleTrip` refuses an 11th scheduled trip, and no longer closes the trip already scheduled (`CloseScheduledTrip` goes).
- UC02 1a ("replace your trip?", `stepReplaceTrip`) goes: "Set alert" goes straight to the confirm step.
- `Store.CurrentTrip` becomes `UpcomingTrips` (scheduled trips, plus those under way, meaning past their latest departure but not yet at their arrival time, soonest first). `activeTrip` becomes `Store.Trip(telegramID, tripID)`, so `trip:<id>:cancel` checks that one trip.
- `moveAlert` (lead time changed in /prefs) moves the unsent alerts of every scheduled trip. The alert texts name the destination and arrival time, since two alerts may come close together.
- Docs: UC01 (start first), UC02 (drop 1a), UC07, UC09, and the design doc's data model and "One trip at a time".

## 2. /start: the main menu (new `internal/bot/menu.go`, flow `menu`)
- A user with no home must set a home first. then they get the menu.
- Text: "What would you like to do?", then a glance: each trip under way ("On the way from Home to NUS, arrive by 09:00") and the soonest upcoming trip ("Next: NUS → Home, leave by 08:22 🔁 (Mon, Tues, Wed, Thu, Fri)"), or "No more upcoming trips scheduled".
- Top level buttons: Plan a new trip, Manage trips, Manage places, Change preferences. The first two edit the message into a submenu with ⬅ Back:
  - Plan a new trip → New ad-hoc trip (same behaviour as the old /plan) and New recurring trip (section 5)
  - Manage trips → Manage ad-hoc trips and Manage recurring trips
- Manage places and Change preferences go straight into their flows (section 6 and /prefs respectively).
- A button starts its flow the way the command does, in the same message (a tap edits, as elsewhere). The menu's buttons are live only while it is the current prompt; typing a command still works.
- Slash commands: /start, /places, /prefs and /cancel. /plan, /trips and /recurring are removed, since the menu asks which kind of trip the user means, and /places replaced /home. The help text is built from the list of commands.

## 3. Manage trips
- Ad-hoc: a list of upcoming trips that aren't recurring, numbered in the message ("1️⃣ Mon 5 Jan, 09:00 · leave by 08:22", then "Start: Home" and "Dest: NUS" on their own lines) with numbered buttons, since Telegram cuts long button text in the middle. When tapped, shows the current /trips view (stored times, then the legs edited in) with ❌ Cancel and ⬅ Back.
- Recurring: the series, numbered in the message ("1️⃣ Mon, Wed, Fri 09:00", then the same Start and Dest lines) with numbered buttons. When tapped, shows its details and its next trip, with 🗑 Delete (asks Yes/No, removes entire scheduled series) and ⬅ Back.
- At most 5 recurring series per user; at the cap, "Plan recurring trip" must says so.

## 4. Choosing a start and destination (shared by ad-hoc and recurring trips)
- Both flows ask for the start first, then the destination. This replaces /plan's "destination first, home as start, Start somewhere else" step.
- The wording:
  - Start: "What is your starting location?" | Destination: "What is your destination?"
  - Buttons, one per row: "Home", then each saved place by its label (e.g., "Work", "School"), then "Other location". At the destination step, the place picked as start is left out.
    - A saved place deleted since its button was shown answers "That place was removed." and the chooser is shown again.
  - Other location → "Enter a place name, postal code or address, or share a location." That runs the existing UC07 search, candidates and confirm.
  - If the location is the same as an already saved location, the user is asked "This location is similar to your existing saved place <label>. Use that instead?" with Yes/No buttons. Yes → the saved place, No → the new location.
  - Then "Would you like to save this location? <location>" with Yes and No buttons.
  - Yes → "Enter a label for this location: <location>. Keep it within 20 characters (emojis allowed)." A label over 20 characters gets the same prompt again.
    - Characters are counted as the user sees them (grapheme clusters, so 👨‍👩‍👧 counts as 1).
    - An empty label gets the same prompt again. A label another of the user's places already has (ignoring case) gets "You already have a place called <label>." above the same prompt.
- Then the flow moves on to the destination, with the same steps. The destination is asked for under "Start: <location>", and the next question (the arrival time) under "Start: <location>", "To", "Destination: <location>". A place with a label (Home, Work) has it in brackets on the line below.
- Change start and Change destination on /plan's route options use this chooser too, then search again.
- A place typed or shared at the button list is looked up at once, without tapping Other location. Other location has a ‹ Back button to the list.
- The save question is skipped when the user already has 10 saved places.
- Steps: `place_choose` (the button list), `place_similar` (Yes/No), `place_save` (Yes/No) and `place_label` (typed text). Callback data: `sp:0` for home, `sp:<place id>`, `other`.

## 5. Recurring trips
- Stored: start, destination, arrival time (HH:MM, SGT), days (bitmask Mon…Sun, eg. Mon and Thurs only is 1001000) and the next arrival to plan. There is no "active" flag, since a series cannot be paused, only deleted.
    - Cannot store routes since Google's terms of service forbid storing them. The bot must plan each trip on the day it is due, and if it fails, send a message and try again the next day.
- Flow: start and destination (section 4), then hour and minute pickers (no day step), then day toggles Mon–Sun (✅) with "Select all", "Clear all" and "Done" (refused with no day on), then a confirm summary with Yes/No.
- A river job, `PlanRecurring`, runs at arrival time minus (2 h + lead time) on each selected day. It plans with `Planner.Plan`, takes the route that leaves latest, schedules an ordinary trip linked to the series, then adds a new job for the next selected day. On no route, Google down (after a few minutes of retries) or the 10-trip cap, it sends "I couldn't plan your recurring trip" and the series continues. If only a route outside the user's preferences arrives on time, it is used and the user is told.
- A new series starts with the first arrival whose planning time is still ahead. If today's is too soon, the confirm summary points to /start to plan it as an ad-hoc trip.

## 6. Manage places
- Shows a button for home and each saved place, and ➕ Add place. Tapping a place shows its label and full address, with ✏️ Edit label, 📍 Edit location, 🗑 Delete and ⬅ Back. Home has only 📍 Edit location (the existing UC08 flow) and ⬅ Back.
- Editing a location, home's included, keeps the place's ID. Every trip from or to it that is still to leave follows, planned again, and the user is warned of this when they edit. If one of those trips would no longer work, nothing changes.
- Add place: UC07 for the place, then the same label prompt as section 4. At most 10 saved places.
- Backed by `core.SavedPlace{ID, Label, Place}`, a unique index on `places (user_id, lower(label))` where a label is set, and Store methods `SavedPlaces`, `SavePlace`, `RenamePlace`, `MovePlace`, `DeletePlace`.
- A trip that starts or ends at a saved place points at that place's row (`core.Place` gains `SavedID`; `ScheduleTrip` and `SaveRecurringTrip` use it instead of inserting a copy). In the same transaction, `DeletePlace` refuses while a scheduled or under-way trip or a recurring series starts or ends there. The user is told which ones ("Used by your Mon, Wed trip to NUS and 1 other trip. Cancel or delete them first.") and the place stays.

## 7. Same start and destination
- A new `core.SamePlace(a, b)` is true for the same saved place ID or for points within 20 m (`samePlaceM`).
- When the second place resolves (typed, or a change from the route options) and it is the same as the other, the bot says "That's where the trip starts/ends. Pick a different place." and shows the chooser again, before any search.
- `ScheduleTrip`, `SaveRecurringTrip` and `PlanRecurring` check again and refuse. `recurring_trips` gets `CHECK (origin_place_id <> dest_place_id)`.

## 8. Data and tests
- Migration 00002: `recurring_trips`, `trips.recurring_trip_id` (ON DELETE SET NULL), the places index, a `places.saved` flag, and the dropped trip index. sqlc queries, `make gen`, and MemStore to match. `github.com/rivo/uniseg` for counting label characters.
- bot: the menu and its glance, submenus and Back, two ad-hoc trips side by side, cancel by ID, and the chooser (Home, saved place, deleted place, Other location, the save question and when it is skipped, labels too long, empty, duplicate and with emoji). Also recurring trips with delete, adding and deleting places, deleting a place a trip uses (refused), and the same start and destination (refused).
- jobs: `PlanRecurring` outcomes and next-day maths across midnight and the end of the week. store: testcontainers tests for the new queries. Then `make check`.

## Build order
Each phase works on its own, so it can be merged and deployed before the next. The menu comes last because its buttons open screens the earlier phases build.

One change from section 8: each phase that changes the schema gets its own migration (00002 to 00005). goose won't run an edited 00002 again on a database that already has it.

Every phase ends with its tests, its docs and `make check`. Each new step needs a `stepBehaviour` and a case in `behaviourOf`.

### Phase 0: Before starting
- [x] Commit the `stepBehaviour` refactor (67c22ff)

### Phase 1: Several trips at once (section 1, ad-hoc part of 3)
/trips becomes a list here, since it can only show one trip today.
- [x] Migration 00002: drop `one_scheduled_trip_per_user`
- [x] Store and MemStore: `UpcomingTrips` and `Trip(telegramID, tripID)` replace `CurrentTrip`
- [x] `ScheduleTrip`: stop closing the old trip, refuse an 11th, remove `CloseScheduledTrip`
- [x] `moveAlert`: move every scheduled trip's unsent alert and job
- [x] Alert texts: check that each one names the destination and arrival time
- [x] Bot: remove `stepReplaceTrip`, tell the user at the 10-trip cap, cancel by trip ID
- [x] Bot: /trips lists the trips, and tapping one shows it with ❌ Cancel and ⬅ Back
- [x] Tests: two trips side by side, the cap, cancelling one of two, a lead time change moving both alerts
- [x] Docs: UC02, UC09, data model, "One trip at a time"

### Phase 2: Saved places and /places (section 6)
Before the chooser, which lists saved places and reuses the label prompt.
- [x] `core.SamePlace` (section 7), `core.SavedPlace` and `core.Place.SavedID`
- [x] Migration 00003: `places.saved_label` with a unique index, instead of a `places.saved` flag, since `label` already holds the place's name
- [x] Store and MemStore: `SavedPlaces`, `SavePlace` (at most 10) and `DeletePlace` (refused while a trip uses the place)
- [x] `ScheduleTrip`: point at the saved place's row, and refuse the same start and destination
- [x] Bot: `place_label` step, with `uniseg` counting characters
- [x] Bot: /places with Add place and a page per place (Edit label, Edit location, Delete). /home was an alias at first, and is now removed
- [x] Tests: labels (too long, empty, duplicate, emoji), adding, deleting, deleting a place in use
- [x] Docs: UC08, a new use case for managing places, data model

### Phase 3: Start and destination chooser (sections 4 and 7)
Before recurring trips, which use the same chooser.
- [x] Bot: `place_choose` step (Home, saved places, Other location), start first and then destination
- [x] Bot: offer the saved place when the location matches one
- [x] Bot: `place_save` step, leading to `place_label`
- [x] Bot: refuse the same start and destination before searching
- [x] Bot: use the chooser for Change start and Change destination, and remove "Start somewhere else"
- [x] Tests: the chooser cases in section 8
- [x] Docs: UC01 (start first), UC07, buttons table

### Phase 4: Recurring trips (section 5, recurring part of 3)
Decided:
- A series follows changes to Home and to saved places. It points at the `places` row, which keeps its ID when the place moves. A trip already created from the series is planned again, as any trip is
- There is no "Skip next"

Storage and job:
- [x] Migration 00005: `recurring_trips` and `trips.recurring_trip_id`
- [x] Store and MemStore: `SaveRecurringTrip` (at most 5), list and delete. Saving also adds the first job, in the same transaction
- [x] `DeletePlace`: also refuse while a series uses the place
- [x] Next-day calculation, as a pure function: across midnight and the end of the week
- [x] `PlanRecurring` job, registered in `jobs.NewClient`. Retries must not create a second trip for the same day
- [x] Changing the lead time also moves waiting `PlanRecurring` jobs
- [x] Deleting a series cancels its scheduled trip and stops its job

Bot:
- [x] New recurring trip: chooser, hour and minute without a day, day toggles, confirm
- [x] List of series, each with 🗑 Delete and ⬅ Back. Opened from /recurring until the menu existed; the command is now removed
- [x] /trips leaves out recurring trips
- [x] Tests: the recurring cases in section 8, for bot, jobs and store
- [x] Docs: new use cases, data model, rechecks and alerts

### Phase 5: /start menu (section 2)
Decide first:
- [x] What does "Next:" show for a recurring trip not planned yet? It has no "leave by" time. Decided: "arrive by 09:00" until it is planned

Build:
- [x] `internal/bot/menu.go`: the menu, its two submenus and ⬅ Back
- [x] The glance: trips under way and the next trip
- [x] Each button starts its flow in the same message
- [x] Trip and series lists get ⬅ Back to the submenu when opened from it
- [x] /start asks for a home first, then shows the menu
- [x] Update Telegram's command list, /help and the welcome text
- [x] Tests: the menu, glance, submenus and Back
- [x] Docs: /start and the commands table

### Phase 6: Final check
- [ ] Try it in Telegram: two trips on one day, a recurring trip planned and alerted, a deleted series
- [ ] Try migrations 00002 to 00005 on a copy of the live database
