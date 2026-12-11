// Package salat is the MuslimSalat Alexa skill: prayer times from the local mosque's timetable, the next prayer,
// Qibla, Ramadan, the Hijri date, the adhan, and reminders at prayer times through the Alexa Reminders API.
//
// Data comes from the MuslimSalat v5 API as apps/SPEC.md section 2 says: with no method and no Asr the server answers
// with the place's local mosque's timetable, so the skill sends asr only when the user chose one, never a method,
// and says whose timetable it is (prayer_method_name). Times are wall-clock times in the place's timezone_name.
package salat

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
)

// Timetables is what the skill needs from the prayer.Service (a fake in tests).
type Timetables interface {
	Window(ctx context.Context, k prayer.Key, from, to time.Time) (*prayer.Times, error)
	Day(ctx context.Context, k prayer.Key, date time.Time) (*prayer.Times, prayer.Day, error)
	Ramadan(ctx context.Context, k prayer.Key) (*prayer.Times, error)
}

// AlexaAPI is the part of the Alexa APIs the skill calls (a fake in tests).
type AlexaAPI interface {
	DeviceAddress(ctx context.Context, e *alexa.Envelope) (*alexa.Address, error)
	CreateReminder(ctx context.Context, endpoint, token string, r alexa.Reminder, now time.Time) (string, error)
	DeleteReminder(ctx context.Context, endpoint, token, alertToken string) error
}

type Skill struct {
	Times Timetables
	Store *store.Store
	API   AlexaAPI
	// BaseURL is where this service is served (https://alexa.muslimsalat.com), for the adhan clips.
	BaseURL string
	Now     func() time.Time
	// Background runs reminder work after the answer has gone; tests run it at once.
	Background func(func())
	// Wait is how long an answer waits for reminders to be set before it speaks (Alexa allows about 8 s in all).
	Wait time.Duration
}

func (s *Skill) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Skill) background(f func()) {
	if s.Background != nil {
		s.Background(f)
		return
	}
	go f()
}

// query is what an intent asked, kept in the session while the skill asks for the city.
type query struct {
	Intent, Prayer, Date, City, Asr string
}

func readQuery(e *alexa.Envelope) query {
	return query{Intent: e.IntentName(), Prayer: e.SlotID("prayer"), Date: e.Slot("date"), City: e.Slot("city"), Asr: e.SlotID("asr")}
}

func (q query) encode() string {
	return strings.Join([]string{q.Intent, q.Prayer, q.Date, q.Asr}, "|")
}

func decodeQuery(s string) (query, bool) {
	p := strings.Split(s, "|")
	if len(p) != 4 || p[0] == "" {
		return query{}, false
	}
	return query{Intent: p[0], Prayer: p[1], Date: p[2], Asr: p[3]}, true
}

// req is one request being answered.
type req struct {
	ctx context.Context
	e   *alexa.Envelope
	u   *store.SalatUser
	l   string // en or ar
}

