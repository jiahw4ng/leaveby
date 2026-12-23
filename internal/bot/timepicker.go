package bot

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
)

// The arrival time picker (design: Arrival time picker) is one message,
// edited in place: day, then hour, then minute, offering only times that
// have not passed. The time is checked again when the minute is tapped,
// since the clock moves while the user picks (UC01 6a).

const (
	minuteStep   = 10
	hoursPerRow  = 6
	hoursPerDay  = 24
	minsPerHour  = 60
	daysOffered  = 2 // today and tomorrow
	lastMinuteOf = minsPerHour - minuteStep
)

// The picker is one message, edited in place through three steps.

// dayBehaviour is stepDay: today or tomorrow.
func dayBehaviour() stepBehaviour {
	return stepBehaviour{view: dayView, onButton: (*session).dayButton}
}

// hourBehaviour is stepHour: the hours still ahead on the day picked.
func hourBehaviour() stepBehaviour {
	return stepBehaviour{view: hourView, onButton: (*session).hourButton}
}

// minuteBehaviour is stepMinute: the minutes still ahead in the hour picked.
func minuteBehaviour() stepBehaviour {
	return stepBehaviour{view: minuteView, onButton: (*session).minuteButton}
}

// askDay sends the picker (UC01 5).
func (s *session) askDay(ctx context.Context) error { return s.showNextStep(ctx, stepDay) }

func (s *session) dayButton(ctx context.Context, key, value string) (bool, error) {
	days, err := strconv.Atoi(value)
	if key != cbDay || err != nil || days < 0 || days >= daysOffered {
		return false, nil
	}
	s.conv.Plan.Date = dayStart(s.now(), days)
	return true, s.showPicker(ctx, s.conv.PromptID, stepHour, "")
}

func (s *session) hourButton(ctx context.Context, key, value string) (bool, error) {
	if key == cbBack && s.conv.Flow == flowRecurring {
		return true, s.choosePlace(ctx, placeDest, false, "")
	}
	if key == cbBack {
		return true, s.showPicker(ctx, s.conv.PromptID, stepDay, "")
	}
	h, err := strconv.Atoi(value)
	if key != cbHour || err != nil || h < 0 || h >= hoursPerDay {
		return false, nil
	}
	s.conv.Plan.Hour = h
	return true, s.showPicker(ctx, s.conv.PromptID, stepMinute, "")
}

func (s *session) minuteButton(ctx context.Context, key, value string) (bool, error) {
	if key == cbBack {
		return true, s.showPicker(ctx, s.conv.PromptID, stepHour, "")
	}
	m, err := strconv.Atoi(value)
	if key != cbMinute || err != nil || m < 0 || m > lastMinuteOf || m%minuteStep != 0 {
		return false, nil
	}
	if s.conv.Flow == flowRecurring {
		s.conv.Recurring.Minute = m
		return true, s.showNextStep(ctx, stepDays)
	}
	p := s.conv.Plan
	return true, s.arrivalPicked(ctx, at(p.Date, p.Hour, m))
}

// arrivalPicked checks the picked time is still ahead, then searches.
func (s *session) arrivalPicked(ctx context.Context, arriveBy time.Time) error {
	if !arriveBy.After(s.now()) {
		return s.timePassed(ctx, s.conv.PromptID)
	}
	s.conv.Plan.ArriveBy = arriveBy
	if err := s.answer(ctx, arrivalText(s.conv.Plan, s.now())); err != nil {
		return err
	}
	return s.search(ctx)
}

// timePassed turns message id back into the picker, saying the time has
// passed (UC01 6a).
func (s *session) timePassed(ctx context.Context, id int) error {
	return s.showPicker(ctx, id, stepHour, textTimePassed)
}

// showPicker turns message id into the picker at step, under an optional
// note. A step with nothing left to pick means time ran out while picking,
// so it steps back and says so.
func (s *session) showPicker(ctx context.Context, id int, step, note string) error {
	if open := s.openStep(step); open != step {
		step, note = open, textTimePassed
	}
	return s.redoStep(ctx, id, step, note)
}

