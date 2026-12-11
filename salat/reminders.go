package salat

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
)

// chosen turns "remind me at Fajr" into the prayers to remind at, added to those already on;
// no prayer means all of them.
func chosen(slot string, current []string) []string {
	switch slot {
	case "", "all":
		return append([]string(nil), AllPrayers...)
	case "iftar":
		slot = prayer.Maghrib
	case "jumuah":
		slot = prayer.Dhuhr
	case prayer.Sunrise:
		return current // no reminder at sunrise: it is not a prayer
	}
	out := append([]string(nil), current...)
	for _, p := range out {
		if p == slot {
			return out
		}
	}
	return append(out, slot)
}

// spokenPrayers lists the prayers reminders are on for ("every prayer" for all of them).
func spokenPrayers(l string, prayers []string) string {
	all := map[string]bool{}
	for _, p := range prayers {
		all[p] = true
	}
	if all[prayer.Fajr] && all[prayer.Dhuhr] && all[prayer.Asr] && all[prayer.Maghrib] && all[prayer.Isha] {
		return t(l, "all_prayers")
	}
	var names []string
	for _, p := range AllPrayers {
		if all[p] {
			names = append(names, prayerName(l, p))
		}
	}
	return list(l, names)
}

func (s *Skill) remindersOn(r *req, q query) *alexa.ResponseEnvelope {
	if q.City != "" { // "remind me at prayer times in Leeds" also saves Leeds
		if p, err := prayer.CleanPlace(q.City); err == nil {
			if _, err := s.window(r, prayer.Key{Place: p, Asr: r.u.Asr}, 0); err != nil {
				return s.fail(r, q, err)
			}
			r.u.Place, r.u.PlaceSource = p, "spoken"
		}
		q.City = ""
	}
	if _, err := s.key(r, q); err != nil {
		return s.fail(r, q, err)
	}
	prayers := chosen(q.Prayer, r.u.Prayers)
	if !r.e.HasPermission(alexa.ScopeReminders) {
		// Alexa asks by voice; the answer comes back as a Connections.Response with this token
		_ = s.Store.SaveSalatUser(r.u)
		return alexa.NewResponse().Speak(t(r.l, "rem_ask")).Directive(alexa.AskFor(alexa.ScopeReminders, "reminders|"+strings.Join(prayers, ","))).Build()
	}
	return s.setReminders(r, prayers)
}

// setReminders saves the choice and sets the reminders, waiting briefly so a refusal can be spoken.
func (s *Skill) setReminders(r *req, prayers []string) *alexa.ResponseEnvelope {
	k, err := s.key(r, query{})
	if err != nil {
		return s.fail(r, query{Intent: "RemindersOnIntent"}, err)
	}
	tt, err := s.window(r, k, Horizon)
	if err != nil {
		return s.fail(r, query{Intent: "RemindersOnIntent"}, err)
	}
	r.u.Prayers = prayers
	if err := s.Store.SaveSalatUser(r.u); err != nil {
		log.Printf("salat: save reminders: %v", err)
	}
	want := Plan(tt.Days, prayers, s.now(), MaxReminders)
	endpoint, token := r.e.Context.System.APIEndpoint, r.e.Context.System.APIAccessToken
	uc := *r.u
	done := make(chan error, 1)
	s.background(func() { done <- s.sync(&uc, tt, endpoint, token) })
	wait := s.Wait
	if wait == 0 {
		wait = 3 * time.Second
	}
	select {
	case err := <-done:
		if errors.Is(err, alexa.ErrNoPermission) {
			return alexa.NewResponse().Speak(t(r.l, "rem_denied")).AskForPermission(alexa.ScopeReminders).End().Build()
		}
		if err != nil {
			log.Printf("salat: set reminders: %v", err)
			return s.say(r, t(r.l, "rem_failed"))
		}
	case <-time.After(wait): // still creating the later days; the first ones went through
	}
	speech := t(r.l, "rem_set", spokenPrayers(r.l, prayers), placeName(tt.Info), "", "")
	if len(want) > 0 {
		w := want[0]
		speech = t(r.l, "rem_set", spokenPrayers(r.l, prayers), placeName(tt.Info), wantName(r.l, w), clock(r.l, w.At.In(tt.Loc)))
	}
	speech += t(r.l, "rem_ahead")
	speech += t(r.l, "rem_adhan")
	return s.say(r, speech)
}