func (s *Skill) Handle(ctx context.Context, e *alexa.Envelope) *alexa.ResponseEnvelope {
	uid := e.UserID()
	switch e.Request.Type {
	case "AlexaSkillEvent.SkillDisabled":
		if err := s.Store.ForgetSalatUser(uid); err != nil {
			log.Printf("salat: forget user: %v", err)
		}
		return alexa.Empty()
	case "AlexaSkillEvent.SkillPermissionChanged", "AlexaSkillEvent.SkillPermissionAccepted":
		s.permissionsChanged(e)
		return alexa.Empty()
	case "SessionEndedRequest":
		return alexa.Empty()
	case "System.ExceptionEncountered":
		if e.Request.Error != nil {
			log.Printf("salat: exception from Alexa: %s %s", e.Request.Error.Type, e.Request.Error.Message)
		}
		return alexa.Empty()
	}

	u, err := s.Store.SalatUser(uid)
	if err != nil {
		log.Printf("salat: load user: %v", err)
		u = &store.SalatUser{UserID: uid}
	}
	if changed := u.Locale != e.Request.Locale || u.APIEndpoint != e.Context.System.APIEndpoint; changed && uid != "" {
		u.Locale, u.APIEndpoint = e.Request.Locale, e.Context.System.APIEndpoint
		if u.Place != "" || len(u.Prayers) > 0 {
			_ = s.Store.SaveSalatUser(u)
		}
	}
	r := &req{ctx: ctx, e: e, u: u, l: lang(e.Request.Locale)}

	// any visit tops up the reminders when a day has passed since the last time
	if NeedsTopUp(u, s.now()) && e.Context.System.APIAccessToken != "" && e.HasPermission(alexa.ScopeReminders) {
		endpoint, token := e.Context.System.APIEndpoint, e.Context.System.APIAccessToken
		uc := *u
		s.background(func() { s.topUp(&uc, endpoint, token) })
	}

	switch e.Request.Type {
	case "LaunchRequest":
		return s.launch(r)
	case "Connections.Response":
		return s.permissionAnswer(r)
	case "IntentRequest":
		return s.intent(r, readQuery(e))
	}
	return alexa.Empty()
}

func (s *Skill) intent(r *req, q query) *alexa.ResponseEnvelope {
	switch q.Intent {
	case "PrayerTimeIntent":
		return s.prayerTime(r, q)
	case "NextPrayerIntent":
		return s.nextPrayer(r, q)
	case "TodayTimesIntent":
		return s.todayTimes(r, q)
	case "QiblaIntent":
		return s.qibla(r, q)
	case "HijriDateIntent":
		return s.hijri(r, q)
	case "SuhoorIntent", "IftarIntent", "RamadanIntent":
		return s.ramadan(r, q)
	case "SetCityIntent":
		return s.setCity(r, q)
	case "UseAddressIntent":
		return s.useAddress(r)
	case "WhereIntent":
		return s.where(r, q)
	case "AsrIntent":
		return s.setAsr(r, q)
	case "LocalMosqueIntent":
		q.Asr = "local"
		return s.setAsr(r, q)
	case "RemindersOnIntent":
		return s.remindersOn(r, q)
	case "RemindersOffIntent":
		return s.remindersOff(r, q)
	case "RemindersStatusIntent":
		return s.remindersStatus(r)
	case "PlayAdhanIntent":
		return s.adhan(r, q)
	case "ForgetIntent":
		return s.forget(r)
	case "AMAZON.HelpIntent":
		return alexa.NewResponse().Speak(t(r.l, "help")).Ask(t(r.l, "reprompt")).Build()
	case "AMAZON.CancelIntent", "AMAZON.StopIntent", "AMAZON.NavigateHomeIntent", "AMAZON.NoIntent", "AMAZON.PauseIntent":
		return alexa.NewResponse().Speak(t(r.l, "bye")).End().Build()
	case "AMAZON.YesIntent":
		return alexa.NewResponse().Speak(t(r.l, "reprompt")).Ask(t(r.l, "reprompt")).Build()
	}
	return alexa.NewResponse().Speak(t(r.l, "fallback")).Ask(t(r.l, "reprompt")).Build()
}

// ---------- place ----------

var errAskCity = errors.New("ask for the city")

// key finds the place for an answer: a city named in the request, else the user's saved place, else the device's
// address (when the user allowed it). Asr is sent only when the user chose one; a method never is.
func (s *Skill) key(r *req, q query) (prayer.Key, error) {
	if q.City != "" {
		p, err := prayer.CleanPlace(q.City)
		if err != nil {
			return prayer.Key{}, &prayer.PlaceNotFound{Place: q.City}
		}
		return prayer.Key{Place: p, Asr: r.u.Asr}, nil
	}
	if r.u.Place != "" {
		return prayer.Key{Place: r.u.Place, Asr: r.u.Asr}, nil
	}
	if r.e.HasConsentToken() {
		if p, err := s.addressPlace(r); err == nil && p != "" {
			r.u.Place, r.u.PlaceSource = p, "address"
			_ = s.Store.SaveSalatUser(r.u)
			return prayer.Key{Place: p, Asr: r.u.Asr}, nil
		}
	}
	return prayer.Key{}, errAskCity
}

