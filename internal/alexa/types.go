// Package alexa is the small part of the Alexa Skills Kit both skills need: the request and response JSON,
// request-signature verification, and the Alexa APIs (device address, reminders, skill messaging).
package alexa

import (
	"encoding/json"
	"strings"
)

// Envelope is one request from Alexa.
type Envelope struct {
	Version string   `json:"version"`
	Session *Session `json:"session,omitempty"`
	Context Context  `json:"context"`
	Request Request  `json:"request"`
}

type Session struct {
	New         bool           `json:"new"`
	SessionID   string         `json:"sessionId"`
	Application Application    `json:"application"`
	User        User           `json:"user"`
	Attributes  map[string]any `json:"attributes,omitempty"`
}

type Application struct {
	ApplicationID string `json:"applicationId"`
}

type User struct {
	UserID      string       `json:"userId"`
	Permissions *Permissions `json:"permissions,omitempty"`
}

type Permissions struct {
	ConsentToken string `json:"consentToken,omitempty"`
	Scopes       map[string]struct {
		Status string `json:"status"`
	} `json:"scopes,omitempty"`
}

type Context struct {
	System      System            `json:"System"`
	AudioPlayer *AudioPlayerState `json:"AudioPlayer,omitempty"`
}

type System struct {
	Application    Application `json:"application"`
	User           User        `json:"user"`
	Device         Device      `json:"device"`
	APIEndpoint    string      `json:"apiEndpoint"`
	APIAccessToken string      `json:"apiAccessToken"`
}

type Device struct {
	DeviceID            string                     `json:"deviceId"`
	SupportedInterfaces map[string]json.RawMessage `json:"supportedInterfaces,omitempty"`
}

type AudioPlayerState struct {
	Token                string `json:"token"`
	OffsetInMilliseconds int64  `json:"offsetInMilliseconds"`
	PlayerActivity       string `json:"playerActivity"`
}

type Request struct {
	Type      string `json:"type"`
	RequestID string `json:"requestId"`
	Timestamp string `json:"timestamp"`
	Locale    string `json:"locale"`

	Intent *Intent `json:"intent,omitempty"`

	// SessionEndedRequest and System.ExceptionEncountered
	Reason string    `json:"reason,omitempty"`
	Error  *ErrorObj `json:"error,omitempty"`

	// AudioPlayer.* and PlaybackController.*
	Token                string `json:"token,omitempty"`
	OffsetInMilliseconds int64  `json:"offsetInMilliseconds,omitempty"`

	// Connections.Response (the answer to a voice permission request)
	Name    string            `json:"name,omitempty"`
	Status  *ConnectionStatus `json:"status,omitempty"`
	Payload json.RawMessage   `json:"payload,omitempty"`

	// AlexaSkillEvent.*
	Body json.RawMessage `json:"body,omitempty"`

	// Messaging.MessageReceived (sent through the Skill Messaging API)
	Message map[string]any `json:"message,omitempty"`
}

type ErrorObj struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type ConnectionStatus struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Intent struct {
	Name               string          `json:"name"`
	ConfirmationStatus string          `json:"confirmationStatus,omitempty"`
	Slots              map[string]Slot `json:"slots,omitempty"`
}

type Slot struct {
	Name        string       `json:"name"`
	Value       string       `json:"value,omitempty"`
	Resolutions *Resolutions `json:"resolutions,omitempty"`
}

type Resolutions struct {
	PerAuthority []struct {
		Authority string `json:"authority"`
		Status    struct {
			Code string `json:"code"`
		} `json:"status"`
		Values []struct {
			Value struct {
				Name string `json:"name"`
				ID   string `json:"id"`
			} `json:"value"`
		} `json:"values"`
	} `json:"resolutionsPerAuthority"`
}

// UserID is the user's id, wherever this request carries it (skill events have no session).
func (e *Envelope) UserID() string {
	if e.Context.System.User.UserID != "" {
		return e.Context.System.User.UserID
	}
	if e.Session != nil {
		return e.Session.User.UserID
	}
	return ""
}

// ApplicationID is the skill id the request was sent to.
func (e *Envelope) ApplicationID() string {
	if e.Context.System.Application.ApplicationID != "" {
		return e.Context.System.Application.ApplicationID
	}
	if e.Session != nil {
		return e.Session.Application.ApplicationID
	}
	return ""
}

// IntentName is the intent's name, or "" for other requests.
func (e *Envelope) IntentName() string {
	if e.Request.Intent == nil {
		return ""
	}
	return e.Request.Intent.Name
}

// Slot returns a slot's spoken value ("" when empty).
func (e *Envelope) Slot(name string) string {
	if e.Request.Intent == nil {
		return ""
	}
	return strings.TrimSpace(e.Request.Intent.Slots[name].Value)
}

// SlotID returns the id entity resolution matched for a slot of a custom type, or "" when it matched nothing.
func (e *Envelope) SlotID(name string) string {
	if e.Request.Intent == nil {
		return ""
	}
	s, ok := e.Request.Intent.Slots[name]
	if !ok || s.Resolutions == nil {
		return ""
	}
	for _, a := range s.Resolutions.PerAuthority {
		if a.Status.Code == "ER_SUCCESS_MATCH" && len(a.Values) > 0 {
			return a.Values[0].Value.ID
		}
	}
	return ""
}

// Language is the request's language: "en", "ar", ...
func (e *Envelope) Language() string {
	l, _, _ := strings.Cut(e.Request.Locale, "-")
	return strings.ToLower(l)
}

// HasPermission says whether the user granted a permission scope (reminders: alexa::alerts:reminders:skill:readwrite).
func (e *Envelope) HasPermission(scope string) bool {
	p := e.Context.System.User.Permissions
	if p == nil {
		return false
	}
	if s, ok := p.Scopes[scope]; ok {
		return s.Status == "GRANTED"
	}
	return false
}

// HasConsentToken says whether the user granted any of the skill's device permissions (the address).
func (e *Envelope) HasConsentToken() bool {
	p := e.Context.System.User.Permissions
	return p != nil && p.ConsentToken != ""
}

// SupportsAudioPlayer says whether the device can play long audio.
func (e *Envelope) SupportsAudioPlayer() bool {
	_, ok := e.Context.System.Device.SupportedInterfaces["AudioPlayer"]
	return ok
}

// Session attribute helpers.
func (e *Envelope) Attr(name string) string {
	if e.Session == nil || e.Session.Attributes == nil {
		return ""
	}
	s, _ := e.Session.Attributes[name].(string)
	return s
}