// openStep is step, or the closest picker step before it with something left
// to offer: the hour picked may have no minutes left, or the day no hours.
func (s *session) openStep(step string) string {
	if step == stepMinute && len(s.openMinutes()) == 0 {
		step = stepHour
	}
	if step == stepHour && len(s.openHours()) == 0 {
		step = stepDay
	}
	return step
}

func dayView(s *session) Message {
	now := s.now()
	var days []Button
	for d := range daysOffered {
		if len(openHours(dayStart(now, d), now)) > 0 {
			days = append(days, Button{Text: dayLabel(dayStart(now, d), now), Data: fmt.Sprintf("%s:%d", cbDay, d)})
		}
	}
	return Message{
		Text:    under(tripEndsText(s.from(), s.conv.Plan), "When do you need to arrive?"),
		Buttons: [][]Button{days},
	}
}

func hourView(s *session) Message {
	p := s.conv.Plan
	hours := lo.Map(s.openHours(), func(h, _ int) Button {
		return Button{Text: fmt.Sprintf("%02d", h), Data: fmt.Sprintf("%s:%d", cbHour, h)}
	})
	text := under(tripEndsText(s.from(), p), "When do you need to arrive? Pick the hour.")
	if s.conv.Flow != flowRecurring {
		text = fmt.Sprintf("Arrive at <b>%s</b> %s. Which hour?", placeName(*p.To), dayPhrase(p.Date, s.now()))
	}
	return Message{
		Text:    text,
		Buttons: append(lo.Chunk(hours, hoursPerRow), backRow()),
	}
}

func minuteView(s *session) Message {
	p := s.conv.Plan
	minutes := lo.Map(s.openMinutes(), func(m, _ int) Button {
		return Button{Text: fmt.Sprintf("%02d:%02d", p.Hour, m), Data: fmt.Sprintf("%s:%02d", cbMinute, m)}
	})
	day := ""
	if s.conv.Flow != flowRecurring {
		day = " " + dayPhrase(p.Date, s.now())
	}
	return Message{
		Text:    fmt.Sprintf("Arrive at <b>%s</b>%s at <b>%02d</b>:__. Which minute?", placeName(*p.To), day, p.Hour),
		Buttons: [][]Button{minutes, backRow()},
	}
}

func backRow() []Button { return []Button{{Text: "‹ Back", Data: cbBack}} }

// openHours and openMinutes are what the picker offers: what is still ahead on
// the day picked, or everything for a recurring trip, which has no day.
func (s *session) openHours() []int {
	if s.conv.Flow == flowRecurring {
		return lo.Range(hoursPerDay)
	}
	return openHours(s.conv.Plan.Date, s.now())
}

func (s *session) openMinutes() []int {
	if s.conv.Flow == flowRecurring {
		return lo.RangeWithSteps(0, minsPerHour, minuteStep)
	}
	return openMinutes(s.conv.Plan.Date, s.conv.Plan.Hour, s.now())
}

// openHours lists the hours of date with a minute still ahead of now.
func openHours(date, now time.Time) []int {
	return lo.Filter(lo.Range(hoursPerDay), func(h, _ int) bool { return at(date, h, lastMinuteOf).After(now) })
}

// openMinutes lists the minutes of date's hour h still ahead of now.
func openMinutes(date time.Time, h int, now time.Time) []int {
	return lo.Filter(lo.RangeWithSteps(0, minsPerHour, minuteStep), func(m, _ int) bool { return at(date, h, m).After(now) })
}

// dayStart is midnight at the start of the day `days` after now's, in SGT.
func dayStart(now time.Time, days int) time.Time {
	y, m, d := now.In(clock.SGT).Date()
	return time.Date(y, m, d+days, 0, 0, 0, 0, clock.SGT)
}

// at is h:m on date's day, in SGT.
func at(date time.Time, h, m int) time.Time {
	y, mo, d := date.In(clock.SGT).Date()
	return time.Date(y, mo, d, h, m, 0, 0, clock.SGT)
}