func wantName(l string, w Want) string {
	if w.Prayer == "suhoor" {
		return prayerName(l, "suhoor")
	}
	return labelFor(l, w.Prayer, w.Date.Date)
}

func (s *Skill) remindersOff(r *req, q query) *alexa.ResponseEnvelope {
	if len(r.u.Prayers) == 0 {
		return s.say(r, t(r.l, "rem_none"))
	}
	var keep []string
	if q.Prayer != "" && q.Prayer != "all" {
		drop := q.Prayer
		if drop == "iftar" {
			drop = prayer.Maghrib
		}
		for _, p := range r.u.Prayers {
			if p != drop {
				keep = append(keep, p)
			}
		}
	}
	r.u.Prayers = keep
	_ = s.Store.SaveSalatUser(r.u)
	endpoint, token := r.e.Context.System.APIEndpoint, r.e.Context.System.APIAccessToken
	uc := *r.u
	s.background(func() {
		var tt *prayer.Times
		if len(uc.Prayers) > 0 {
			tt, _ = s.Times.Window(context.Background(), prayer.Key{Place: uc.Place, Asr: uc.Asr}, s.now(), s.now().Add(Horizon*24*time.Hour+6*time.Hour))
		}
		if err := s.sync(&uc, tt, endpoint, token); err != nil {
			log.Printf("salat: reminders off: %v", err)
		}
	})
	if len(keep) > 0 {
		return s.remindersStatusFor(r, keep)
	}
	return s.say(r, t(r.l, "rem_off"))
}

func (s *Skill) remindersStatus(r *req) *alexa.ResponseEnvelope {
	if len(r.u.Prayers) == 0 {
		return s.say(r, t(r.l, "rem_none"))
	}
	return s.remindersStatusFor(r, r.u.Prayers)
}

func (s *Skill) remindersStatusFor(r *req, prayers []string) *alexa.ResponseEnvelope {
	k, err := s.key(r, query{})
	if err != nil {
		return s.fail(r, query{Intent: "RemindersStatusIntent"}, err)
	}
	tt, err := s.window(r, k, 1)
	if err != nil {
		return s.fail(r, query{Intent: "RemindersStatusIntent"}, err)
	}
	want := Plan(tt.Days, prayers, s.now(), 1)
	if len(want) == 0 {
		return s.say(r, t(r.l, "rem_set", spokenPrayers(r.l, prayers), placeName(tt.Info), "", ""))
	}
	return s.say(r, t(r.l, "rem_status", spokenPrayers(r.l, prayers), placeName(tt.Info), wantName(r.l, want[0]), clock(r.l, want[0].At.In(tt.Loc))))
}

// permissionAnswer is Alexa's answer after it asked the user, by voice, to allow reminders.
func (s *Skill) permissionAnswer(r *req) *alexa.ResponseEnvelope {
	var p struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(r.e.Request.Payload, &p)
	if r.e.Request.Name != "AskFor" {
		return alexa.Empty()
	}
	if p.Status != "ACCEPTED" {
		return alexa.NewResponse().Speak(t(r.l, "rem_denied")).End().Build()
	}
	prayers := AllPrayers
	if tok := r.e.Request.Token; strings.HasPrefix(tok, "reminders|") {
		if list := strings.TrimPrefix(tok, "reminders|"); list != "" {
			prayers = strings.Split(list, ",")
		}
	}
	return s.setReminders(r, prayers)
}