// addressPlace turns the device's address into a place for the API: the city, region and country only.
func (s *Skill) addressPlace(r *req) (string, error) {
	a, err := s.API.DeviceAddress(r.ctx, r.e)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, p := range []string{a.City, a.StateOrRegion, a.CountryCode} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	if a.City == "" && a.PostalCode != "" {
		parts = []string{a.PostalCode, a.CountryCode}
	}
	if len(parts) == 0 || (a.City == "" && a.PostalCode == "") {
		return "", nil
	}
	return prayer.CleanPlace(strings.Join(parts, ", "))
}

// window fetches today and tomorrow at the place (and more days for reminders).
func (s *Skill) window(r *req, k prayer.Key, days int) (*prayer.Times, error) {
	now := s.now()
	tt, err := s.Times.Window(r.ctx, k, now, now.Add(time.Duration(days)*24*time.Hour+6*time.Hour))
	if err != nil {
		return nil, err
	}
	c := *tt // a copy: the timetable itself is shared through the cache
	c.Info.City = spokenPlace(k.Place, tt.Info)
	return &c, nil
}

var coordinates = regexp.MustCompile(`^-?\d+(\.\d+)?,-?\d+(\.\d+)?$`)

// spokenPlace is the place as the user knows it: the city they said ("Manchester", where the API may answer
// "Greater Manchester"), or the first part of the device address's city; for coordinates, the API's city.
func spokenPlace(place string, info prayer.Info) string {
	if place != "" && !coordinates.MatchString(place) {
		first, _, _ := strings.Cut(place, ",")
		if first = strings.TrimSpace(first); first != "" {
			return first
		}
	}
	if info.City != "" {
		return info.City
	}
	return info.Name
}

// fail turns an error into speech.
func (s *Skill) fail(r *req, q query, err error) *alexa.ResponseEnvelope {
	var nf *prayer.PlaceNotFound
	switch {
	case errors.Is(err, errAskCity):
		b := alexa.NewResponse().Speak(t(r.l, "ask_city")).Ask(t(r.l, "ask_city_short")).AskForPermission(alexa.ScopeAddress)
		if q.Intent != "" && q.Intent != "SetCityIntent" {
			b.SetAttr("pending", q.encode())
		}
		return b.Build()
	case errors.As(err, &nf):
		b := alexa.NewResponse().Speak(t(r.l, "not_found", alexa.Escape(nf.Place))).Ask(t(r.l, "ask_city_short"))
		if q.Intent != "" && q.Intent != "SetCityIntent" {
			b.SetAttr("pending", q.encode())
		}
		return b.Build()
	}
	log.Printf("salat: %s: %v", q.Intent, err)
	return alexa.NewResponse().Speak(t(r.l, "api_down")).End().Build()
}

func source(l string, info prayer.Info) string {
	if info.MethodName == "" {
		return ""
	}
	return t(l, "source", alexa.Escape(info.MethodName))
}

