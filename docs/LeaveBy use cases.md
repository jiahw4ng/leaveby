# LeaveBy use cases

Dec 14, 2026 · @Wang Jia Hua · updated Dec 19, 2026

Twelve use cases cover LeaveBy (LB): finding the latest departure, setting and receiving alerts, the missed-departure fallback, route preferences, sheltered routes, resolving places to coordinates, changing home, viewing scheduled trips, managing saved places and recurring trips, and the menu that leads to them.

- **System:** LeaveBy (LB), which tells a commuter the latest time to leave by public transport and alerts them before it passes.
- **Primary actor:** User, a commuter who uses LB through its Telegram bot. LB shows results and sends alerts as Telegram messages.
- **Supporting systems:** routing service (Google Routes API), place search (OneMap), live transport data (LTA DataMall bus arrivals and train service alerts), fare tables (data.gov.sg), weather data (NEA) and shelter data (LTA covered linkways) for UC06 only, Telegram Bot API.

**Route options:** the best route for each of leave latest, cheapest, least walking and fewest transfers. A route that is best on several counts is shown once, labelled with each.

**Safe departure time:** the selected route's latest departure for an arrival time of the required arrival time minus the User's buffer (UC05). If that route has no such departure, LB uses another route's and says so.

**Alert time:** the latest departure time minus the User's lead time (UC05).

**Several trips at once:** a User may have up to 10 scheduled trips, each with its own alerts. A trip whose latest departure has passed no longer counts.

**Public transport route:** a route with at least one bus, MRT or LRT leg whose total walking is within the User's maximum walking distance (UC05), or a longer distance the User has accepted for this search (UC01 extension 7d). A walk-only route counts only if it is within that distance; otherwise LB treats it as no route.

**Not built yet:**

- UC03: the "I'm on my way", "Cancel trip" and "Missed it" buttons (\*f-\*h).
- UC05: the warning when new preferences leave a scheduled trip without an on-time route (4a).
- UC06: all of it, as a future idea.
- UC09: the "Missed it" button (4b).

## UC01 Find latest departure

**System:** LeaveBy (LB)

**Use case:** UC01 - Find Latest Departure

**Actor:** User

**Preconditions:** None.

**Guarantees:** If an on-time route exists, LB shows the route options, and the latest departure time of the route the User selects. No trip is saved unless the User sets an alert (UC02).

**MSS:**

1. User chooses to plan a trip.
2. LB requests the start, with buttons for home, each saved place and any other location.
3. User picks home or a saved place.
4. LB requests the destination in the same way, leaving out the start, and the User picks it.
5. LB requests the arrival day (today or tomorrow), hour and minute (in 10-minute steps), offering only times that have not passed.
6. User picks the arrival time.
7. LB searches public transport routes from the start to the destination, using the User's mode filters and maximum walking distance (UC05).
8. LB displays the route options, each with its latest departure time, rides, walking distance and fare.
9. User selects a route.
10. LB displays the route, its latest departure time, the safe departure time using the User's buffer, and what happens if the User misses the latest departure (UC04).

Use case ends.

**Extensions:**

- 1a. User has no home set.
  - 1a1. LB performs UC08 Change Home.
  - Use case resumes from step 2.
- 3a. User chooses another location, or enters one straight away (also at step 4).
  - 3a1. LB performs UC07 Resolve Place.
  - 3a2. LB asks whether to save the location.
  - 3a3. User declines.
  - Use case resumes from the next step, with the location.
- 3a2a. The location is within 20 m of home or a saved place.
  - 3a2a1. LB asks whether to use that place instead.
  - 3a2a2. User accepts.
  - Use case resumes from the next step, with that place. If the User declines, it resumes from step 3a2.
- 3a2b. User already has 10 saved places.
  - Use case resumes from the next step, with the location, which LB does not offer to save.
- 3a3a. User accepts.
  - 3a3a1. LB requests a label and saves the location under it, as in UC10 steps 6-8.
  - Use case resumes from the next step, with the saved place.
- 3b. The saved place was deleted after its button was shown (also at step 4).
  - 3b1. LB says so and shows the buttons again.
  - Use case resumes from step 3.
- 4a. The destination is the same place as the start, or within 20 m of it.
  - 4a1. LB says so and requests another.
  - Use case resumes from step 4.
- 6a. The arrival time has passed by the time the User finishes picking it.
  - 6a1. LB informs the User and requests a new arrival time.
  - 6a2. User picks a new arrival time.
  - Steps 6a1-6a2 are repeated until the arrival time is in the future.
  - Use case resumes from step 7.
