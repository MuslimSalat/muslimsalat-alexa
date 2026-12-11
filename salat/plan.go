package salat

import (
	"sort"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
)

// How reminders stay right although prayer times move every day (README, "Reminders"):
//
// Alexa's Reminders API sets a reminder at a fixed time, or repeating at the same time each day. Prayer times move by
// up to two minutes a day and by an hour when the clocks change, so one repeating reminder per prayer would drift.
// Instead the skill sets one-off reminders at each prayer's exact time for the next Horizon days, from the timetable
// MuslimSalat serves for the place (the local mosque's, where there is one), and tops them up every time the user
// talks to the skill. Alexa lets a skill create reminders only in session (out of session it may only change or
// delete them: 401 NOT_IN_SESSION), so there is no silent daily top-up; instead the last reminder of the batch also
// says that the reminders end there and how to renew them.
// Each top-up compares what should be set with what is set: it adds missing days, replaces a reminder whose time
// changed (a new place, Asr or a corrected timetable) and deletes reminders that are no longer wanted.

// Horizon is how many days ahead reminders are set; MaxReminders keeps the total well under Alexa's limit per skill and user.
const (
	Horizon      = 14
	MaxReminders = 80
)

// AllPrayers is "remind me at prayer times": the five prayers, and in Ramadan the suhoor reminder (apps/SPEC.md section 3).
var AllPrayers = []string{prayer.Fajr, prayer.Dhuhr, prayer.Asr, prayer.Maghrib, prayer.Isha, "suhoor"}

// SuhoorLead is how long before Imsak the suhoor reminder comes (the SPEC's default).
const SuhoorLead = 30 * time.Minute

// Want is one reminder that should be set.
type Want struct {
	Day     string // local date at the place
	Prayer  string // fajr … isha, or suhoor
	At      time.Time
	Ramadan bool
	Last    bool // the last of the batch: its text says how to renew
	Date    prayer.Day
}

// ID is how a reminder is recorded: the last one of a batch is recorded apart ("isha!"), so a top-up that adds
// later days replaces it with an ordinary reminder.
func (w Want) ID() string {
	if w.Last {
		return w.Prayer + "!"
	}
	return w.Prayer
}

// Plan lists the reminders that should be set from now on: each chosen prayer on each day of the window, after now,
// in time order, at most max. The suhoor reminder is planned only on Ramadan days.
func Plan(days []prayer.Day, prayers []string, now time.Time, max int) []Want {
	on := map[string]bool{}
	for _, p := range prayers {
		on[p] = true
	}
	var out []Want
	for _, d := range days {
		ram := d.Hijri.IsRamadan()
		for _, p := range []string{prayer.Fajr, prayer.Dhuhr, prayer.Asr, prayer.Maghrib, prayer.Isha, "suhoor"} {
			if !on[p] {
				continue
			}
			var at time.Time
			if p == "suhoor" {
				if !ram {
					continue
				}
				end := d.Imsak
				if !end.OK {
					end = d.Fajr
				}
				if !end.OK {
					continue
				}
				at = end.At.Add(-SuhoorLead)
			} else {
				c := d.Get(p)
				if !c.OK {
					continue // no such time at the place that day (high latitudes)
				}
				at = c.At
			}
			if !at.After(now.Add(time.Minute)) {
				continue
			}
			out = append(out, Want{Day: d.Date.Format("2006-01-02"), Prayer: p, At: at.Truncate(time.Minute), Ramadan: ram, Date: d})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	if len(out) > 0 {
		out[len(out)-1].Last = true
	}
	return out
}

// Diff compares what should be set with what is set. Reminders already in the past are dropped from the records
// without calling Alexa (Alexa has already fired them).
func Diff(want []Want, have []store.SetReminder, now time.Time) (create []Want, remove, expired []store.SetReminder) {
	wanted := map[string]time.Time{}
	for _, w := range want {
		wanted[w.Day+"|"+w.ID()] = w.At
	}
	kept := map[string]bool{}
	for _, h := range have {
		k := h.Day + "|" + h.Prayer
		if !h.At.After(now) {
			expired = append(expired, h)
			continue
		}
		if at, ok := wanted[k]; ok && at.Equal(h.At) {
			kept[k] = true
			continue
		}
		remove = append(remove, h)
	}
	for _, w := range want {
		if !kept[w.Day+"|"+w.ID()] {
			create = append(create, w)
		}
	}
	return create, remove, expired
}

// NeedsTopUp says whether a user's reminders should be planned again when they talk to the skill: more than
// 12 hours since the last time.
func NeedsTopUp(u *store.SalatUser, now time.Time) bool {
	return len(u.Prayers) > 0 && now.Sub(u.ToppedUp) > 12*time.Hour
}