// days finds today and tomorrow in a window, by the place's own date.
func days(tt *prayer.Times, now time.Time) (today, tomorrow *prayer.Day) {
	local := now.In(tt.Loc)
	for i := range tt.Days {
		d := &tt.Days[i]
		switch {
		case sameDay(d.Date, local):
			today = d
		case sameDay(d.Date, local.AddDate(0, 0, 1)):
			tomorrow = d
		}
	}
	return
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func (s *Skill) say(r *req, speech string) *alexa.ResponseEnvelope {
	return alexa.NewResponse().Speak(speech).Card(t(r.l, "card_title"), alexa.PlainText(speech)).End().Build()
}

// ---------- launch ----------

func (s *Skill) launch(r *req) *alexa.ResponseEnvelope {
	k, err := s.key(r, query{})
	if err != nil {
		if errors.Is(err, errAskCity) {
			speech := t(r.l, "welcome_first") + t(r.l, "ask_city")
			return alexa.NewResponse().Speak(speech).Ask(t(r.l, "ask_city_short")).AskForPermission(alexa.ScopeAddress).Build()
		}
		return s.fail(r, query{Intent: "LaunchRequest"}, err)
	}
	tt, err := s.window(r, k, 1)
	if err != nil {
		return s.fail(r, query{Intent: "LaunchRequest"}, err)
	}
	speech := t(r.l, "welcome")
	if p, at, ok := next(tt, s.now()); ok {
		speech += t(r.l, "next", placeName(tt.Info), p, clock(r.l, at), duration(r.l, at.Sub(s.now()))) + source(r.l, tt.Info) + " "
	}
	speech += t(r.l, "help")
	return alexa.NewResponse().Speak(speech).Ask(t(r.l, "reprompt")).Build()
}

// next finds the next of the five prayers (sunrise is not a prayer).
func next(tt *prayer.Times, now time.Time) (name string, at time.Time, ok bool) {
	return nextIn(tt, now, "en")
}

func nextIn(tt *prayer.Times, now time.Time, l string) (string, time.Time, bool) {
	today, tomorrow := days(tt, now)
	for _, d := range []*prayer.Day{today, tomorrow} {
		if d == nil {
			continue
		}
		for _, p := range []string{prayer.Fajr, prayer.Dhuhr, prayer.Asr, prayer.Maghrib, prayer.Isha} {
			if c := d.Get(p); c.OK && c.At.After(now) {
				return labelFor(l, p, d.Date), c.At.In(tt.Loc), true
			}
		}
	}
	return "", time.Time{}, false
}

// ---------- answers ----------

func (s *Skill) nextPrayer(r *req, q query) *alexa.ResponseEnvelope {
	k, err := s.key(r, q)
	if err != nil {
		return s.fail(r, q, err)
	}
	tt, err := s.window(r, k, 1)
	if err != nil {
		return s.fail(r, q, err)
	}
	p, at, ok := nextIn(tt, s.now(), r.l)
	if !ok {
		return s.fail(r, q, fmt.Errorf("no next prayer in the window"))
	}
	return s.say(r, t(r.l, "next", placeName(tt.Info), p, clock(r.l, at), duration(r.l, at.Sub(s.now())))+source(r.l, tt.Info))
}

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// askedDate reads an AMAZON.DATE value that names one day; anything else (a week, a month) means today.
func askedDate(v string, loc *time.Location) (time.Time, bool) {
	if !isoDate.MatchString(v) {
		return time.Time{}, false
	}
	d, err := time.ParseInLocation("2006-01-02", v, loc)
	return d, err == nil
}

func (s *Skill) prayerTime(r *req, q query) *alexa.ResponseEnvelope {
	p := q.Prayer
	switch p {
	case "":
		return s.nextPrayer(r, q)
	case "iftar":
		return s.ramadan(r, query{Intent: "IftarIntent", City: q.City})
	case "suhoor":
		return s.ramadan(r, query{Intent: "SuhoorIntent", City: q.City})
	case "jumuah":
		p = prayer.Dhuhr
	}
	k, err := s.key(r, q)
	if err != nil {
		return s.fail(r, q, err)
	}
	tt, err := s.window(r, k, 1)
	if err != nil {
		return s.fail(r, q, err)
	}
	now := s.now()
	today, tomorrow := days(tt, now)
	if d, ok := askedDate(q.Date, tt.Loc); ok && !sameDay(d, now.In(tt.Loc)) {
		_, day, err := s.Times.Day(r.ctx, k, d)
		if err != nil || !day.Get(p).OK {
			return alexa.NewResponse().Speak(t(r.l, "no_day")).Ask(t(r.l, "reprompt")).Build()
		}
		return s.say(r, t(r.l, "prayer_on", dayName(r.l, day.Date), labelFor(r.l, p, day.Date), placeName(tt.Info), clock(r.l, day.Get(p).At))+source(r.l, tt.Info))
	}
	if today == nil || !today.Get(p).OK {
		return alexa.NewResponse().Speak(t(r.l, "no_day")).Ask(t(r.l, "reprompt")).Build()
	}
	c := today.Get(p)
	if c.At.After(now) {
		return s.say(r, t(r.l, "prayer_at", labelFor(r.l, p, today.Date), placeName(tt.Info), clock(r.l, c.At), duration(r.l, c.At.Sub(now)))+source(r.l, tt.Info))
	}
	if tomorrow != nil && tomorrow.Get(p).OK {
		return s.say(r, t(r.l, "prayer_was", labelFor(r.l, p, today.Date), placeName(tt.Info), clock(r.l, c.At), clock(r.l, tomorrow.Get(p).At))+source(r.l, tt.Info))
	}
	return s.say(r, t(r.l, "prayer_on", t(r.l, "today_word"), labelFor(r.l, p, today.Date), placeName(tt.Info), clock(r.l, c.At))+source(r.l, tt.Info))
}

func dayList(l string, d prayer.Day) string {
	var items []string
	for _, p := range prayer.Order {
		if c := d.Get(p); c.OK {
			items = append(items, labelFor(l, p, d.Date)+" "+clock(l, c.At))
		}
	}
	return list(l, items)
}

func (s *Skill) todayTimes(r *req, q query) *alexa.ResponseEnvelope {
	k, err := s.key(r, q)
	if err != nil {
		return s.fail(r, q, err)
	}
	tt, err := s.window(r, k, 1)
	if err != nil {
		return s.fail(r, q, err)
	}
	now := s.now()
	if d, ok := askedDate(q.Date, tt.Loc); ok && !sameDay(d, now.In(tt.Loc)) {
		_, day, err := s.Times.Day(r.ctx, k, d)
		if err != nil {
			return alexa.NewResponse().Speak(t(r.l, "no_day")).Ask(t(r.l, "reprompt")).Build()
		}
		return s.say(r, t(r.l, "on_day", placeName(tt.Info), dayName(r.l, day.Date), dayList(r.l, day))+source(r.l, tt.Info))
	}
	today, _ := days(tt, now)
	if today == nil {
		return s.fail(r, q, fmt.Errorf("no today in the window"))
	}
	return s.say(r, t(r.l, "today", placeName(tt.Info), dayList(r.l, *today))+source(r.l, tt.Info))
}

func (s *Skill) qibla(r *req, q query) *alexa.ResponseEnvelope {
	k, err := s.key(r, q)
	if err != nil {
		return s.fail(r, q, err)
	}
	tt, err := s.window(r, k, 0)
	if err != nil {
		return s.fail(r, q, err)
	}
	in := tt.Info
	km := prayer.KaabaDistanceKm(in.Latitude, in.Longitude)
	deg := int(in.Qibla + 0.5)
	return s.say(r, t(r.l, "qibla", placeName(in), deg, compass(r.l, in.Qibla), distance(r.l, r.e.Request.Locale, km)))
}

func (s *Skill) hijri(r *req, q query) *alexa.ResponseEnvelope {
	k, err := s.key(r, q)
	if err != nil {
		return s.fail(r, q, err)
	}
	tt, err := s.window(r, k, 0)
	if err != nil {
		return s.fail(r, q, err)
	}
	today, _ := days(tt, s.now())
	if today == nil || !today.Hijri.OK() {
		return s.fail(r, q, fmt.Errorf("no hijri date"))
	}
	return s.say(r, t(r.l, "hijri", placeName(tt.Info), hijriText(r.l, today.Hijri)))
}

func (s *Skill) ramadan(r *req, q query) *alexa.ResponseEnvelope {
	k, err := s.key(r, q)
	if err != nil {
		return s.fail(r, q, err)
	}
	tt, err := s.window(r, k, 1)
	if err != nil {
		return s.fail(r, q, err)
	}
	now := s.now()
	today, tomorrow := days(tt, now)
	if today == nil {
		return s.fail(r, q, fmt.Errorf("no today in the window"))
	}
	place := placeName(tt.Info)
	pick := func(c prayer.Clock) (*prayer.Day, string) { // today's, or tomorrow's once today's has passed
		if c.OK && c.At.After(now) {
			return today, t(r.l, "today_word")
		}
		return tomorrow, t(r.l, "tomorrow_word")
	}
	switch q.Intent {
	case "SuhoorIntent":
		if d, when := pick(today.Fajr); d != nil && d.Hijri.IsRamadan() && d.Fajr.OK {
			imsak := d.Imsak
			if !imsak.OK {
				imsak = d.Fajr
			}
			return s.say(r, t(r.l, "suhoor_ends", place, clock(r.l, d.Fajr.At), when, clock(r.l, imsak.At))+source(r.l, tt.Info))
		}
	case "IftarIntent":
		if d, when := pick(today.Maghrib); d != nil && d.Hijri.IsRamadan() && d.Maghrib.OK {
			return s.say(r, t(r.l, "iftar_at", place, clock(r.l, d.Maghrib.At), when)+source(r.l, tt.Info))
		}
	default:
		if today.Hijri.IsRamadan() && today.Maghrib.OK {
			speech := t(r.l, "ramadan_today", today.Hijri.Day, place, clock(r.l, today.Maghrib.At))
			if !today.Maghrib.At.After(now) && tomorrow != nil && tomorrow.Maghrib.OK && tomorrow.Hijri.IsRamadan() {
				speech = t(r.l, "ramadan_today", today.Hijri.Day, place, clock(r.l, today.Maghrib.At)) + t(r.l, "ramadan_done", clock(r.l, today.Maghrib.At), clock(r.l, tomorrow.Maghrib.At))
			}
			return s.say(r, speech+source(r.l, tt.Info))
		}
	}
	return s.ramadanComing(r, k, tt.Info)
}

// ramadanComing answers outside Ramadan: the expected first day, and its suhoor and iftar times.
func (s *Skill) ramadanComing(r *req, k prayer.Key, info prayer.Info) *alexa.ResponseEnvelope {
	rt, err := s.Times.Ramadan(r.ctx, k)
	if err != nil || len(rt.Days) == 0 {
		if err != nil {
			log.Printf("salat: ramadan.json: %v", err)
		}
		return s.say(r, t(r.l, "ramadan_nodata"))
	}
	first := rt.Days[0]
	now := s.now().In(rt.Loc)
	if !first.Date.After(now) || !first.Fajr.OK || !first.Maghrib.OK {
		return s.say(r, t(r.l, "ramadan_nodata"))
	}
	daysTo := int(first.Date.Sub(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, rt.Loc)).Hours()/24 + 0.5)
	var until string
	if r.l == "ar" {
		until = arCount(daysTo, "يوم", "يومين", "أيام")
	} else {
		until = plural(daysTo, "day", "days")
	}
	year := first.Hijri.Year
	return s.say(r, t(r.l, "ramadan_coming", year, dayName(r.l, first.Date), until, placeName(info), clock(r.l, first.Fajr.At), clock(r.l, first.Maghrib.At))+source(r.l, info))
}