- 7a. No public transport route arrives on time, even with all modes on and any walking distance.
  - 7a1. LB shows the earliest possible arrival by public transport, if any, and suggests ride-hailing.
  - Use case ends.
- 7b. No on-time route satisfies the User's mode filters, but one exists with all modes on.
  - 7b1. LB informs the User and offers the routes found with all modes.
  - 7b2. User accepts.
  - Use case resumes from step 8.
- 7b2a. User declines.
  - Use case ends.
- 7c. The routing service is unavailable.
  - 7c1. LB shows an error and asks the User to try again later.
  - Use case ends.
- 7d. Every on-time route walks further than the User's maximum walking distance, even with all modes on.
  - 7d1. LB informs the User, says how far the routes walk and offers them. If they also use modes the User turned off, LB says so.
  - 7d2. User accepts.
  - Use case resumes from step 8.
- 7d2a. User declines.
  - Use case ends.
- 8a. User chooses to change the start or the destination.
  - 8a1. LB requests the new place as in step 2, leaving out the place at the other end of the trip.
  - 8a2. User picks the new place, with the same extensions as step 3.
  - Use case resumes from step 7, for the same arrival time, or from 6a1 if it has passed.
- 8b. User chooses to change the arrival time.
  - Use case resumes from step 5, for the same start and destination.
- 10a. User chooses to be alerted for this trip.
  - 10a1. LB performs UC02 Set Up Trip Alert.
  - Use case ends.
- 10b. User chooses to go back to the route options.
  - Use case resumes from step 8.
- \*a. At any time, User chooses to cancel.
  - Use case ends.

**Activity diagram:**

```mermaid
flowchart TD
    S((Start)) --> A[User chooses to plan a trip]
    A --> H{Home set?}
    H -->|no| SH[[UC08 Change Home]] --> ST
    H -->|yes| ST[LB requests the start, then the destination]
    ST --> PC{Home or a saved place?}
    PC -->|yes| SE{Same as the other end?}
    PC -->|no| RS[[UC07 Resolve Place]] --> SV0[LB offers the saved place there, or to save the location] --> SE
    SE -->|yes| ST
    SE -->|no, and both are known| T[User picks day, hour and minute]
    T --> TF{Arrival time still in the future?}
    TF -->|no| T
    TF -->|yes| Q[LB searches routes using mode filters and max walking distance]
    Q --> SV{Routing service available?}
    SV -->|no| ERR[LB shows error, try again later] --> E(((End)))
    SV -->|yes| OT{Any on-time route within the filters?}
    OT -->|yes| OPT[LB shows route options]
    OT -->|no| MF{A mode is off and a route with all modes is on time?}
    MF -->|no| WL{On-time route with a longer walk?}
    WL -->|yes| WA{User accepts the longer walk?}
    WA -->|no| E
    WA -->|yes| OPT
    WL -->|no| RH[LB shows earliest arrival and suggests ride-hailing] --> E
    MF -->|yes| FA{User accepts routes with all modes?}
    FA -->|no| E
    FA -->|yes| OPT
    OPT --> CH{User changes start, destination or arrival time?}
    CH -->|place| CR[User picks the new place, as above] --> TF
    CH -->|time| T
    CH -->|no| PK[User selects a route]
    PK --> SHW[LB shows route, latest departure, safe departure and UC04 fallback]
    SHW --> BK{User goes back to the options?}
    BK -->|yes| OPT
    BK -->|no| AL{User wants an alert?}
    AL -->|yes| UA[[UC02 Set Up Trip Alert]] --> E
    AL -->|no| E
```

## UC02 Set up trip alert

**System:** LeaveBy (LB)

**Use case:** UC02 - Set Up Trip Alert

**Actor:** User

**Preconditions:** The User has selected a route and LB has shown its latest departure (UC01).

**Guarantees:** The trip is saved and its alert scheduled only if the User confirms. Trips already scheduled are not affected. The alert time is always the latest departure time minus the User's lead time, so it moves if the latest departure moves (UC03) or the User changes their lead time (UC05).

**MSS:**

1. User chooses to set an alert for the displayed trip.
2. LB shows the trip, latest departure time and alert time, and requests confirmation.
3. User confirms.
4. LB saves the trip and schedules rechecks and the alert (UC03).

Use case ends.

