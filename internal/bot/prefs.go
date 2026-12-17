package bot

import (
	"context"
	"strconv"
	"strings"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// /prefs (UC05) is one message, edited in place: a menu of the current
// settings, and a picker of values for each setting. Changes are held in
// the conversation until Save, so Cancel or another command discards them
// (UC05 *a). Values come only from the pickers' lists, all within the users
// table's CHECK ranges.

// Callback values after "pref:" (design: Buttons, pref:<field>:<value>).
const (
	prefBus    = "bus"    // pref:bus:on or pref:bus:off
	prefMRT    = "mrt"    // pref:mrt:on or pref:mrt:off
	prefLRT    = "lrt"    // pref:lrt:on or pref:lrt:off
	prefBuffer = "buffer" // pref:buffer opens the picker; pref:buffer:<min> picks
	prefLead   = "lead"   // pref:lead, pref:lead:<min>
	prefWalk   = "walk"   // pref:walk, pref:walk:<m>
	prefFare   = "fare"   // pref:fare, pref:fare:<type>
	prefSave   = "save"
	prefCancel = "cancel"
	prefOn     = "on"
	prefOff    = "off"
)

// prefsData is /prefs's draft: the user's settings with the changes made so
// far.
type prefsData struct {
	Prefs   core.Prefs `json:"draft"`
	LeadMin int        `json:"lead_min"`
	// Field is the setting whose picker is shown, on stepPrefsPick.
	Field string `json:"field,omitempty"`
}

// numSetting is a setting picked from a list of numbers.
type numSetting struct {
	field  string
	ask    string
	values []int
	perRow int // values per row
	show   func(int) string
	ref    func(*prefsData) *int
}

var numSettings = []numSetting{
	{
		field:  prefBuffer,
		ask:    "How early do you want to arrive? I also show a safe departure that gets you there this many minutes before your arrival time.",
		values: []int{0, 5, 10, 15, 20, 30, 45, 60},
		perRow: 4,
		show:   minText,
		ref:    func(d *prefsData) *int { return &d.Prefs.BufferMin },
	},
	{
		field:  prefLead,
		ask:    "When should I alert you? This many minutes before your latest departure.",
		values: []int{5, 10, 15, 20, 30, 45, 60, 90, 120},
		perRow: 3,
		show:   minText,
		ref:    func(d *prefsData) *int { return &d.LeadMin },
	},
	{
		field:  prefWalk,
		ask:    "How far are you willing to walk in all, on one trip? Routes walking further are left out.",
		values: []int{200, 300, 500, 750, 1000, 1500, 2000, 3000, 5000},
		perRow: 3,
		show:   func(m int) string { return metres(float64(m)) },
		ref:    func(d *prefsData) *int { return &d.Prefs.MaxWalkM },
	},
}

// fareTypes are the fare types users.fare_type allows (fares.FareTypes),
// with their names.
var fareTypes = []struct{ key, name string }{
	{"adult", "Adult"},
	{"student", "Student"},
	{"senior", "Senior citizen"},
	{"workfare", "Workfare concession"},
	{"disability", "Persons with disabilities"},
}

// startPrefs is /prefs: the menu, with the user's current settings
// (UC05 2).
func (s *session) startPrefs(ctx context.Context) error {
	s.conv = Conversation{Flow: flowPrefs, Step: stepPrefs, Prefs: prefsData{Prefs: s.user.Prefs, LeadMin: s.user.LeadMin}}
	return s.prompt(ctx, prefsMenu(s.conv.Prefs))
}

// prefsButton handles taps on the menu and the pickers (UC05 3). The notice
// is shown on the tap.
func (s *session) prefsButton(ctx context.Context, key, value string) (notice string, handled bool, err error) {
	d := &s.conv.Prefs
	if key == cbBack && s.conv.Step == stepPrefsPick {
		return "", true, s.showPrefsMenu(ctx)
	}
	if key != cbPref {
		return "", false, nil
	}
	field, v, hasValue := strings.Cut(value, ":")
	if s.conv.Step == stepPrefsPick {
		if field != d.Field || !hasValue || !setPref(d, field, v) {
			return "", false, nil
		}
		return "", true, s.showPrefsMenu(ctx)
	}
	switch {
	case field == prefSave && !hasValue:
		return "", true, s.savePrefs(ctx)
	case field == prefCancel && !hasValue:
		id := s.conv.PromptID
		s.end()
		return "", true, s.replace(ctx, id, Message{Text: textPrefsUnchanged})
	case (field == prefBus || field == prefMRT || field == prefLRT) && hasValue:
		return s.toggleMode(ctx, field, v)
	case (field == prefFare || lo.ContainsBy(numSettings, func(n numSetting) bool { return n.field == field })) && !hasValue:
		d.Field = field
		s.conv.Step = stepPrefsPick
		return "", true, s.replace(ctx, s.conv.PromptID, prefsPicker(*d))
	default:
		return "", false, nil
	}
}

// toggleMode turns a mode on or off, refusing to turn off the last one
// (UC05 3a).
func (s *session) toggleMode(ctx context.Context, field, v string) (string, bool, error) {
	if v != prefOn && v != prefOff {
		return "", false, nil
	}
	p := s.conv.Prefs.Prefs
	on := v == prefOn
	switch field {
	case prefBus:
		p.BusOn = on
	case prefMRT:
		p.MRTOn = on
	case prefLRT:
		p.LRTOn = on
	}
	if !p.BusOn && !p.MRTOn && !p.LRTOn {
		return textOneModeOn, true, nil
	}
	s.conv.Prefs.Prefs = p
	return "", true, s.showPrefsMenu(ctx)
}

// setPref sets field to the picked value v, if v is one the picker offers.
func setPref(d *prefsData, field, v string) bool {
	if field == prefFare {
		if !lo.ContainsBy(fareTypes, func(f struct{ key, name string }) bool { return f.key == v }) {
			return false
		}
		d.Prefs.FareType = v
		return true
	}
	n, ok := lo.Find(numSettings, func(n numSetting) bool { return n.field == field })
	if !ok {
		return false
	}
	val, err := strconv.Atoi(v)
	if err != nil || !lo.Contains(n.values, val) {
		return false
	}
	*n.ref(d) = val
	return true
}

func (s *session) showPrefsMenu(ctx context.Context) error {
	s.conv.Step = stepPrefs
	s.conv.Prefs.Field = ""
	return s.replace(ctx, s.conv.PromptID, prefsMenu(s.conv.Prefs))
}

// savePrefs saves the draft (UC05 4).
func (s *session) savePrefs(ctx context.Context) error {
	d := s.conv.Prefs
	id := s.conv.PromptID
	s.end()
	if d.Prefs == s.user.Prefs && d.LeadMin == s.user.LeadMin {
		return s.replace(ctx, id, Message{Text: textPrefsUnchanged})
	}
	s.user.Prefs, s.user.LeadMin = d.Prefs, d.LeadMin
	if err := s.saveUser(ctx); err != nil {
		return err
	}
	s.b.log().InfoContext(ctx, "preferences saved", "user", s.user.TelegramID, "prefs", d.Prefs, "lead_min", d.LeadMin)
	return s.replace(ctx, id, Message{Text: prefsSavedText(d)})
}

// prefsMenu is the menu: the settings, a toggle for each mode, a button for
// each other setting, and Save and Cancel.
func prefsMenu(d prefsData) Message {
	p := d.Prefs
	mode := func(name, field string, on bool) Button {
		return Button{
			Text: lo.Ternary(on, "✅ ", "⬜ ") + name,
			Data: cbPref + ":" + field + ":" + lo.Ternary(on, prefOff, prefOn),
		}
	}
	open := func(text, field string) Button { return Button{Text: text, Data: cbPref + ":" + field} }
	return Message{
		Text: prefsMenuText(d),
		Buttons: [][]Button{
			{mode("Bus", prefBus, p.BusOn), mode("MRT", prefMRT, p.MRTOn), mode("LRT", prefLRT, p.LRTOn)},
			{open("⏱ Buffer", prefBuffer), open("🔔 Alert time", prefLead)},
			{open("🚶 Max walk", prefWalk), open("🎫 Fare", prefFare)},
			{open("💾 Save", prefSave), open("Cancel", prefCancel)},
		},
	}
}

// prefsPicker is the picker for d.Field, the current value ticked.
func prefsPicker(d prefsData) Message {
	tick := func(label string, current bool) string { return lo.Ternary(current, "✓ "+label, label) }
	if d.Field == prefFare {
		rows := lo.Map(fareTypes, func(f struct{ key, name string }, _ int) []Button {
			return []Button{{Text: tick(f.name, f.key == d.Prefs.FareType), Data: cbPref + ":" + prefFare + ":" + f.key}}
		})
		return Message{Text: textAskFare, Buttons: append(rows, backRow())}
	}
	n, _ := lo.Find(numSettings, func(n numSetting) bool { return n.field == d.Field })
	cur := *n.ref(&d)
	buttons := lo.Map(n.values, func(v, _ int) Button {
		return Button{Text: tick(n.show(v), v == cur), Data: cbPref + ":" + n.field + ":" + strconv.Itoa(v)}
	})
	return Message{Text: n.ask, Buttons: append(lo.Chunk(buttons, n.perRow), backRow())}
}

// fareName names a fare type.
func fareName(key string) string {
	f, ok := lo.Find(fareTypes, func(f struct{ key, name string }) bool { return f.key == key })
	return lo.Ternary(ok, f.name, esc(key))
}