// ---------- the user's place and Asr ----------

func (s *Skill) setCity(r *req, q query) *alexa.ResponseEnvelope {
	if q.City == "" {
		return alexa.NewResponse().Speak(t(r.l, "ask_city_short")).Ask(t(r.l, "ask_city_short")).Build()
	}
	place, err := prayer.CleanPlace(q.City)
	if err != nil {
		return s.fail(r, q, &prayer.PlaceNotFound{Place: q.City})
	}
	k := prayer.Key{Place: place, Asr: r.u.Asr}
	tt, err := s.window(r, k, 1)
	if err != nil {
		return s.fail(r, q, err)
	}
	r.u.Place, r.u.PlaceSource = place, "spoken"
	if err := s.Store.SaveSalatUser(r.u); err != nil {
		log.Printf("salat: save city: %v", err)
	}
	s.replanSoon(r)
	speech := t(r.l, "city_set", placeName(tt.Info), source(r.l, tt.Info))
	if pending, ok := decodeQuery(r.e.Attr("pending")); ok {
		speech = t(r.l, "city_set", placeName(tt.Info), "") // the answer below names the timetable
		// answer what was asked before the city
		pending.City = ""
		ans := s.intent(r, pending)
		if ans.Response.OutputSpeech != nil {
			inner := strings.TrimSuffix(strings.TrimPrefix(ans.Response.OutputSpeech.SSML, "<speak>"), "</speak>")
			ans.Response.OutputSpeech.SSML = "<speak>" + speech + " " + inner + "</speak>"
		}
		return ans
	}
	if p, at, ok := nextIn(tt, s.now(), r.l); ok {
		speech += " " + t(r.l, "next_short", p, clock(r.l, at), duration(r.l, at.Sub(s.now())))
	}
	return s.say(r, speech)
}