**Extensions:**

- 1a. User already has 10 scheduled trips.
  - 1a1. LB says so and suggests cancelling one (UC09).
  - Use case ends.
- 1b. The route's latest departure has already passed.
  - 1b1. LB says so and suggests planning again (UC01).
  - Use case ends.
- 2a. The alert time has already passed.
  - 2a1. LB says so in the confirmation request, and that the alert will be sent straight away.
  - Use case resumes from step 3.
- 3a. User declines.
  - Use case ends.
- 3b. The latest departure passed while the User was deciding.
  - Use case resumes from step 1b1.
- \*a. At any time, User chooses to cancel.
  - Use case ends.

**Activity diagram:**

```mermaid
flowchart TD
    S((Start)) --> A[User chooses to set an alert for the displayed trip]
    A --> LD{Latest departure already passed?}
    LD -->|yes| LP[LB says so and suggests planning again] --> E
    LD -->|no| X{User already has 10 scheduled trips?}
    X -->|yes| XR[LB says so and suggests cancelling one] --> E(((End)))
    X -->|no| CF[LB shows trip, latest departure and alert time]
    CF --> P{Alert time already passed?}
    P -->|yes| I[LB says the alert will be sent straight away] --> OK
    P -->|no| OK{User confirms?}
    OK -->|no| E
    OK -->|yes| LD2{Latest departure passed meanwhile?}
    LD2 -->|yes| LP
    LD2 -->|no| SV[LB saves the trip, schedules rechecks and alert] --> E
```

## UC03 Receive departure alert

**System:** LeaveBy (LB)

**Use case:** UC03 - Receive Departure Alert

**Actor:** User

**Preconditions:** The User has a trip with a scheduled alert (UC02), and it is 30 minutes before the latest departure time, or the alert time if that is earlier.

**Guarantees:** The User needs to do nothing to receive alerts. Each trip sends at most one main alert, updates only for meaningful changes, one "leave now" message, and one fallback message if no on-time option remains. Small changes edit the existing alert silently instead of sending a new message.

**MSS:**

1. LB rechecks the trip's route using live bus arrivals and train service alerts, every 5 minutes, then every minute in the last 10 minutes before the latest departure.
2. When the alert time is reached, LB sends the alert with the latest departure time, the safe departure time, the ETA of the first bus or train, and "I'm on my way" and "Cancel trip" buttons. Times not yet covered by live data are marked as estimates.
3. LB continues rechecking.
4. 2 minutes before the latest departure time, LB sends a "leave now" message, unless the alert itself was sent at or after that time.
5. The latest departure time passes, and LB stops rechecking.

Use case ends.

**Extensions:**

- \*a. A recheck finds the latest departure has moved later, or earlier by less than 2 minutes.
  - \*a1. LB updates the stored time and the alert time. If the alert has been sent, LB edits it silently with the new time.
  - Use case resumes from the step it was at.
- \*b. A recheck finds the latest departure has moved earlier by 2 minutes or more.
  - \*b1. LB updates the stored time and the alert time.
  - \*b2. If the alert has been sent, LB sends an update with the new time. If the new alert time has already passed, LB sends the alert now.
  - Use case resumes from the step it was at.
- \*c. A recheck finds a major train disruption affecting a line and station on the route, or the planned bus no longer arrives in time.
  - \*c1. LB searches again from now and picks the route that leaves latest, avoiding the disruption.
  - \*c2. LB sends the alternative route and its latest departure time. If the alert is due but unsent, this message is the alert.
  - Use case resumes from the step it was at.
- \*d. A recheck finds no departure from now arrives on time.
  - \*d1. LB sends one fallback message with the next option, how late it arrives (UC04), and a ride-hailing suggestion.
  - \*d2. LB stops rechecking.
  - Use case ends.
- \*e. Live data is unavailable or does not yet cover the planned bus, or LTA marks the bus arrival time as based on the schedule rather than the bus's location.
  - \*e1. LB uses scheduled timings and marks its messages as not live.
  - Use case resumes from the step it was at.
- \*f. User taps "I'm on my way".
  - \*f1. LB stops alerts and rechecks for the trip.
  - Use case ends.
- \*g. User taps "Cancel trip".
  - \*g1. LB stops alerts and rechecks, and removes the trip.
  - Use case ends.
- \*h. User reports that they missed the latest departure, with the "Missed it" button (UC09).
  - \*h1. LB stops rechecking and performs UC04 View Missed-Departure Fallback.
  - Use case ends.
