package futar

// A BKK válaszok belső típusai. Csak a ténylegesen használt mezők szerepelnek;
// az ismeretlen mezőket a JSON dekódoló figyelmen kívül hagyja.

type references struct {
	Routes map[string]apiRoute `json:"routes"`
	Trips  map[string]apiTrip  `json:"trips"`
	Stops  map[string]apiStop  `json:"stops"`
}

type apiRoute struct {
	ID        string `json:"id"`
	ShortName string `json:"shortName"`
	Type      string `json:"type"`
	Color     string `json:"color"`
	TextColor string `json:"textColor"`
}

type apiTrip struct {
	ID           string `json:"id"`
	RouteID      string `json:"routeId"`
	TripHeadsign string `json:"tripHeadsign"`
}

type apiStop struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	RouteIDs []string `json:"routeIds"`
}

type apiStopTime struct {
	StopHeadsign           string `json:"stopHeadsign"`
	DepartureTime          int64  `json:"departureTime"`
	PredictedDepartureTime int64  `json:"predictedDepartureTime"`
	TripID                 string `json:"tripId"`
}

// departuresData az arrivals-and-departures-for-stop válasz data mezője.
type departuresData struct {
	Entry struct {
		StopID    string        `json:"stopId"`
		StopTimes []apiStopTime `json:"stopTimes"`
	} `json:"entry"`
	References references `json:"references"`
}

// searchData a search válasz data mezője.
type searchData struct {
	Entry struct {
		StopIDs []string `json:"stopIds"`
	} `json:"entry"`
	References references `json:"references"`
}
