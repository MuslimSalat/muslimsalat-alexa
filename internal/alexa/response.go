package alexa

import (
	"html"
	"strconv"
	"strings"
)

// ResponseEnvelope is the answer to Alexa.
type ResponseEnvelope struct {
	Version           string         `json:"version"`
	SessionAttributes map[string]any `json:"sessionAttributes,omitempty"`
	Response          Response       `json:"response"`
}

type Response struct {
	OutputSpeech     *OutputSpeech `json:"outputSpeech,omitempty"`
	Card             *Card         `json:"card,omitempty"`
	Reprompt         *Reprompt     `json:"reprompt,omitempty"`
	Directives       []any         `json:"directives,omitempty"`
	ShouldEndSession *bool         `json:"shouldEndSession,omitempty"`
}

type OutputSpeech struct {
	Type string `json:"type"` // SSML
	SSML string `json:"ssml"`
}

type Card struct {
	Type        string   `json:"type"` // Simple, Standard, AskForPermissionsConsent
	Title       string   `json:"title,omitempty"`
	Content     string   `json:"content,omitempty"`
	Text        string   `json:"text,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

type Reprompt struct {
	OutputSpeech *OutputSpeech `json:"outputSpeech"`
}

// Builder makes a response step by step.
type Builder struct {
	r     ResponseEnvelope
	attrs map[string]any
}

func NewResponse() *Builder { return &Builder{r: ResponseEnvelope{Version: "1.0"}} }

// Speak sets the speech; ssml is a fragment of SSML (use Escape for plain text in it).
func (b *Builder) Speak(ssml string) *Builder {
	b.r.Response.OutputSpeech = &OutputSpeech{Type: "SSML", SSML: "<speak>" + ssml + "</speak>"}
	return b
}

// Ask keeps the session open with a reprompt.
func (b *Builder) Ask(ssml string) *Builder {
	b.r.Response.Reprompt = &Reprompt{OutputSpeech: &OutputSpeech{Type: "SSML", SSML: "<speak>" + ssml + "</speak>"}}
	f := false
	b.r.Response.ShouldEndSession = &f
	return b
}

// End closes the session.
func (b *Builder) End() *Builder {
	t := true
	b.r.Response.ShouldEndSession = &t
	return b
}

// Leave leaves shouldEndSession out (AudioPlayer responses, and devices that keep listening for a moment).
func (b *Builder) Leave() *Builder {
	b.r.Response.ShouldEndSession = nil
	return b
}

func (b *Builder) Card(title, content string) *Builder {
	b.r.Response.Card = &Card{Type: "Simple", Title: title, Content: content}
	return b
}

// AskForPermission shows the permissions card in the Alexa app.
func (b *Builder) AskForPermission(scopes ...string) *Builder {
	b.r.Response.Card = &Card{Type: "AskForPermissionsConsent", Permissions: scopes}
	return b
}

func (b *Builder) Directive(d any) *Builder {
	b.r.Response.Directives = append(b.r.Response.Directives, d)
	return b
}

// SetAttr keeps a value in the session.
func (b *Builder) SetAttr(k string, v any) *Builder {
	if b.attrs == nil {
		b.attrs = map[string]any{}
	}
	b.attrs[k] = v
	return b
}

func (b *Builder) Build() *ResponseEnvelope {
	if len(b.attrs) > 0 {
		b.r.SessionAttributes = b.attrs
	}
	return &b.r
}

// Empty is the answer to requests that need none (AudioPlayer events, SessionEndedRequest).
func Empty() *ResponseEnvelope { return &ResponseEnvelope{Version: "1.0"} }

// Escape makes plain text safe inside SSML (apostrophes stay as they are, so cards read naturally).
func Escape(s string) string { return ssmlEscaper.Replace(s) }

var ssmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

// Audio is an SSML audio clip (an HTTPS MP3 at 48 kbps and 16, 22.05 or 24 kHz).
func Audio(url string) string { return `<audio src="` + html.EscapeString(url) + `"/>` }

// Lang wraps text in another language's voice, e.g. Arabic names inside English.
func Lang(locale, s string) string { return `<lang xml:lang="` + locale + `">` + s + `</lang>` }

func Break(ms int) string {
	return `<break time="` + strconv.Itoa(ms) + `ms"/>`
}

// PlainText strips SSML tags, for cards.
func PlainText(ssml string) string {
	var sb strings.Builder
	in := false
	for _, r := range ssml {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			sb.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(html.UnescapeString(sb.String())), " ")
}

// ---------- AudioPlayer ----------

type audioPlay struct {
	Type         string    `json:"type"`
	PlayBehavior string    `json:"playBehavior"`
	AudioItem    audioItem `json:"audioItem"`
}

type audioItem struct {
	Stream   stream         `json:"stream"`
	Metadata *AudioMetadata `json:"metadata,omitempty"`
}

type stream struct {
	URL                   string `json:"url"`
	Token                 string `json:"token"`
	ExpectedPreviousToken string `json:"expectedPreviousToken,omitempty"`
	OffsetInMilliseconds  int64  `json:"offsetInMilliseconds"`
}

// AudioMetadata is shown on screen devices.
type AudioMetadata struct {
	Title    string `json:"title,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	Art      *Image `json:"art,omitempty"`
}

type Image struct {
	Sources []ImageSource `json:"sources"`
}

type ImageSource struct {
	URL string `json:"url"`
}

// Play replaces whatever is playing with a stream.
func Play(url, token string, offset int64, meta *AudioMetadata) any {
	return audioPlay{Type: "AudioPlayer.Play", PlayBehavior: "REPLACE_ALL",
		AudioItem: audioItem{Stream: stream{URL: url, Token: token, OffsetInMilliseconds: offset}, Metadata: meta}}
}

// Enqueue adds a stream after the one playing (sent on PlaybackNearlyFinished).
func Enqueue(url, token, previous string, meta *AudioMetadata) any {
	return audioPlay{Type: "AudioPlayer.Play", PlayBehavior: "ENQUEUE",
		AudioItem: audioItem{Stream: stream{URL: url, Token: token, ExpectedPreviousToken: previous}, Metadata: meta}}
}

// Stop stops the audio player.
func Stop() any { return map[string]string{"type": "AudioPlayer.Stop"} }

// ClearQueue clears what is queued after the current stream.
func ClearQueue() any {
	return map[string]string{"type": "AudioPlayer.ClearQueue", "clearBehavior": "CLEAR_ENQUEUED"}
}

// ---------- voice permissions ----------

// AskForPermission asks for a permission by voice (Connections.SendRequest AskFor). The answer comes back as a
// Connections.Response request with status ACCEPTED, DENIED or NOT_ANSWERED.
func AskFor(scope, token string) any {
	return map[string]any{
		"type": "Connections.SendRequest",
		"name": "AskFor",
		"payload": map[string]any{
			"@type":            "AskForPermissionsConsentRequest",
			"@version":         "2",
			"permissionScopes": []map[string]string{{"permissionScope": scope, "consentLevel": "ACCOUNT"}},
		},
		"token": token,
	}
}

// PermissionAnswer reads a Connections.Response to AskFor: "ACCEPTED", "DENIED" or "NOT_ANSWERED".
func (e *Envelope) PermissionAnswer() string {
	if e.Request.Type != "Connections.Response" || e.Request.Name != "AskFor" {
		return ""
	}
	var p struct {
		Status string `json:"status"`
	}
	_ = jsonUnmarshal(e.Request.Payload, &p)
	return p.Status
}
