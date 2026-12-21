package bot

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// MapRoute is the route a user chose, as the route map draws it.
type MapRoute struct {
	From, To  core.Place
	ArriveBy  time.Time
	Itinerary core.Itinerary
	Fare      core.Fare
	HasFare   bool // false when the fare is unknown
}

// mapParam is the query parameter carrying the route message's ID.
const mapParam = "m"

// mapLink is the Map button's address for the route shown in message id.
func mapLink(mapURL string, id int) string {
	return mapURL + "?" + url.Values{mapParam: {strconv.Itoa(id)}}.Encode()
}

// ChosenRoute returns the route the user chose, for the route map opened
// from message messageID. ok is false once that message no longer shows the
// route: the user went back, chose another, set an alert or started another
// flow. So an old Map button never shows some other route.
//
// The route is a Google result, read from the conversation, which keeps it
// only while the user chooses (planData).
func (b *TelegramBot) ChosenRoute(ctx context.Context, telegramID int64, messageID int) (r MapRoute, ok bool, err error) {
	c, ok, err := b.Store.Conversation(ctx, telegramID)
	if err != nil || !ok {
		return MapRoute{}, false, err
	}
	p := c.Plan
	if c.Flow != flowPlan || c.Step != stepRoute || c.PromptID != messageID ||
		p.To == nil || p.Chosen < 0 || p.Chosen >= len(p.Options) {
		return MapRoute{}, false, nil
	}
	from := p.From
	if from == nil {
		u, ok, err := b.Store.User(ctx, telegramID)
		if err != nil || !ok || u.Home == nil {
			return MapRoute{}, false, err
		}
		from = u.Home
	}
	o := p.Options[p.Chosen]
	return MapRoute{From: *from, To: *p.To, ArriveBy: p.ArriveBy, Itinerary: o.Itinerary, Fare: o.Fare, HasFare: o.HasFare}, true, nil
}

// MapMessageID reads the route message's ID from the query of a Map
// button's address; ok is false if there is none.
func MapMessageID(q url.Values) (id int, ok bool) {
	id, err := strconv.Atoi(q.Get(mapParam))
	return id, err == nil && id > 0
}