func (s *Skill) useAddress(r *req) *alexa.ResponseEnvelope {
	if !r.e.HasConsentToken() {
		return alexa.NewResponse().Speak(t(r.l, "address_card")).Ask(t(r.l, "ask_city_short")).AskForPermission(alexa.ScopeAddress).Build()
	}
	p, err := s.addressPlace(r)
	if errors.Is(err, alexa.ErrNoPermission) {
		return alexa.NewResponse().Speak(t(r.l, "address_card")).Ask(t(r.l, "ask_city_short")).AskForPermission(alexa.ScopeAddress).Build()
	}
	if err != nil || p == "" {
		return alexa.NewResponse().Speak(t(r.l, "address_empty")).Ask(t(r.l, "ask_city_short")).Build()
	}
	k := prayer.Key{Place: p, Asr: r.u.Asr}
	tt, err := s.window(r, k, 1)
	if err != nil {
		return s.fail(r, query{Intent: "UseAddressIntent"}, err)
	}
	r.u.Place, r.u.PlaceSource = p, "address"
	_ = s.Store.SaveSalatUser(r.u)
	s.replanSoon(r)
	return s.say(r, t(r.l, "city_set", placeName(tt.Info), source(r.l, tt.Info)))
}

func (s *Skill) where(r *req, q query) *alexa.ResponseEnvelope {
	k, err := s.key(r, query{Intent: q.Intent})
	if err != nil {
		return s.fail(r, q, err)
	}
	tt, err := s.window(r, k, 0)
	if err != nil {
		return s.fail(r, q, err)
	}
	return alexa.NewResponse().Speak(t(r.l, "city_is", placeName(tt.Info), source(r.l, tt.Info))).Card(t(r.l, "card_title"), alexa.PlainText(t(r.l, "city_is", placeName(tt.Info), source(r.l, tt.Info)))).End().Build()
}