// permissionsChanged follows the user's choices in the Alexa app: without the reminders permission the skill's
// reminders are gone, and without the address permission a place taken from the address is forgotten.
func (s *Skill) permissionsChanged(e *alexa.Envelope) {
	var body struct {
		Accepted []struct {
			Scope string `json:"scope"`
		} `json:"acceptedPermissions"`
	}
	_ = json.Unmarshal(e.Request.Body, &body)
	granted := map[string]bool{}
	for _, a := range body.Accepted {
		granted[a.Scope] = true
	}
	u, err := s.Store.SalatUser(e.UserID())
	if err != nil {
		return
	}
	changed := false
	if !granted[alexa.ScopeReminders] && len(u.Prayers) > 0 {
		u.Prayers = nil
		changed = true
		if have, err := s.Store.Reminders(u.UserID); err == nil {
			for _, h := range have {
				_ = s.Store.RemoveReminder(u.UserID, h.Day, h.Prayer)
			}
		}
	}
	if !granted[alexa.ScopeAddress] && u.PlaceSource == "address" {
		u.Place, u.PlaceSource = "", ""
		changed = true
	}
	if changed {
		_ = s.Store.SaveSalatUser(u)
	}
}

// replanSoon re-plans reminders after the place or Asr changed (the times move).
func (s *Skill) replanSoon(r *req) {
	if len(r.u.Prayers) == 0 || r.e.Context.System.APIAccessToken == "" {
		return
	}
	endpoint, token := r.e.Context.System.APIEndpoint, r.e.Context.System.APIAccessToken
	uc := *r.u
	s.background(func() { s.topUp(&uc, endpoint, token) })
}

func (s *Skill) topUp(u *store.SalatUser, endpoint, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var tt *prayer.Times
	if len(u.Prayers) > 0 && u.Place != "" {
		var err error
		tt, err = s.Times.Window(ctx, prayer.Key{Place: u.Place, Asr: u.Asr}, s.now(), s.now().Add(Horizon*24*time.Hour+6*time.Hour))
		if err != nil {
			log.Printf("salat: top-up timetable: %v", err)
			return
		}
	}
	if err := s.sync(u, tt, endpoint, token); err != nil {
		log.Printf("salat: top-up: %v", err)
	}
}

// sync makes the user's reminders match their choice: it plans from the timetable, then deletes and creates
// reminders through Alexa and records them. tt may be nil when reminders are off.
func (s *Skill) sync(u *store.SalatUser, tt *prayer.Times, endpoint, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	now := s.now()
	var want []Want
	if len(u.Prayers) > 0 && tt != nil {
		want = Plan(tt.Days, u.Prayers, now, MaxReminders)
	}
	have, err := s.Store.Reminders(u.UserID)
	if err != nil {
		return err
	}
	create, remove, expired := Diff(want, have, now)
	for _, h := range expired {
		_ = s.Store.RemoveReminder(u.UserID, h.Day, h.Prayer)
	}
	for _, h := range remove {
		if err := s.API.DeleteReminder(ctx, endpoint, token, h.AlertToken); err != nil {
			if errors.Is(err, alexa.ErrNoPermission) {
				return s.lostPermission(u, err)
			}
			log.Printf("salat: delete reminder: %v", err)
			continue
		}
		_ = s.Store.RemoveReminder(u.UserID, h.Day, h.Prayer)
	}
	if len(create) > 0 {
		l := lang(u.Locale)
		locale := u.Locale
		if locale == "" {
			locale = "en-US"
		}
		place := spokenPlace(u.Place, tt.Info)
		// the first reminder alone, so a refusal stops everything; then four at a time
		first, rest := create[0], create[1:]
		if err := s.create(ctx, u, first, tt, place, l, locale, endpoint, token); err != nil {
			if errors.Is(err, alexa.ErrNoPermission) {
				return s.lostPermission(u, err)
			}
			return err
		}
		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		var mu sync.Mutex
		var failed error
		for _, w := range rest {
			wg.Add(1)
			sem <- struct{}{}
			go func(w Want) {
				defer wg.Done()
				defer func() { <-sem }()
				if err := s.create(ctx, u, w, tt, place, l, locale, endpoint, token); err != nil {
					mu.Lock()
					failed = err
					mu.Unlock()
				}
			}(w)
		}
		wg.Wait()
		if failed != nil {
			log.Printf("salat: some reminders were not created: %v", failed)
		}
	}
	u.ToppedUp = now
	if cur, err := s.Store.SalatUser(u.UserID); err == nil {
		cur.ToppedUp = now
		return s.Store.SaveSalatUser(cur)
	}
	return nil
}

