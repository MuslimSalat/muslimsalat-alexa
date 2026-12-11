package salat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
)

// fakeTimes serves a timetable with the same wall-clock times every day in one zone, like a mosque timetable
// that keeps its times through a clock change, so tests can see DST move the instants and not the clock.
type fakeTimes struct {
	loc        *time.Location
	city       string
	method     string
	ramadan    [2]string // first and last local dates of Ramadan, YYYY-MM-DD
	notFound   map[string]bool
	mu         sync.Mutex
	keys       []prayer.Key
	ramadanDay prayer.Day
}

func newFakeTimes(zone, city string) *fakeTimes {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		panic(err)
	}
	return &fakeTimes{loc: loc, city: city, method: "Regent's Park Mosque (London Central Mosque)", notFound: map[string]bool{}}
}

func (f *fakeTimes) day(d time.Time, k prayer.Key) prayer.Day {
	at := func(h, m int) prayer.Clock {
		return prayer.Clock{At: time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, f.loc), OK: true}
	}
	day := prayer.Day{Date: time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, f.loc),
		Fajr: at(5, 30), Sunrise: at(7, 0), Dhuhr: at(12, 15), Asr: at(15, 0), Maghrib: at(17, 30), Isha: at(19, 0), Imsak: at(5, 20)}
	if k.Asr == "hanafi" {
		day.Asr = at(15, 45)
	}
	id := day.Date.Format("2006-01-02")
	day.Hijri = prayer.Hijri{Day: 2, Month: 7, Year: 1448}
	if f.ramadan[0] != "" && id >= f.ramadan[0] && id <= f.ramadan[1] {
		first, _ := time.ParseInLocation("2006-01-02", f.ramadan[0], f.loc)
		day.Hijri = prayer.Hijri{Day: int(day.Date.Sub(first).Hours()/24+0.5) + 1, Month: 9, Year: 1448}
	}
	return day
}

func (f *fakeTimes) info() prayer.Info {
	return prayer.Info{Name: f.city, City: f.city, Latitude: 51.5081, Longitude: -0.128, Timezone: f.loc.String(), Qibla: 118.99, MethodName: f.method}
}

func (f *fakeTimes) Window(ctx context.Context, k prayer.Key, from, to time.Time) (*prayer.Times, error) {
	f.mu.Lock()
	f.keys = append(f.keys, k)
	f.mu.Unlock()
	if f.notFound[strings.ToLower(k.Place)] {
		return nil, &prayer.PlaceNotFound{Place: k.Place}
	}
	tt := &prayer.Times{Info: f.info(), Loc: f.loc}
	lf, lt := from.In(f.loc), to.In(f.loc)
	for d := time.Date(lf.Year(), lf.Month(), lf.Day(), 0, 0, 0, 0, f.loc); !d.After(lt); d = d.AddDate(0, 0, 1) {
		tt.Days = append(tt.Days, f.day(d, k))
	}
	return tt, nil
}

func (f *fakeTimes) Day(ctx context.Context, k prayer.Key, date time.Time) (*prayer.Times, prayer.Day, error) {
	return &prayer.Times{Info: f.info(), Loc: f.loc}, f.day(date, k), nil
}

func (f *fakeTimes) Ramadan(ctx context.Context, k prayer.Key) (*prayer.Times, error) {
	first := time.Date(2027, 2, 8, 0, 0, 0, 0, f.loc)
	d := f.day(first, k)
	d.Hijri = prayer.Hijri{Day: 1, Month: 9, Year: 1448}
	return &prayer.Times{Info: f.info(), Loc: f.loc, Days: []prayer.Day{d}}, nil
}

// fakeAlexa records reminders.
type fakeAlexa struct {
	mu       sync.Mutex
	address  *alexa.Address
	created  map[string]alexa.Reminder // alert token → reminder
	deleted  []string
	refuse   bool
	sequence int
}

func newFakeAlexa() *fakeAlexa { return &fakeAlexa{created: map[string]alexa.Reminder{}} }