func (s *Skill) setAsr(r *req, q query) *alexa.ResponseEnvelope {
	var speech string
	switch q.Asr {
	case "hanafi":
		r.u.Asr = "hanafi"
		speech = t(r.l, "asr_set", t(r.l, "asr_hanafi"))
	case "standard":
		r.u.Asr = "shafi"
		speech = t(r.l, "asr_set", t(r.l, "asr_standard"))
	default: // "local", or not understood: back to the local mosque
		r.u.Asr = ""
		speech = t(r.l, "local_set")
	}
	if err := s.Store.SaveSalatUser(r.u); err != nil {
		log.Printf("salat: save asr: %v", err)
	}
	s.replanSoon(r)
	return s.say(r, speech)
}

// ---------- adhan ----------

func (s *Skill) adhan(r *req, q query) *alexa.ResponseEnvelope {
	file := "adhan.mp3"
	if q.Prayer == prayer.Fajr {
		file = "adhan-fajr.mp3" // Fajr has its own adhan, with "as-salatu khayrun min an-nawm"
	}
	return alexa.NewResponse().Speak(alexa.Audio(strings.TrimRight(s.BaseURL, "/")+"/audio/"+file)).
		Card(t(r.l, "card_title"), t(r.l, "adhan_card")).End().Build()
}
