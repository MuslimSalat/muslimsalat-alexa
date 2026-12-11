package alexa

import (
	"bytes"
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

// Scopes the skills ask for.
const (
	ScopeReminders = "alexa::alerts:reminders:skill:readwrite"
	ScopeAddress   = "read::alexa:device:all:address"
)

// ErrNoPermission means the user has not granted the permission an API needs (HTTP 401 or 403).
var ErrNoPermission = errors.New("permission not granted")

// API calls the Alexa REST APIs with a request's apiEndpoint and apiAccessToken.
type API struct {
	HTTP *http.Client
}

func (a *API) client() *http.Client {
	if a != nil && a.HTTP != nil {
		return a.HTTP
	}
	return &http.Client{Timeout: 4 * time.Second}
}

func (a *API) do(ctx context.Context, method, endpoint, token, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(endpoint, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return ErrNoPermission
	case resp.StatusCode == http.StatusNoContent:
		return nil
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return &APIError{Status: resp.StatusCode, Body: string(b)}
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

// APIError is an answer other than 2xx, 401 and 403.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("alexa api %d: %.200s", e.Status, e.Body) }

// ---------- device address ----------

// Address is the device's address as the Device Address API gives it; only the city, region and country are used.
type Address struct {
	City          string `json:"city"`
	StateOrRegion string `json:"stateOrRegion"`
	CountryCode   string `json:"countryCode"`
	PostalCode    string `json:"postalCode"`
}

// DeviceAddress reads the address set for the device in the Alexa app.
func (a *API) DeviceAddress(ctx context.Context, e *Envelope) (*Address, error) {
	s := e.Context.System
	if s.APIAccessToken == "" || s.Device.DeviceID == "" {
		return nil, ErrNoPermission
	}
	var addr Address
	err := a.do(ctx, http.MethodGet, s.APIEndpoint, s.APIAccessToken, "/v1/devices/"+url.PathEscape(s.Device.DeviceID)+"/settings/address", nil, &addr)
	if err != nil {
		return nil, err
	}
	return &addr, nil
}

// ---------- reminders ----------

// Reminder is one reminder to create. Alexa says the text at that time, with its own reminder chime.
type Reminder struct {
	At       string // local wall-clock time "2006-01-02T15:04:05" in TimeZone
	TimeZone string // IANA zone of the place
	Locale   string
	Text     string
}

type reminderBody struct {
	RequestTime string `json:"requestTime"`
	Trigger     struct {
		Type          string `json:"type"`
		ScheduledTime string `json:"scheduledTime"`
		TimeZoneID    string `json:"timeZoneId"`
	} `json:"trigger"`
	AlertInfo struct {
		SpokenInfo struct {
			Content []struct {
				Locale string `json:"locale"`
				Text   string `json:"text"`
			} `json:"content"`
		} `json:"spokenInfo"`
	} `json:"alertInfo"`
	PushNotification struct {
		Status string `json:"status"`
	} `json:"pushNotification"`
}

// CreateReminder creates a one-off reminder and returns its alert token.
func (a *API) CreateReminder(ctx context.Context, endpoint, token string, r Reminder, now time.Time) (string, error) {
	var b reminderBody
	b.RequestTime = now.UTC().Format("2006-01-02T15:04:05.000Z")
	b.Trigger.Type = "SCHEDULED_ABSOLUTE"
	b.Trigger.ScheduledTime = r.At
	b.Trigger.TimeZoneID = r.TimeZone
	b.AlertInfo.SpokenInfo.Content = append(b.AlertInfo.SpokenInfo.Content, struct {
		Locale string `json:"locale"`
		Text   string `json:"text"`
	}{r.Locale, r.Text})
	b.PushNotification.Status = "ENABLED"
	var out struct {
		AlertToken string `json:"alertToken"`
	}
	if err := a.do(ctx, http.MethodPost, endpoint, token, "/v1/alerts/reminders", b, &out); err != nil {
		return "", err
	}
	if out.AlertToken == "" {
		return "", errors.New("alexa api: no alertToken")
	}
	return out.AlertToken, nil
}

// DeleteReminder deletes one reminder. A reminder that is already gone is not an error.
func (a *API) DeleteReminder(ctx context.Context, endpoint, token, alertToken string) error {
	err := a.do(ctx, http.MethodDelete, endpoint, token, "/v1/alerts/reminders/"+url.PathEscape(alertToken), nil, nil)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return nil
	}
	return err
}

// ListedReminder is one reminder the skill has set, as Alexa lists it.
type ListedReminder struct {
	AlertToken string `json:"alertToken"`
	Status     string `json:"status"` // ON, COMPLETED
}

// ListReminders lists the reminders this skill has set for the user.
func (a *API) ListReminders(ctx context.Context, endpoint, token string) ([]ListedReminder, error) {
	var out struct {
		Alerts []ListedReminder `json:"alerts"`
	}
	if err := a.do(ctx, http.MethodGet, endpoint, token, "/v1/alerts/reminders", nil, &out); err != nil {
		return nil, err
	}
	return out.Alerts, nil
}
