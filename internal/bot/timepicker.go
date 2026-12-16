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

// askDay sends the picker (UC01 5).
func (s *session) askDay(ctx context.Context) error {
	s.conv.Step = stepDay
	return s.prompt(ctx, s.picker(""))
}

// timeButton handles taps on the picker.
func (s *session) timeButton(ctx context.Context, key, value string) (bool, error) {
	now := s.now()
	p := &s.conv.Plan
	switch {
	case key == cbBack && s.conv.Step == stepHour:
		s.conv.Step = stepDay
	case key == cbBack && s.conv.Step == stepMinute:
		s.conv.Step = stepHour
	case key == cbDay && s.conv.Step == stepDay:
		days, err := strconv.Atoi(value)
		if err != nil || days < 0 || days >= daysOffered {
			return false, nil
		}
		p.Date = dayStart(now, days)
		s.conv.Step = stepHour
	case key == cbHour && s.conv.Step == stepHour:
		h, err := strconv.Atoi(value)
		if err != nil || h < 0 || h >= hoursPerDay {
			return false, nil
		}
		p.Hour = h
		s.conv.Step = stepMinute
	case key == cbMinute && s.conv.Step == stepMinute:
		m, err := strconv.Atoi(value)
		if err != nil || m < 0 || m > lastMinuteOf || m%minuteStep != 0 {
			return false, nil
		}
		return true, s.arrivalPicked(ctx, at(p.Date, p.Hour, m))
	default:
		return false, nil
	}
	// A step with nothing left to pick means time ran out while picking.
	note := lo.Ternary(s.repickIfPassed(), textTimePassed, "")
	return true, s.replace(ctx, s.conv.PromptID, s.picker(note))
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
	s.conv.Step = stepHour
	s.repickIfPassed()
	return s.replace(ctx, id, s.picker(textTimePassed))
}

// repickIfPassed steps the picker back while the step it is on has nothing
// left to offer: the hour picked has no minutes left, or the day no hours.
// It reports whether it stepped back.
func (s *session) repickIfPassed() bool {
	now := s.now()
	p := s.conv.Plan
	from := s.conv.Step
	if s.conv.Step == stepMinute && len(openMinutes(p.Date, p.Hour, now)) == 0 {
		s.conv.Step = stepHour
	}
	if s.conv.Step == stepHour && len(openHours(p.Date, now)) == 0 {
		s.conv.Step = stepDay
	}
	return s.conv.Step != from
}

// picker renders the picker for the current step, with an optional note
// first.
func (s *session) picker(note string) Message {
	now := s.now()
	p := s.conv.Plan
	dest := placeName(*p.To)
	var text string
	var rows [][]Button
	switch s.conv.Step {
	case stepDay:
		text = fmt.Sprintf("When do you need to arrive at <b>%s</b>?", dest)
		var days []Button
		for d := range daysOffered {
			if len(openHours(dayStart(now, d), now)) > 0 {
				days = append(days, Button{Text: dayLabel(dayStart(now, d), now), Data: fmt.Sprintf("%s:%d", cbDay, d)})
			}
		}
		rows = [][]Button{days}
	case stepHour:
		text = fmt.Sprintf("Arrive at <b>%s</b> %s. Which hour?", dest, dayPhrase(p.Date, now))
		hourButtons := lo.Map(openHours(p.Date, now), func(h, _ int) Button {
			return Button{Text: fmt.Sprintf("%02d", h), Data: fmt.Sprintf("%s:%d", cbHour, h)}
		})
		rows = append(lo.Chunk(hourButtons, hoursPerRow), backRow())
	default: // stepMinute
		text = fmt.Sprintf("Arrive at <b>%s</b> %s at <b>%02d</b>:__. Which minute?", dest, dayPhrase(p.Date, now), p.Hour)
		minuteButtons := lo.Map(openMinutes(p.Date, p.Hour, now), func(m, _ int) Button {
			return Button{Text: fmt.Sprintf("%02d:%02d", p.Hour, m), Data: fmt.Sprintf("%s:%02d", cbMinute, m)}
		})
		rows = [][]Button{minuteButtons, backRow()}
	}
	if note != "" {
		text = note + "\n\n" + text
	}
	return Message{Text: text, Buttons: rows}
}

func backRow() []Button { return []Button{{Text: "‹ Back", Data: cbBack}} }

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