- \*i. LTA publishes a delay message that mentions a train line on the route.
  - \*i1. LB adds the message to the alert as a note, without re-routing.
  - Use case resumes from the step it was at.
- \*j. User changes their lead time (UC05).
  - \*j1. LB moves the alert time. If the alert is unsent and its new time has passed, LB sends it now.
  - Use case resumes from the step it was at.

**Activity diagram:**

The main loop runs on rechecks. The User's button taps can interrupt it at any time and are shown separately.

```mermaid
flowchart TD
    S((Start)) --> RC[LB rechecks route with live bus and train data]
    RC --> LV{Live data covers the planned bus?}
    LV -->|no, or ETA schedule-based| SCH[LB uses scheduled timings, marks messages not live] --> OT
    LV -->|yes| OT{Any departure from now arrives on time?}
    OT -->|no| FB[LB sends one fallback message with next option, lateness and ride-hailing] --> E(((End)))
    OT -->|yes| BR{Major disruption on the route, or planned bus too late?}
    BR -->|yes| ALT[LB finds and sends an alternative route] --> AT
    BR -->|no| CH{Latest departure moved 2+ min earlier?}
    CH -->|yes| UPD[LB updates times, sends update if alert already sent] --> AT
    CH -->|no| SIL[LB updates stored time, silently edits sent alert] --> AT
    AT{Alert time reached and alert not yet sent?}
    AT -->|yes| AL[LB sends alert with buttons] --> LN
    AT -->|no| LN{2 min before latest departure and not yet sent?}
    LN -->|yes| LNM[LB sends leave now message] --> PS
    LN -->|no| PS{Latest departure passed?}
    PS -->|yes| STOP[LB stops rechecking] --> E
    PS -->|no| W[Wait 5 min, or 1 min in the last 10 min] --> RC

    U((User taps a button)) --> UA{Which action?}
    UA -->|On my way| OW[LB stops alerts and rechecks] --> E2(((End)))
    UA -->|Cancel trip| CT[LB stops alerts and rechecks, removes trip] --> E2
    UA -->|Missed it| MI[LB stops rechecking] --> UC4[[UC04 View Missed-Departure Fallback]] --> E2
```

## UC04 View missed-departure fallback

**System:** LeaveBy (LB)

**Use case:** UC04 - View Missed-Departure Fallback

**Actor:** User

**Preconditions:** The User has a trip with a computed latest departure time (UC01).

**Guarantees:** The User sees either the next option and how late it arrives, or a clear statement that none exists or that LB could not check.

**MSS:**

1. User views a route (UC01 step 10), or misses the latest departure of a scheduled trip (UC03).
2. LB searches for the next public transport departure after the latest departure.
3. LB displays the next option, its arrival time and how many minutes late it arrives.

Use case ends.

**Extensions:**

- 2a. No public transport departs after the latest departure, e.g. services have ended for the night.
  - 2a1. LB informs the User that missing the latest departure leaves only ride-hailing.
  - Use case ends.
- 2b. The routing service is unavailable.
  - 2b1. LB informs the User that it could not check the next option.
  - Use case ends.
- \*a. At any time, User chooses to cancel.
  - Use case ends.

**Activity diagram:**

```mermaid
flowchart TD
    S((Start)) --> A[User views a route, or misses a scheduled trip's latest departure]
    A --> B[LB searches for the next departure after the latest]
    B --> SV{Routing service available?}
    SV -->|no| NC[LB says it could not check the next option] --> E
    SV -->|yes| C{Any later departure?}
    C -->|no| D[LB informs User only ride-hailing remains] --> E(((End)))
    C -->|yes| F[LB shows next option, arrival time and minutes late] --> E
```

## UC05 Set route preferences

**System:** LeaveBy (LB)

**Use case:** UC05 - Set Route Preferences

**Actor:** User

**Preconditions:** None.

**Guarantees:** Preferences are saved only if at least one transport mode is on. Saved preferences apply to future searches and to scheduled trips, if any.

**MSS:**

1. User chooses to change route preferences.
2. LB shows the current mode filters (bus, MRT, LRT), buffer, lead time, maximum walking distance and fare type.
3. User toggles modes, sets the buffer in minutes, the lead time in minutes and the maximum walking distance in metres, and picks a fare type (adult, student, senior citizen, workfare transport concession or persons with disabilities).
4. LB saves the preferences.

