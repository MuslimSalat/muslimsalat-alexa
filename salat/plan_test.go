package salat

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
)

func window(t *testing.T, f *fakeTimes, from time.Time, days int) []prayer.Day {
	t.Helper()
	tt, err := f.Window(context.Background(), prayer.Key{Place: f.city}, from, from.Add(time.Duration(days)*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return tt.Days
}

// The clocks go forward in London on Sunday 28 March 2027: Fajr stays at 05:30 on the clock, so its instant moves
// an hour earlier in UTC, and every reminder still fires at the clock time.
func TestPlanAcrossSpringForward(t *testing.T) {
	f := newFakeTimes("Europe/London", "London")
	now := time.Date(2027, 3, 26, 12, 0, 0, 0, f.loc)
	want := Plan(window(t, f, now, 4), []string{prayer.Fajr}, now, 0)
	if len(want) < 4 {
		t.Fatalf("got %d reminders", len(want))
	}
	for _, w := range want {
		if l := w.At.In(f.loc); l.Hour() != 5 || l.Minute() != 30 {
			t.Errorf("%s: Fajr at %s on the clock", w.Day, l.Format("15:04"))
		}
	}
	if got := want[0].At.UTC().Format("2006-01-02 15:04"); got != "2027-03-27 05:30" {
		t.Errorf("before the change: %s UTC", got)
	}
	if got := want[1].At.UTC().Format("2006-01-02 15:04"); got != "2027-03-28 04:30" {
		t.Errorf("after the change: %s UTC", got)
	}
}

// Autumn in Sydney (clocks go back on 4 April 2027) and spring in New York (14 March 2027).
func TestPlanOtherZones(t *testing.T) {
	for _, c := range []struct {
		zone, day     string
		before, after string
	}{
		{"Australia/Sydney", "2027-04-03", "2027-04-03 08:00", "2027-04-04 09:00"}, // Isha 19:00 AEDT then AEST
		{"America/New_York", "2027-03-13", "2027-03-14 00:00", "2027-03-14 23:00"},
	} {
		f := newFakeTimes(c.zone, "X")
		start, _ := time.ParseInLocation("2006-01-02", c.day, f.loc)
		now := start.Add(10 * time.Hour)
		want := Plan(window(t, f, now, 3), []string{prayer.Isha}, now, 0)
		if len(want) < 2 {
			t.Fatalf("%s: %d reminders", c.zone, len(want))
		}
		got := []string{want[0].At.UTC().Format("2006-01-02 15:04"), want[1].At.UTC().Format("2006-01-02 15:04")}
		if got[0] != c.before || got[1] != c.after {
			t.Errorf("%s: %v, want %s and %s", c.zone, got, c.before, c.after)
		}
	}
}

// After Isha the next reminder is tomorrow's Fajr, by the place's own date (not the server's).
func TestPlanDayChange(t *testing.T) {
	f := newFakeTimes("Asia/Karachi", "Karachi")
	now := time.Date(2026, 12, 11, 19, 5, 0, 0, f.loc) // after Isha; still the 11th in Karachi but 14:05 UTC
	want := Plan(window(t, f, now, 2), AllPrayers, now, 0)
	if want[0].Prayer != prayer.Fajr || want[0].Day != "2026-12-12" {
		t.Fatalf("first reminder %s %s", want[0].Day, want[0].Prayer)
	}
	// late in the evening in Honolulu it is already tomorrow in UTC: the date is still Honolulu's
	f = newFakeTimes("Pacific/Honolulu", "Honolulu")
	now = time.Date(2026, 12, 11, 17, 0, 0, 0, f.loc) // 03:00 UTC on the 12th
	want = Plan(window(t, f, now, 2), AllPrayers, now, 0)
	if want[0].Prayer != prayer.Maghrib || want[0].Day != "2026-12-11" {
		t.Fatalf("Honolulu first reminder %s %s", want[0].Day, want[0].Prayer)
	}
}

func TestPlanSkipsPastAndSoon(t *testing.T) {
	f := newFakeTimes("Europe/London", "London")
	now := time.Date(2026, 12, 11, 15, 0, 30, 0, f.loc) // Asr is now: too late for a reminder
	want := Plan(window(t, f, now, 1), AllPrayers, now, 0)
	if want[0].Prayer != prayer.Maghrib {
		t.Fatalf("first is %s", want[0].Prayer)
	}
	for i := 1; i < len(want); i++ {
		if want[i].At.Before(want[i-1].At) {
			t.Fatal("not in time order")
		}
	}
}

func TestPlanRamadanSuhoor(t *testing.T) {
	f := newFakeTimes("Europe/London", "London")
	f.ramadan = [2]string{"2027-02-08", "2027-03-09"}
	now := time.Date(2027, 2, 6, 12, 0, 0, 0, f.loc)
	want := Plan(window(t, f, now, 4), AllPrayers, now, 0)
	var suhoor []Want
	for _, w := range want {
		if w.Prayer == "suhoor" {
			suhoor = append(suhoor, w)
		}
	}
	if len(suhoor) == 0 || suhoor[0].Day != "2027-02-08" {
		t.Fatalf("suhoor reminders %+v", suhoor)
	}
	if l := suhoor[0].At.In(f.loc).Format("15:04"); l != "04:50" { // 30 minutes before Imsak (05:20)
		t.Errorf("suhoor at %s", l)
	}
	if !suhoor[0].Ramadan {
		t.Error("not marked Ramadan")
	}
}

func TestPlanMaxAndLast(t *testing.T) {
	f := newFakeTimes("Europe/London", "London")
	now := time.Date(2026, 12, 11, 4, 0, 0, 0, f.loc)
	want := Plan(window(t, f, now, Horizon+1), AllPrayers, now, MaxReminders)
	if len(want) != 5*(Horizon+1) && len(want) != MaxReminders {
		t.Logf("%d reminders", len(want))
	}
	if len(want) > MaxReminders {
		t.Fatalf("%d reminders, more than %d", len(want), MaxReminders)
	}
	for i, w := range want {
		if w.Last != (i == len(want)-1) {
			t.Fatalf("reminder %d: Last=%v", i, w.Last)
		}
	}
	if !strings.HasSuffix(want[len(want)-1].ID(), "!") || strings.HasSuffix(want[0].ID(), "!") {
		t.Error("only the last reminder is recorded apart")
	}
}

func TestDiff(t *testing.T) {
	f := newFakeTimes("Europe/London", "London")
	now := time.Date(2026, 12, 11, 4, 0, 0, 0, f.loc)
	want := Plan(window(t, f, now, 1), []string{prayer.Fajr, prayer.Maghrib}, now, 0) // 11th and 12th: 4, the last is 12th Maghrib
	var have []store.SetReminder
	for _, w := range want {
		have = append(have, store.SetReminder{Day: w.Day, Prayer: w.ID(), At: w.At, AlertToken: "t-" + w.Day + w.ID()})
	}
	if c, r, e := Diff(want, have, now); len(c)+len(r)+len(e) != 0 {
		t.Fatalf("nothing should change: %d %d %d", len(c), len(r), len(e))
	}

	// a day later: yesterday's are past, the 12th's Maghrib is no longer the last, the 13th is added
	later := now.Add(24 * time.Hour)
	want2 := Plan(window(t, f, later, 1), []string{prayer.Fajr, prayer.Maghrib}, later, 0)
	create, remove, expired := Diff(want2, have, later)
	if len(expired) != 2 {
		t.Errorf("expired %d", len(expired))
	}
	if len(remove) != 1 || remove[0].Prayer != "maghrib!" {
		t.Errorf("remove %+v", remove)
	}
	if len(create) != 3 { // the 12th's Maghrib as an ordinary reminder, the 13th's Fajr and Maghrib (last)
		t.Errorf("create %d: %+v", len(create), create)
	}

	// the time changed (another place or Asr): replaced
	moved := []store.SetReminder{{Day: want[0].Day, Prayer: want[0].ID(), At: want[0].At.Add(10 * time.Minute), AlertToken: "x"}}
	c, r, _ := Diff(want[:1], moved, now)
	if len(c) != 1 || len(r) != 1 {
		t.Errorf("moved time: create %d remove %d", len(c), len(r))
	}
}

func TestReminderText(t *testing.T) {
	f := newFakeTimes("Europe/London", "London")
	f.ramadan = [2]string{"2027-02-08", "2027-03-09"}
	fri := f.day(time.Date(2026, 12, 11, 0, 0, 0, 0, f.loc), prayer.Key{}) // a Friday
	if got := reminderText("en", Want{Prayer: prayer.Dhuhr, Date: fri}, "London", f.loc); got != "It's time for Jumu'ah in London." {
		t.Errorf("Friday: %q", got)
	}
	ram := f.day(time.Date(2027, 2, 10, 0, 0, 0, 0, f.loc), prayer.Key{})
	if got := reminderText("en", Want{Prayer: prayer.Maghrib, Date: ram, Ramadan: true}, "London", f.loc); got != "It's time for iftar and Maghrib in London." {
		t.Errorf("iftar: %q", got)
	}
	if got := reminderText("en", Want{Prayer: "suhoor", Date: ram, Ramadan: true}, "London", f.loc); !strings.Contains(got, "5:20 AM") || !strings.Contains(got, "5:30 AM") {
		t.Errorf("suhoor: %q", got)
	}
	if got := reminderText("ar", Want{Prayer: prayer.Isha, Date: ram, Last: true}, "لندن", f.loc); !strings.HasPrefix(got, "حان موعد صلاة العشاء في لندن.") || !strings.Contains(got, "لتجديدها") {
		t.Errorf("Arabic last: %q", got)
	}
}
