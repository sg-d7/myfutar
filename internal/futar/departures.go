package futar

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// Departure egy induló járat egy megállóból.
type Departure struct {
	Route     string    // viszonylatszám, pl. "7"
	RouteType string    // pl. "BUS", "TRAM"
	Color     string    // háttérszín, hex, # nélkül
	TextColor string    // szövegszín, hex, # nélkül
	Headsign  string    // úti cél
	Time      time.Time // indulás ideje (előrejelzett, ha van)
	Realtime  bool      // az idő valós idejű előrejelzés
}

// Departures a megálló következő indulásait adja vissza a következő minutesAfter percben,
// idő szerint rendezve. A már elment járatok nem szerepelnek.
func (c *Client) Departures(ctx context.Context, stopID string, minutesAfter int) ([]Departure, error) {
	if stopID == "" {
		return nil, errors.New("hiányzó megállóazonosító")
	}
	params := url.Values{}
	params.Set("stopId", stopID)
	params.Set("minutesBefore", "0")
	params.Set("minutesAfter", strconv.Itoa(minutesAfter))
	params.Set("includeReferences", "true")

	var data departuresData
	if err := c.get(ctx, "arrivals-and-departures-for-stop.json", params, &data); err != nil {
		return nil, err
	}
	return parseDepartures(&data, c.clock()), nil
}

// parseDepartures a nyers válaszból megjeleníthető indulásokat készít.
func parseDepartures(data *departuresData, now time.Time) []Departure {
	out := make([]Departure, 0, len(data.Entry.StopTimes))
	for _, st := range data.Entry.StopTimes {
		ts, realtime := st.PredictedDepartureTime, true
		if ts == 0 {
			ts, realtime = st.DepartureTime, false
		}
		if ts == 0 {
			continue // végállomásra érkező járat, nem indul
		}
		t := time.Unix(ts, 0)
		if t.Before(now) {
			continue
		}
		dep := Departure{Headsign: st.StopHeadsign, Time: t, Realtime: realtime}
		if trip, ok := data.References.Trips[st.TripID]; ok {
			if dep.Headsign == "" {
				dep.Headsign = trip.TripHeadsign
			}
			if r, ok := data.References.Routes[trip.RouteID]; ok {
				dep.Route = r.ShortName
				dep.RouteType = r.Type
				dep.Color = r.Color
				dep.TextColor = r.TextColor
			}
		}
		out = append(out, dep)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}