Until the User changes them, the buffer is 10 minutes, the lead time 15 minutes, the maximum walking distance 1,000 metres and the fare type adult.

Use case ends.

**Extensions:**

- 3a. User turns all modes off.
  - 3a1. LB informs the User that at least one mode must stay on.
  - 3a2. User turns a mode back on.
  - Steps 3a1-3a2 are repeated until at least one mode is on.
  - Use case resumes from step 4.
- 4a. A scheduled trip has no on-time route under the new preferences.
  - 4a1. LB warns the User, naming the affected trip.
  - 4a2. User chooses to keep the new preferences or revert.
  - Use case ends.
- 4b. The User changed the lead time and has scheduled trips.
  - 4b1. LB moves the alert time of each trip whose alert has not been sent (UC03 extension \*j).
  - Use case ends.
- \*a. At any time, User chooses to cancel.
  - \*a1. LB discards the changes.
  - Use case ends.

**Activity diagram:**

```mermaid
flowchart TD
    S((Start)) --> A[User chooses to change route preferences]
    A --> B[LB shows mode filters, buffer, lead time, max walking distance and fare type]
    B --> C[User toggles modes, sets buffer, lead time and max walking distance, picks fare type]
    C --> D{At least one mode on?}
    D -->|no| W[LB says at least one mode must stay on] --> C
    D -->|yes| SV[LB saves preferences]
    SV --> T{Scheduled trip left without an on-time route?}
    T -->|no| E(((End)))
    T -->|yes| WT[LB warns, naming the affected trip]
    WT --> K{User keeps new preferences?}
    K -->|yes| E
    K -->|no| RV[LB reverts to previous preferences] --> E
```

## UC06 Choose sheltered route (future idea)

**System:** LeaveBy (LB)

**Use case:** UC06 - Choose Sheltered Route

**Actor:** User

**Preconditions:** LB is displaying route options for a trip (UC01).

**Guarantees:** Every route with walking shows the share of its walking distance that is sheltered. The trip's route changes only if the User selects one.

**MSS:**

1. User chooses to view sheltered options for the trip.
2. LB calculates the share of each route's walking distance under covered walkways.
3. LB displays the routes sorted by sheltered share, each with its latest departure time.
4. User selects a route.
5. LB sets it as the trip's route and recalculates the latest departure time.

Use case ends.

**Extensions:**

- 1a. LB detects rain forecast along the route at the trip time.
  - 1a1. LB suggests viewing sheltered options without being asked.
  - 1a2. User accepts.
  - Use case resumes from step 2.
- 2a. Shelter data is missing for part of a route.
  - 2a1. LB counts those segments as uncovered and marks the share as estimated.
  - Use case resumes from step 3.
- 3a. The most sheltered route does not arrive on time.
  - 3a1. LB shows the route as late, with how many minutes late it arrives.
  - Use case resumes from step 4.
- \*a. At any time, User chooses to cancel.
  - \*a1. LB keeps the trip's current route.
  - Use case ends.

## UC07 Resolve place

**System:** LeaveBy (LB)

**Use case:** UC07 - Resolve Place

**Actor:** User

**Preconditions:** LB needs a place for a trip start, a trip destination or home.

**Guarantees:** LB obtains confirmed coordinates for the place, or none if the User cancels. Coordinates, not postal codes, are passed to the router. For a shared Telegram location, LB always keeps the User's own coordinates; the address is for display only.

**MSS:**

1. User provides the place as a place name, postal code, address or Telegram location.
2. LB looks up matching places and ranks them.
3. LB finds exactly one match, or exactly one whose name is what the User typed, shows it and requests confirmation.
4. User confirms.
5. LB records the place's coordinates, address and postal code.

Use case ends.

**Extensions:**

- 2a. LB finds no matching place, even after removing "blk" and spelling out "NUS" (text input only).
  - 2a1. LB requests the full name, a building or street name, a nearby MRT station, a postal code or a Telegram location instead.
  - Use case resumes from step 1.
- 2b. LB finds 2 to 5 matching places after removing duplicates that share the same location (text input only).
  - 2b1. LB lists the places, with a numbered button for each and a "None of these" option.
  - 2b2. User selects a place.
  - Use case resumes from step 5.
- 2b2a. User selects "None of these".
  - 2b2a1. LB requests another place name, postal code, address or Telegram location.
  - Use case resumes from step 1.
