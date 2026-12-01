package futar

import (
	"context"
	"net/url"
	"sort"
	"strings"
)

// Stop egy keresési találat.
type Stop struct {
	ID     string
	Name   string
	Routes []string // a megállót érintő viszonylatok, pl. ["47", "49"]
}

// SearchStops megállókat keres név alapján. Az azonos nevű megállók (irányok)
// a Routes alapján különböztethetők meg.
func (c *Client) SearchStops(ctx context.Context, query string) ([]Stop, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("includeReferences", "true")

	var data searchData
	if err := c.get(ctx, "search.json", params, &data); err != nil {
		return nil, err
	}
	return parseSearch(&data), nil
}

func parseSearch(data *searchData) []Stop {
	ids := data.Entry.StopIDs
	if len(ids) == 0 {
		for id := range data.References.Stops {
			ids = append(ids, id)
		}
		sort.Strings(ids)
	}
	out := make([]Stop, 0, len(ids))
	for _, id := range ids {
		s, ok := data.References.Stops[id]
		if !ok {
			continue
		}
		stop := Stop{ID: id, Name: s.Name}
		seen := map[string]bool{}
		for _, rid := range s.RouteIDs {
			// Ugyanaz a viszonylatszám több route-azonosítóval is jöhet (pl. 49).
			if r, ok := data.References.Routes[rid]; ok && r.ShortName != "" && !seen[r.ShortName] {
				seen[r.ShortName] = true
				stop.Routes = append(stop.Routes, r.ShortName)
			}
		}
		out = append(out, stop)
	}
	return out
}
