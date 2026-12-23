package bot

import (
	"time"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// Conversation is a user's place in a multi-step flow (design: Conversation
// state). A new command replaces it; finishing or cancelling a flow deletes
// it.
type Conversation struct {
	Flow string `json:"flow"` // one of the flows
	Step string `json:"step"`
	// PromptID is the message whose buttons answer the current step, or 0.
	// Taps on any other message's buttons are stale and ignored.
	PromptID int `json:"prompt_id,omitempty"`
	// Menu is the menu step that the flow was opened from, for its Back
	// button; empty if a command started it.
	Menu string `json:"menu,omitempty"`
	// data collected so far
	Place     placeData     `json:"place"`
	Plan      planData      `json:"plan"`
	Recurring recurringData `json:"recurring"`
	Prefs     prefsData     `json:"prefs"`
}

// Flows.
const (
	flowMenu      = "menu"      // /start (UC12)
	flowHome      = "set_home"  // /start, for a user without a home (UC08)
	flowPlaces    = "places"    // /places (UC10, UC08)
	flowPlan      = "plan_trip" // /plan (UC01, UC04, UC02), with UC08 first if there is no home
	flowRecurring = "recurring" // /recurring (UC11), with UC08 first if there is no home
	flowPrefs     = "prefs"     // /prefs (UC05)
)

// Steps. What each one shows and does is its stepBehaviour (behaviourOf).
const (
	stepMenu             = "menu"              // the main menu (UC12 2)
	stepMenuPlan         = "menu_plan"         // submenu: plan a new trip
	stepMenuTrips        = "menu_trips"        // submenu: manage trips
	stepPlaceChoose      = "place_choose"      // home, saved places and Other location as buttons (UC01 2)
	stepPlaceSimilar     = "place_similar"     // use the saved place there instead? Yes or No
	stepPlaceSave        = "place_save"        // save the location found? Yes or No
	stepPlace            = "place"             // waiting for a place as text or a location (UC07)
	stepPlacePick        = "place_pick"        // candidates shown as buttons (UC07 2b)
	stepPlaceConfirm     = "place_confirm"     // one place shown, Yes or No (UC07 3)
	stepPlaces           = "places"            // home and saved places as buttons (UC10 2)
	stepSavedPlace       = "saved_place"       // home or one saved place shown, with buttons to edit it (UC10 4)
	stepPlaceLabel       = "place_label"       // waiting for a saved place's label (UC10)
	stepDay              = "day"               // arrival day picker
	stepHour             = "hour"              // arrival hour picker
	stepMinute           = "minute"            // arrival minute picker
	stepRelax            = "relax"             // offer routes outside the user's filters, Yes or No (UC01 7b)
	stepOptions          = "options"           // route options shown (UC01 8)
	stepRoute            = "route"             // chosen route shown, with the UC02 and Back buttons
	stepAlertConfirm     = "alert_confirm"     // trip and alert time shown, Yes or No (UC02 2)
	stepRecurring        = "recurring"         // recurring trips, numbered (UC11 2)
	stepRecurringOpen    = "recurring_open"    // one recurring trip shown, with Delete
	stepRecurringDelete  = "recurring_delete"  // delete it? Yes or No
	stepDays             = "days"              // the days it repeats on, as toggles
	stepRecurringConfirm = "recurring_confirm" // the new recurring trip shown, Yes or No
	stepPrefs            = "prefs"             // preferences menu shown (UC05 2)
	stepPrefsPick        = "prefs_pick"        // a picker for one setting shown (UC05 3)
)

// What a place being resolved is for.
const (
	placeHome  = "home"
	placeStart = "start"
	placeDest  = "dest"
	placeSave  = "save" // to save under a label (UC10)
)

// placeData is the place being resolved (UC07).
type placeData struct {
	For        string       `json:"for"` // placeHome, placeStart, placeDest or placeSave
	Candidates []core.Place `json:"candidates,omitempty"`
	Pending    *core.Place  `json:"pending,omitempty"` // shown for confirmation
	// Similar is home or the saved place that Pending is at, offered instead.
	Similar *core.SavedPlace `json:"similar,omitempty"`
	// Change is set when the place replaces the start or destination of a
	// plan already searched: resolving it searches again, for the same
	// arrival time.
	Change bool `json:"change,omitempty"`
	// More is set when places other than Candidates matched too.
	More bool `json:"more,omitempty"`
	// SavedID and Label are the saved place shown or being edited. They are
	// empty for home, and for a place not saved yet.
	SavedID int64  `json:"saved_id,omitempty"`
	Label   string `json:"label,omitempty"`
	// Retry is set once the user has turned down the places found.
	Retry bool `json:"retry,omitempty"`
}

// forTrip reports whether the place is a start or destination, asked for by
// the chooser.
func (p placeData) forTrip() bool { return p.For == placeStart || p.For == placeDest }

// planData is what /plan has collected so far.
type planData struct {
	From *core.Place `json:"from,omitempty"` // see session.from
	To   *core.Place `json:"to,omitempty"`
	// FromLabel and ToLabel are the labels From and To were picked or saved
	// by, such as "Home"; empty for a place without one.
	FromLabel string `json:"from_label,omitempty"`
	ToLabel   string `json:"to_label,omitempty"`
	// Date is the arrival day at midnight, fixed when the day is tapped, so
	// "tomorrow" keeps meaning the same day if midnight passes while the
	// user picks the hour.
	Date     time.Time `json:"date"`
	Hour     int       `json:"hour"`
	ArriveBy time.Time `json:"arrive_by"`
	// Result and Options are Google results: held only while the user
	// chooses, and dropped with the conversation.
	Result  *core.PlanResult   `json:"result,omitempty"`
	Options []core.RouteOption `json:"options,omitempty"`
	Chosen  int                `json:"chosen"`
	// SafeDeparture is the chosen route's safe departure, if one was found:
	// a time worked out, kept for the trip (UC02).
	SafeDeparture *time.Time `json:"safe_departure,omitempty"`
	// Safe is each option's safe departure once found, by option index, so
	// going back to the options and picking again costs no request. Held,
	// like Options, only while the user chooses.
	Safe map[int]keptSafe `json:"safe,omitempty"`
	// Fallback is each option's next option if its latest departure is
	// missed (UC04), kept the same way.
	Fallback map[int]core.FallbackResult `json:"fallback,omitempty"`
}

// keptSafe is an answer of Planner.SafeDeparture.
type keptSafe struct {
	Itinerary core.Itinerary `json:"itinerary"`
	OK        bool           `json:"ok"` // false: no run arrives with the buffer to spare
}

// Callback data. Telegram allows 64 bytes, so buttons carry short
// references into the conversation (design: Buttons).
const (
	cbYes             = "yes"
	cbNo              = "no"
	cbBack            = "back"  // the time picker's previous step, or the route options
	cbMenu            = "menu"  // menu:<a button of the menu>, see menu.go (UC12)
	cbPick            = "pick"  // pick:<index> or pick:none
	cbPickNone        = "none"  // the value of pick:none
	cbDay             = "day"   // day:0 today, day:1 tomorrow
	cbHour            = "hr"    // hr:<0-23>
	cbMinute          = "min"   // min:<00-50>
	cbOption          = "opt"   // opt:<index>
	cbChangeFrom      = "from"  // change the start, from the route options
	cbChangeTo        = "to"    // change the destination, from the route options
	cbChangeTime      = "when"  // change the arrival time, from the route options
	cbPlace           = "sp"    // sp:<saved place ID>, or sp:0 for home
	cbPlaceOther      = "other" // a start or destination that is not saved
	cbPlaceAdd        = "add"   // save another place
	cbPlaceLabel      = "label" // edit the label of the place shown
	cbPlaceMove       = "move"  // edit the location of the place shown
	cbPlaceDelete     = "del"   // delete the place shown
	cbRecurring       = "rt"    // rt:<recurring trip ID>
	cbRecurringAdd    = "add"
	cbRecurringDelete = "del"
	cbWeekday         = "wd" // wd:<0 Monday to 6 Sunday>, or one of:
	weekdayAll        = "all"
	weekdayNone       = "none"
	weekdayDone       = "done"
	cbAlert           = "alert" // set an alert for the chosen route (UC02)
	cbPref            = "pref"  // pref:<field>[:<value>], see prefs.go (UC05)
	// trip:<trip ID>:<action>, or trip:<list or menu>. These belong to the user's
	// trips, not the current flow, so they work at any time (UC09).
	cbTrip     = "trip"
	cbTripList = "list" // trip:list, the list of trips
	cbTripShow = "show"
	// The same for a list opened from the menu, whose Back returns there.
	cbTripMenuList = "mlist"
	cbTripMenuShow = "mshow"
	cbTripMenu     = "menu"   // trip:menu, back to the menu
	cbTripCancel   = "cancel" // while the trip is scheduled
)