- 2c. LB finds more than 5 matching places after removing duplicates (text input only).
  - 2c1. LB lists the 5 best places, with a numbered button for each and a "None of these" option, and invites the User to send a fuller name, a street name or a postal code.
  - 2c2. User selects a place.
  - Use case resumes from step 5.
- 2c2a. User sends more detail instead.
  - Use case resumes from step 2.
- 2c2b. User selects "None of these".
  - Use case resumes from step 2b2a1.
- 2d. User provided a Telegram location.
  - 2d1. LB keeps the shared coordinates and labels them with the nearest address, or "Shared location" if no address is found.
  - Use case resumes from step 3.
- 2e. Place search is unavailable (text input only).
  - 2e1. LB informs the User and asks them to try again in a moment or share a Telegram location.
  - Use case resumes from step 1.
- 4a. User rejects the place shown.
  - 4a1. LB requests another place name, postal code, address or Telegram location.
  - Use case resumes from step 1.
- \*a. At any time, User chooses to cancel.
  - Use case ends.

**Activity diagram:**

```mermaid
flowchart TD
    S((Start)) --> A[User provides place name, postal code, address or Telegram location]
    A --> L{Telegram location?}
    L -->|yes| RG[LB keeps the pin, labels it with nearest address or Shared location] --> SH
    L -->|no| B[LB searches and removes duplicates]
    B --> PS{Place search available?}
    PS -->|no| PD[LB asks to try again or share a location] --> A
    PS -->|yes| N{How many matches?}
    N -->|none| Z[LB asks for full name, street, nearby MRT, postal code or location] --> A
    N -->|more than 5| NR[LB lists the best 5 with buttons plus None of these, and invites more detail]
    NR --> PK
    N -->|2 to 5| DD[LB lists them with buttons plus None of these]
    DD --> PK{User picks a place?}
    PK -->|sends more detail| A
    PK -->|None of these| P2[LB asks for another place or location] --> A
    PK -->|picks one| REC
    N -->|one, or one exact name| SH[LB shows the place and asks to confirm]
    SH --> CF{User confirms?}
    CF -->|no| P3[LB asks for another place or location] --> A
    CF -->|yes| REC[LB records coordinates, address and postal code]
    REC --> E(((End)))
```

## UC08 Change home

**System:** LeaveBy (LB)

**Use case:** UC08 - Change Home

**Actor:** User

**Preconditions:** None.

**Guarantees:** Once onboarding is done, the User has exactly one home. If the User already has a home, LB shows it and replaces it only if the User confirms.

**MSS:**

1. User chooses to change home, from their places (UC10).
2. LB shows the current home and requests the new home location, suggesting a Telegram location share for accuracy. It warns that trips from or to home that are still to leave will change too.
3. LB performs UC07 Resolve Place.
4. LB asks whether to replace the current home with the new place.
5. User confirms.
6. LB saves the place as home.

Use case ends.

**Extensions:**

- 1a. User has no home yet: they are new (`/start`), or tried to plan a trip without one (UC01, UC11).
  - 1a1. LB requests the home location, suggesting a Telegram location share for accuracy.
  - 1a2. LB performs UC07 Resolve Place.
  - Use case resumes from step 6.
- 5a. User declines.
  - 5a1. LB keeps the current home.
  - Use case ends.
- 6a. User has trips from or to home whose latest departures have not passed.
  - 6a1. LB plans each trip again with the new home, keeping its route if it still arrives on time, otherwise taking the route that leaves latest. Its alert is due again, for the new times.
  - 6a2. LB saves the home and the trips together, and lists the trips with their new leave times.
  - Use case ends.
- 6a1a. A trip has no route on time from or to the new home, or would start and end at the same place.
  - 6a1a1. LB keeps the current home and every trip as they were, names the trip, and suggests cancelling it or picking another location.
  - Use case ends.
- 6a1b. The routing service is unavailable.
  - 6a1b1. LB keeps the current home and every trip as they were, and asks the User to try again later.
  - Use case ends.
- \*a. At any time, User chooses to cancel.
  - \*a1. LB keeps the current home, if any.
  - Use case ends.

**Activity diagram:**

```mermaid
flowchart TD
    S((Start)) --> H{User has a home?}
    H -->|no| RQ1[LB requests home location, suggests location share] --> RP1[[UC07 Resolve Place]] --> SV
    H -->|yes| RQ2[LB shows current home, requests new location] --> RP2[[UC07 Resolve Place]]
    RP2 --> CF{User confirms replacing home?}
    CF -->|no| E(((End)))
    CF -->|yes| T{Trips from or to home still to leave?}
    T -->|no| SV[LB saves the place as home] --> E
    T -->|yes| RC{LB plans them all again. Do they all work?}
    RC -->|yes| SV
    RC -->|no| KP[LB keeps the current home and says why] --> E
```