func (s *Skill) create(ctx context.Context, u *store.SalatUser, w Want, tt *prayer.Times, place, l, locale, endpoint, token string) error {
	at := w.At.In(tt.Loc)
	tok, err := s.API.CreateReminder(ctx, endpoint, token, alexa.Reminder{
		At: at.Format("2006-01-02T15:04:05"), TimeZone: tt.Loc.String(), Locale: locale, Text: reminderText(l, w, place, tt.Loc),
	}, s.now())
	if err != nil {
		return err
	}
	return s.Store.AddReminder(u.UserID, store.SetReminder{Day: w.Day, Prayer: w.ID(), At: w.At, AlertToken: tok})
}

// reminderText is what Alexa says at the reminder (plain text, no SSML).
func reminderText(l string, w Want, place string, loc *time.Location) string {
	if w.Last {
		return reminderTextFor(l, w, place, loc) + t(l, "rem_text_last")
	}
	return reminderTextFor(l, w, place, loc)
}

func reminderTextFor(l string, w Want, place string, loc *time.Location) string {
	plain := func(p string) string { return prayerNames[l][p] }
	switch {
	case w.Prayer == "suhoor":
		imsak := w.Date.Imsak
		if !imsak.OK {
			imsak = w.Date.Fajr
		}
		return t(l, "rem_text_suhur", place, clock(l, imsak.At.In(loc)), clock(l, w.Date.Fajr.At.In(loc)))
	case w.Prayer == prayer.Maghrib && w.Ramadan:
		return t(l, "rem_text_iftar", place) // Iftar is the Maghrib reminder, relabelled: one reminder, never two
	case w.Prayer == prayer.Dhuhr && w.Date.Date.Weekday() == time.Friday:
		return t(l, "rem_text", plain("jumuah"), place)
	}
	return t(l, "rem_text", plain(w.Prayer), place)
}

// lostPermission turns reminders off when the user has taken the permission away.
func (s *Skill) lostPermission(u *store.SalatUser, err error) error {
	if cur, e := s.Store.SalatUser(u.UserID); e == nil {
		cur.Prayers = nil
		_ = s.Store.SaveSalatUser(cur)
	}
	if have, e := s.Store.Reminders(u.UserID); e == nil {
		for _, h := range have {
			_ = s.Store.RemoveReminder(u.UserID, h.Day, h.Prayer)
		}
	}
	return err
}

// forget deletes the user's reminders and everything kept about them.
func (s *Skill) forget(r *req) *alexa.ResponseEnvelope {
	endpoint, token := r.e.Context.System.APIEndpoint, r.e.Context.System.APIAccessToken
	if have, err := s.Store.Reminders(r.u.UserID); err == nil && token != "" {
		uc := *r.u
		s.background(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			for _, h := range have {
				if h.At.After(s.now()) {
					_ = s.API.DeleteReminder(ctx, endpoint, token, h.AlertToken)
				}
			}
			_ = s.Store.ForgetSalatUser(uc.UserID)
		})
	}
	if err := s.Store.ForgetSalatUser(r.u.UserID); err != nil {
		log.Printf("salat: forget: %v", err)
	}
	return s.say(r, t(r.l, "forgotten"))
}
