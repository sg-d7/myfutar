// Package futar a BKK FUTÁR nyilvános API kliense.
package futar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL a BKK FUTÁR API alapcíme.
const DefaultBaseURL = "https://futar.bkk.hu/api/query/v1/ws/otp/api/where"

// maxBody a beolvasott válasz maximális mérete.
const maxBody = 5 << 20

// Client a BKK FUTÁR API-t hívja. Az APIKey soha nem jelenik meg a visszaadott hibákban.
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client

	now func() time.Time // tesztekhez; nil esetén time.Now
}

// New új klienst ad az alapcímmel és 10 másodperces időkorláttal.
func New(apiKey string) *Client {
	return &Client{
		BaseURL: DefaultBaseURL,
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

// APIError a BKK által a válasz törzsében jelzett hiba.
type APIError struct {
	HTTPStatus int
	Code       int
	Status     string
	Text       string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("BKK API hiba (HTTP %d, kód %d", e.HTTPStatus, e.Code)
	if e.Status != "" {
		msg += ", " + e.Status
	}
	msg += ")"
	if e.Text != "" {
		msg += ": " + e.Text
	}
	return msg
}

// envelope a BKK válaszok közös kerete.
type envelope struct {
	Code   int             `json:"code"`
	Status string          `json:"status"`
	Text   string          `json:"text"`
	Data   json.RawMessage `json:"data"`
}

func (c *Client) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// fetch lekéri a végpontot, és a nyers választ adja vissza (HTTP 200 esetén).
func (c *Client) fetch(ctx context.Context, endpoint string, params url.Values) ([]byte, error) {
	q := url.Values{}
	for k, v := range params {
		q[k] = v
	}
	q.Set("key", c.APIKey)
	q.Set("version", "3")
	u := strings.TrimRight(c.BaseURL, "/") + "/" + endpoint + "?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("BKK kérés összeállítása sikertelen: %w", c.redact(err))
	}
	req.Header.Set("User-Agent", "myfutar")
	req.Header.Set("Accept", "application/json")

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("BKK kérés sikertelen: %w", c.redact(err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("BKK válasz olvasása sikertelen: %w", c.redact(err))
	}
	if resp.StatusCode != http.StatusOK {
		apiErr := &APIError{HTTPStatus: resp.StatusCode}
		var env envelope
		if json.Unmarshal(body, &env) == nil {
			apiErr.Code, apiErr.Status, apiErr.Text = env.Code, env.Status, env.Text
		}
		return nil, c.redact(apiErr)
	}
	return body, nil
}

// get lekéri a végpontot, ellenőrzi a keretet, és a data mezőt a out-ba tölti.
func (c *Client) get(ctx context.Context, endpoint string, params url.Values, out any) error {
	body, err := c.fetch(ctx, endpoint, params)
	if err != nil {
		return err
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("BKK válasz nem értelmezhető: %w", c.redact(err))
	}
	if env.Code != http.StatusOK || (env.Status != "" && env.Status != "OK") {
		return c.redact(&APIError{HTTPStatus: http.StatusOK, Code: env.Code, Status: env.Status, Text: env.Text})
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return errors.New("BKK válasz nem tartalmaz adatot")
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return fmt.Errorf("BKK válasz adatai nem értelmezhetők: %w", c.redact(err))
	}
	return nil
}

// redact eltávolítja az API-kulcsot a hibából. A *url.Error a teljes kérés URL-jét
// tartalmazza, ezért azt helyben javítja; minden más esetben szöveges cserét végez.
func (c *Client) redact(err error) error {
	if err == nil || c.APIKey == "" {
		return err
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = c.hideKey(ue.URL)
	}
	msg := err.Error()
	if strings.Contains(msg, c.APIKey) || strings.Contains(msg, url.QueryEscape(c.APIKey)) {
		return errors.New(c.hideKey(msg))
	}
	return err
}

func (c *Client) hideKey(s string) string {
	s = strings.ReplaceAll(s, c.APIKey, "***")
	return strings.ReplaceAll(s, url.QueryEscape(c.APIKey), "***")
}