## UC09 View scheduled trips

**System:** LeaveBy (LB)

**Use case:** UC09 - View Scheduled Trips

**Actor:** User

**Preconditions:** None.

**Guarantees:** LB shows the scheduled trips, or says there are none. A trip changes only if the User taps a button.

**MSS:**

1. User chooses to view their scheduled trips.
2. LB lists the trips that are scheduled or under way (3b), other than those of recurring trips (UC11), the soonest to leave first, each with its arrival time, start and destination.
3. User picks a trip.
4. LB shows the start, destination, arrival time, route, latest departure time, safe departure time and alert time, with "Cancel trip", "Missed it" and "Back" buttons. If the routing service still offers the route, LB adds it step by step.

Use case ends.

**Extensions:**

- 2a. User has no scheduled trip, and none under way (3b).
  - 2a1. LB says so and suggests planning one (UC01), or viewing the recurring trips (UC11) if one of theirs is scheduled.
  - Use case ends.
- 3a. The trip is over since LB listed it.
  - 3a1. LB says the trip is no longer scheduled.
  - Use case resumes from step 2.
- 3b. The trip's latest departure has passed, but its arrival time has not.
  - 3b1. LB shows the start, destination, arrival time, latest departure time and route, for a User on the way, with only the "Back" button. A trip that ended with a fallback message (UC03 \*d) is not listed.
  - Use case ends.
- 4a. User taps "Cancel trip".
  - 4a1. LB stops the trip's alerts and rechecks, and removes it. Other trips are kept.
  - Use case ends.
- 4a1a. The trip is over since LB showed it.
  - 4a1a1. LB says the trip is no longer scheduled and removes the buttons.
  - Use case ends.
- 4b. User taps "Missed it".
  - 4b1. LB stops rechecking and performs UC04 View Missed-Departure Fallback.
  - Use case ends.
- 4c. User taps "Back".
  - Use case resumes from step 2.

## UC10 Manage places

**System:** LeaveBy (LB)

**Use case:** UC10 - Manage Places

**Actor:** User

**Preconditions:** None.

**Guarantees:** A User has at most 10 saved places besides home, each with its own label. A place that a recurring trip, a scheduled trip or one under way starts or ends at is never deleted. When a place moves, the trips from or to it that are still to leave move with it, or nothing changes.

**MSS:**

1. User chooses to manage their places.
2. LB shows a button for home and each saved place, and one to add a place.
3. User picks a saved place.
4. LB shows its label and full address, with "Edit label", "Edit location", "Delete" and "Back" buttons.
5. User chooses to edit the label.
6. LB requests a label of at most 20 characters, as the User sees them.
7. User enters a label.
8. LB saves the label.
9. Use case resumes from step 4.

**Extensions:**

- 3a. User picks home.
  - 3a1. LB shows its full address, with only "Edit location" and "Back" buttons. If there is no home yet, LB asks for it instead (3a2).
  - 3a2. User chooses to edit the location, and LB performs UC08 Change Home.
  - Use case resumes from step 3a1.
- 3b. User chooses to add a place.
  - 3b1. LB performs UC07 Resolve Place.
  - 3b2. LB requests a label, as in steps 6-7, and saves the place under it.
  - Use case resumes from step 2.
- 3b1a. User already has 10 saved places.
  - 3b1a1. LB says so and suggests deleting one.
  - Use case resumes from step 2.
- 5a. User chooses to edit the location.
  - 5a1. LB warns that trips from or to the place that are still to leave will change too.
  - 5a2. LB performs UC07 Resolve Place.
  - 5a3. LB saves the new location under the same label, planning those trips again as in UC08 6a.
  - Use case resumes from step 4.
- 5b. User chooses to delete the place.
  - 5b1. LB deletes it.
  - Use case resumes from step 2.
- 5b1a. A recurring trip, or a trip that is scheduled or under way, starts or ends at the place.
  - 5b1a1. LB keeps the place, and names the trip and how many others use it.
  - Use case resumes from step 4.
- 5c. User chooses to go back.
  - Use case resumes from step 2.
- 7a. The label is empty or too long.
  - Use case resumes from step 6.