func (a *fakeAlexa) DeviceAddress(ctx context.Context, e *alexa.Envelope) (*alexa.Address, error) {
	if a.address == nil {
		return nil, alexa.ErrNoPermission
	}
	return a.address, nil
}

func (a *fakeAlexa) CreateReminder(ctx context.Context, endpoint, token string, r alexa.Reminder, now time.Time) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.refuse {
		return "", alexa.ErrNoPermission
	}
	a.sequence++
	tok := fmt.Sprintf("alert-%d", a.sequence)
	a.created[tok] = r
	return tok, nil
}

func (a *fakeAlexa) DeleteReminder(ctx context.Context, endpoint, token, alertToken string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deleted = append(a.deleted, alertToken)
	delete(a.created, alertToken)
	return nil
}

func (a *fakeAlexa) active() []alexa.Reminder {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []alexa.Reminder
	for _, r := range a.created {
		out = append(out, r)
	}
	return out
}

type harness struct {
	t     *testing.T
	skill *Skill
	times *fakeTimes
	api   *fakeAlexa
	st    *store.Store
	now   time.Time
}

func newHarness(t *testing.T, zone, city string, now time.Time) *harness {
	st, err := store.Open("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	h := &harness{t: t, times: newFakeTimes(zone, city), api: newFakeAlexa(), st: st, now: now}
	h.skill = &Skill{Times: h.times, Store: st, API: h.api, BaseURL: "https://alexa.muslimsalat.com",
		Now: func() time.Time { return h.now }, Background: func(f func()) { f() }, Wait: time.Second}
	return h
}

type slotv struct{ value, id string }

// request builds an Alexa request. opts: "reminders" grants the reminders permission, "address" the address one.
func (h *harness) request(typ, locale, intent string, slots map[string]slotv, opts ...string) *alexa.Envelope {
	h.t.Helper()
	perms := map[string]any{}
	scopes := map[string]any{}
	for _, o := range opts {
		switch o {
		case "reminders":
			scopes[alexa.ScopeReminders] = map[string]string{"status": "GRANTED"}
		case "address":
			perms["consentToken"] = "consent"
		}
	}
	perms["scopes"] = scopes
	req := map[string]any{"type": typ, "requestId": "r", "timestamp": h.now.UTC().Format(time.RFC3339), "locale": locale}
	if intent != "" {
		s := map[string]any{}
		for name, v := range slots {
			slot := map[string]any{"name": name, "value": v.value}
			if v.id != "" {
				slot["resolutions"] = map[string]any{"resolutionsPerAuthority": []any{map[string]any{"authority": "a",
					"status": map[string]string{"code": "ER_SUCCESS_MATCH"}, "values": []any{map[string]any{"value": map[string]string{"name": v.value, "id": v.id}}}}}}
			}
			s[name] = slot
		}
		req["intent"] = map[string]any{"name": intent, "slots": s}
	}
	env := map[string]any{"version": "1.0", "session": map[string]any{"new": true, "sessionId": "s", "user": map[string]any{"userId": "user-1"}},
		"context": map[string]any{"System": map[string]any{"user": map[string]any{"userId": "user-1", "permissions": perms},
			"device": map[string]any{"deviceId": "dev-1"}, "apiEndpoint": "https://api.eu.amazonalexa.com", "apiAccessToken": "token"}},
		"request": req}
	b, _ := json.Marshal(env)
	var e alexa.Envelope
	if err := json.Unmarshal(b, &e); err != nil {
		h.t.Fatal(err)
	}
	return &e
}

func (h *harness) ask(locale, intent string, slots map[string]slotv, opts ...string) *alexa.ResponseEnvelope {
	return h.skill.Handle(context.Background(), h.request("IntentRequest", locale, intent, slots, opts...))
}

func speech(r *alexa.ResponseEnvelope) string {
	if r.Response.OutputSpeech == nil {
		return ""
	}
	return r.Response.OutputSpeech.SSML
}

func (h *harness) setCity(city string) {
	h.t.Helper()
	u, _ := h.st.SalatUser("user-1")
	u.Place = city
	u.PlaceSource = "spoken"
	if err := h.st.SaveSalatUser(u); err != nil {
		h.t.Fatal(err)
	}
}
