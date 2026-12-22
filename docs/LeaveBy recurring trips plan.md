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
  - Plan a new trip → New ad-hoc trip (same behaviour as existing /plan) and New recurring trip (section 5)
  - Manage trips → Manage ad-hoc trips and Manage recurring trips
- Manage places and Change preferences go straight into their flows (section 6 and /prefs respectively).
- A button starts its flow the way the command does, in the same message (a tap edits, as elsewhere). The menu's buttons are live only while it is the current prompt; typing a command still works.
- Slash commands stay as shortcuts: /plan, /recurring, /trip, /places (replaces /home, which becomes an alias), /prefs, /cancel. The /help and welcome texts point to /start.

## 3. Manage trips
- Ad-hoc: a list of upcoming trips that aren't recurring, one button each ("Mon 09:00 Home → NUS"). When tapped, shows the current /trip view (stored times, then the legs edited in) with ❌ Cancel and ⬅ Back. /trip opens this list.
- Recurring: the series, one button each ("Mon, Wed, Fri 09:00 Home → NUS"). When tapped, shows its details and its next trip, with ⏭ Skip next button (cancels the nearest upcoming trip only), 🗑 Delete (asks Yes/No, removes entire scheduled series) and ⬅ Back.
- At most 5 recurring series per user; at the cap, "Plan recurring trip" must says so.

## 4. Choosing a start and destination (shared by /plan and /recurring)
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
- Then the flow moves on to the destination, with the same steps.
- Change start and Change destination on /plan's route options use this chooser too, then search again.
- New steps: `place_choose` (the button list), `place_save` (Yes/No) and `place_label` (typed text, so `input` sends it to the label handler). Callback data: `home`, `sp:<place id>`, `other`.

## 5. Recurring trips
- Stored: start, destination, arrival time (HH:MM, SGT), days (bitmask Mon…Sun, eg. Mon and Thurs only is 1001000) and active.
    - Cannot store routes since Google's terms of service forbid storing them. The bot must plan each trip on the day it is due, and if it fails, send a message and try again the next day.
- Flow: start and destination (section 4), then hour and minute pickers (no day step), then day toggles Mon–Sun (✅) with "Select all", "Clear all" and "Done" (refused with no day on), then a confirm summary with Yes/No.
- A river job, `PlanRecurring`, runs at arrival time minus (2 h + lead time) on each selected day. It plans with `Planner.Plan`, takes the top option, schedules an ordinary trip linked to the series, then reschedules itself for the next selected day. On no route, Google down or the 10-trip cap, it sends "Couldn't plan today's trip" and the series continues.

## 6. Manage places
- Shows home and saved places. Buttons: 🏠 Change home (the existing UC08 flow), ➕ Add place, and 🗑 beside each saved place.
- Add place: UC07 for the place, then the same label prompt as section 4. At most 10 saved places.
- Backed by `core.SavedPlace{ID, Label, Place}`, a unique index on `places (user_id, lower(label))` where a label is set, and Store methods `SavedPlaces`, `SavePlace`, `DeletePlace`.
- A trip that starts or ends at a saved place points at that place's row (`core.Place` gains `SavedID`; `ScheduleTrip` and `SaveRecurringTrip` use it instead of inserting a copy). In the same transaction, `DeletePlace` refuses while a scheduled or under-way trip or a recurring series starts or ends there. The user is told which ones ("Used by your Mon, Wed trip to NUS and 1 other trip. Cancel or delete them first.") and the place stays.

## 7. Same start and destination
- A new `core.SamePlace(a, b)` is true for the same saved place ID or for points within 20 m (`samePlaceM`).
- When the second place resolves (typed, or a change from the route options) and it is the same as the other, the bot says "That's where the trip starts/ends. Pick a different place." and shows the chooser again, before any search.
- `ScheduleTrip`, `SaveRecurringTrip` and `PlanRecurring` check again and refuse. `recurring_trips` gets `CHECK (origin_place_id <> dest_place_id)`.

## 8. Data and tests
- Migration 00002: `recurring_trips`, `trips.recurring_trip_id` (ON DELETE SET NULL), the places index, a `places.saved` flag, and the dropped trip index. sqlc queries, `make gen`, and MemStore to match. `github.com/rivo/uniseg` for counting label characters.
- bot: the menu and its glance, submenus and Back, two ad-hoc trips side by side, cancel by ID, and the chooser (Home, saved place, deleted place, Other location, the save question and when it is skipped, labels too long, empty, duplicate and with emoji). Also /recurring with skip and delete, adding and deleting places, deleting a place a trip uses (refused), and the same start and destination (refused).
- jobs: `PlanRecurring` outcomes and next-day maths across midnight and the end of the week. store: testcontainers tests for the new queries. Then `make check`.