- 7b. The label is "Home" or another saved place's, ignoring case.
  - 7b1. LB says so.
  - Use case resumes from step 6.
- \*a. The place was deleted already.
  - \*a1. LB says so.
  - Use case resumes from step 2.
- \*b. At any time, User chooses to cancel.
  - Use case ends.

## UC11 Manage recurring trips

**System:** LeaveBy (LB)

**Use case:** UC11 - Manage Recurring Trips

**Actor:** User

**Preconditions:** None.

**Guarantees:** A User has at most 5 recurring trips. For each arrival of a recurring trip, LB schedules at most one trip, or tells the User why there is none. A recurring trip follows its places when they move (UC08, UC10).

**MSS:**

1. User chooses to manage their recurring trips.
2. LB lists them, each with its days, arrival time, start and destination, with a button for each and one to add another.
3. User chooses to add one.
4. LB requests the start and destination, as in UC01 steps 2-4.
5. LB requests the arrival hour and minute.
6. User picks them.
7. LB requests the days of the week, with buttons to select or clear all.
8. User picks at least one day.
9. LB shows the recurring trip and the day of its first trip, and requests confirmation.
10. User confirms.
11. LB saves the recurring trip.
12. Use case resumes from step 2.

**Planning each trip:** on each of the days, 2 hours plus the User's lead time before the arrival, LB finds the routes as in UC01 step 7, takes the one that leaves latest and schedules it. From then on it is a trip like any other (UC03), but it is shown here and not in UC09.

**Extensions:**

- 3a. User picks a recurring trip.
  - 3a1. LB shows it with its next trip: when to leave and by which route if it is planned, or when LB will plan it.
  - 3a2. User chooses to delete it, and confirms.
  - 3a3. LB deletes it, and cancels its trip if one is still to leave.
  - Use case resumes from step 2.
- 3a2a. User chooses to go back.
  - Use case resumes from step 2.
- 3b. User already has 5 recurring trips.
  - 3b1. LB says so and suggests deleting one.
  - Use case resumes from step 2.
- 3c. User has no home set.
  - 3c1. LB performs UC08 Change Home.
  - Use case resumes from step 4.
- 8a. User picks no day.
  - 8a1. LB asks for at least one.
  - Use case resumes from step 7.
- 9a. An arrival today is too soon to be planned ahead.
  - 9a1. LB starts from the next one, and suggests UC01 for today's.
  - Use case resumes from step 10.
- 10a. User declines.
  - Use case resumes from step 2.
- \*a. A trip cannot be planned: nothing arrives on time, the routing service stays unavailable for a few minutes, or the User has 10 scheduled trips.
  - \*a1. LB tells the User why, and goes on to the next day.
- \*b. Only routes outside the User's preferences arrive on time.
  - \*b1. LB schedules the one that leaves latest, and tells the User that it is outside their preferences.
- \*c. At any time, User chooses to cancel.
  - Use case ends.

## UC12 Use the menu

**System:** LeaveBy (LB)

**Use case:** UC12 - Use Menu

**Actor:** User

**Preconditions:** None.

**MSS:**

1. User opens the menu.
2. LB shows each trip under way, the next trip to come, and buttons to plan a new trip, manage trips, manage places and change preferences.
3. User chooses to plan a new trip.
4. LB asks whether it is an ad-hoc or a recurring one.
5. User picks one.
6. LB performs UC01 Find Latest Departure, or UC11 Manage Recurring Trips from step 4.
   Use case ends.

**Next trip:** the one that arrives soonest of those still to leave, with its latest departure time. A recurring trip that is not planned yet has no departure time, so LB shows its arrival time.

**Extensions:**

- 1a. User has no home set.
  - 1a1. LB performs UC08 Change Home.
  - Use case resumes from step 2.
- 3a. User chooses to manage trips.
  - 3a1. LB asks whether ad-hoc or recurring ones, and User picks.
  - 3a2. LB performs UC09 View Scheduled Trips or UC11 Manage Recurring Trips.
  - Use case ends.
- 3b. User chooses to manage places.
  - 3b1. LB performs UC10 Manage Places.
  - Use case ends.
- 3c. User chooses to change preferences.
  - 3c1. LB performs UC05 Set Route Preferences.
  - Use case ends.
- \*a. User chooses to go back, from a submenu or from the first screen of UC01, UC09, UC10 or UC11 opened from the menu.
  - \*a1. LB shows the menu it was opened from.
