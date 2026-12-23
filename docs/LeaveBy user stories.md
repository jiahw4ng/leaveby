# LeaveBy user stories

Dec 14, 2026 · @Wang Jia Hua · updated Dec 15, 2026

LeaveBy tells a commuter the latest time they can leave and still arrive on time by public transport, and alerts them before that time passes. It targets the moment someone checks too late and finds only Grab can get them there. The MVP is a Telegram bot that handles up to 10 scheduled trips at a time.

Stories are grouped by priority: must-have stories solve the core problem, should-have stories add route preferences, and the could-have story is the stand-out feature.

## Must-have: core problem

### US1 Latest departure

As a commuter, I want to know the latest time I can leave home and still reach my destination on time by public transport, so that I am punctual.

Acceptance criteria:

- Input: destination and required arrival time, today or tomorrow. I pick the day, hour and minute (in 10-minute steps) with buttons. The start defaults to my saved home. Places can be a place name, postal code, address or Telegram location.
- Output: for the route I choose, the latest departure time, the route that achieves it, and a safe departure time using my buffer.

### US2 Proactive alert

As a forgetful commuter, I want to be alerted before my latest departure time without having to check, so that I don't discover too late that only Grab can get me there.

Acceptance criteria:

- The alert fires at a lead time I set in my preferences before the latest departure, 15 minutes by default. I do not need to acknowledge it.
- Close to departure, the system rechecks with live bus and train data. It alerts me again if the latest departure moves 2 or more minutes earlier or a train disruption affects my route, and edits the alert silently for smaller changes.
- Times that live data does not cover yet are marked as estimates.

### US3 Missed-departure fallback

As a cautious commuter, I want to know what happens if I miss my latest departure, so that I can decide how much buffer I need.

Acceptance criteria:

- Shows the next option after the latest departure and how late it would get me there.
- Shows a suggested safe departure time that includes my saved buffer, 10 minutes by default.
- States clearly when no option after the latest departure arrives on time.

## Should-have: route preferences

### US4 Mode filters

As a particular commuter, I want to turn bus, MRT and LRT on or off, so that routes match how I like to travel.

Acceptance criteria:

- At least one mode stays on.
- If no route satisfies the filters, the system says so instead of silently ignoring them.

### US5 Route options

As a commuter whose priorities change from trip to trip, I want to see the best route for leaving latest, cheapest, least walking and fewest transfers, and pick one, so that I get the route that suits me this time without changing my settings.

Acceptance criteria:

- Each route shows its latest departure, walking distance, number of transfers and fare.
- A route that is best on several counts is shown once, labelled with each.
- Fares use my fare type: adult (default), student, senior citizen, workfare transport concession or persons with disabilities.
- Routes with more walking than my maximum walking distance, 1,000 metres by default, are excluded.

## Could-have: stand-out feature

### US6 Sheltered routes (future idea)

As a weather-aware commuter, I want routes that minimise uncovered walking, so that I stay dry and cool.

Acceptance criteria:

- Each route shows the percentage of its walking distance that is sheltered.
- "Most sheltered" is available as a route option.
- When rain is forecast along the route, the system suggests the most sheltered option.
