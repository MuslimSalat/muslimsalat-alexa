package salat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
)

func contains(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			t.Errorf("%q\n  does not contain %q", got, p)
		}
	}
}

var london = time.Date(2026, 12, 11, 13, 0, 0, 0, mustZone("Europe/London")) // a Friday

func mustZone(z string) *time.Location {
	l, err := time.LoadLocation(z)
	if err != nil {
		panic(err)
	}
	return l
}

func TestNoPlaceAsksAndRemembersTheQuestion(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	r := h.ask("en-GB", "PrayerTimeIntent", map[string]slotv{"prayer": {"magrib", "maghrib"}})
	contains(t, speech(r), "Which city are you in?")
	if r.Response.Card == nil || r.Response.Card.Type != "AskForPermissionsConsent" {
		t.Error("no address permission card")
	}
	if r.Response.ShouldEndSession == nil || *r.Response.ShouldEndSession {
		t.Error("the session must stay open for the answer")
	}
	pending, _ := r.SessionAttributes["pending"].(string)
	if !strings.HasPrefix(pending, "PrayerTimeIntent|maghrib") {
		t.Fatalf("pending %q", pending)
	}
	// the user answers with the city: it is saved and the question answered
	e := h.request("IntentRequest", "en-GB", "SetCityIntent", map[string]slotv{"city": {"London", ""}})
	e.Session.Attributes = map[string]any{"pending": pending}
	r = h.skill.Handle(context.Background(), e)
	contains(t, speech(r), "Got it: London.", "Maghrib in London is at 5:30 PM, in 4 hours and 30 minutes.", "Times from Regent's Park Mosque")
	u, _ := h.st.SalatUser("user-1")
	if u.Place != "London" || u.PlaceSource != "spoken" {
		t.Errorf("saved %+v", u)
	}
}

// The API is never asked for a method, and for an Asr only once the user chose one (apps/SPEC.md section 2).
func TestOnlyChosenAsrIsSent(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	h.setCity("London")
	h.ask("en-GB", "TodayTimesIntent", nil)
	h.ask("en-GB", "AsrIntent", map[string]slotv{"asr": {"hanafi", "hanafi"}})
	r := h.ask("en-GB", "PrayerTimeIntent", map[string]slotv{"prayer": {"asr", "asr"}})
	contains(t, speech(r), "Asr in London is at 3:45 PM")
	h.ask("en-GB", "LocalMosqueIntent", nil)
	h.ask("en-GB", "TodayTimesIntent", nil)
	keys := h.times.keys
	want := []string{"", "hanafi", ""}
	got := []string{keys[0].Asr, keys[len(keys)-2].Asr, keys[len(keys)-1].Asr}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("call %d sent asr %q, want %q (all: %+v)", i, got[i], want[i], keys)
		}
	}
	for _, k := range keys {
		if k.Method != "" {
			t.Fatalf("a method was sent: %+v", k)
		}
	}
}

func TestAnswers(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	h.setCity("London")
	cases := []struct {
		intent string
		slots  map[string]slotv
		want   []string
	}{
		{"NextPrayerIntent", nil, []string{"The next prayer in London is Asr at 3:00 PM, in 2 hours.", "Times from Regent's Park Mosque (London Central Mosque)."}},
		{"PrayerTimeIntent", map[string]slotv{"prayer": {"fajr", "fajr"}}, []string{"Fajr in London was at 5:30 AM today. Tomorrow it's at 5:30 AM."}},
		{"PrayerTimeIntent", map[string]slotv{"prayer": {"dhuhr", "dhuhr"}}, []string{`<sub alias="Jummah">Jumu'ah</sub> in London was at 12:15 PM today`}},
		{"PrayerTimeIntent", map[string]slotv{"prayer": {"isha", "isha"}, "date": {"2026-12-14", ""}}, []string{"On Monday, December 14, Isha in London is at 7:00 PM."}},
		{"TodayTimesIntent", nil, []string{"Prayer times in London today: Fajr 5:30 AM, sunrise 7:00 AM", "Maghrib 5:30 PM and Isha 7:00 PM."}},
		{"QiblaIntent", nil, []string{"From London, the Qibla is 119 degrees from true north, roughly east-southeast. The Kaaba is about 4,790 kilometres away."}},
		{"HijriDateIntent", nil, []string{"Today in London is 2 Rajab 1448 AH."}},
		{"IftarIntent", nil, []string{"Ramadan 1448 is expected to begin on Monday, February 8", "59 days from now", "suhoor ends at Fajr, 5:30 AM, and iftar is at 5:30 PM"}},
		{"WhereIntent", nil, []string{"Your city is London."}},
		{"AMAZON.HelpIntent", nil, []string{"You can ask: when is Maghrib"}},
		{"AMAZON.FallbackIntent", nil, []string{"Sorry, I didn't get that."}},
		{"AMAZON.StopIntent", nil, []string{"As-salamu alaykum."}},
	}
	for _, c := range cases {
		r := h.ask("en-GB", c.intent, c.slots)
		contains(t, speech(r), c.want...)
	}
	// miles in the US
	r := h.ask("en-US", "QiblaIntent", nil)
	contains(t, speech(r), "2,980 miles")
	// a city named in the question is used for that answer, and not saved
	r = h.ask("en-GB", "NextPrayerIntent", map[string]slotv{"city": {"Leeds", ""}})
	if k := h.times.keys[len(h.times.keys)-1]; k.Place != "Leeds" {
		t.Errorf("asked for %+v", k)
	}
	if u, _ := h.st.SalatUser("user-1"); u.Place != "London" {
		t.Errorf("the one-off city was saved: %q", u.Place)
	}
}

func TestRamadan(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", time.Date(2027, 2, 10, 18, 0, 0, 0, mustZone("Europe/London")))
	h.times.ramadan = [2]string{"2027-02-08", "2027-03-09"}
	h.setCity("London")
	contains(t, speech(h.ask("en-GB", "SuhoorIntent", nil)), "suhoor ends at Fajr, 5:30 AM tomorrow. Imsak, the precautionary time to stop eating, is 5:20 AM.")
	contains(t, speech(h.ask("en-GB", "IftarIntent", nil)), "iftar is at Maghrib, 5:30 PM tomorrow.")
	contains(t, speech(h.ask("en-GB", "RamadanIntent", nil)), "Today is day 3 of Ramadan in London.", "Iftar was at 5:30 PM today; tomorrow it's at 5:30 PM.")
}

func TestArabic(t *testing.T) {
	h := newHarness(t, "Asia/Riyadh", "الرياض", time.Date(2026, 12, 12, 13, 0, 0, 0, mustZone("Asia/Riyadh")))
	h.times.method = "Umm Al-Qura University, Makkah"
	h.setCity("الرياض")
	contains(t, speech(h.ask("ar-SA", "PrayerTimeIntent", map[string]slotv{"prayer": {"المغرب", "maghrib"}})),
		"المغرب في الرياض الساعة 5:30 مساءً، بعد 4 ساعات و30 دقيقة.", "المواقيت حسب Umm Al-Qura University, Makkah.")
	contains(t, speech(h.ask("ar-SA", "NextPrayerIntent", nil)), "الصلاة القادمة في الرياض هي العصر الساعة 3:00 مساءً، بعد ساعتين.")
	contains(t, speech(h.ask("ar-SA", "HijriDateIntent", nil)), "2 رجب 1448 هـ")
}

func TestDeviceAddress(t *testing.T) {
	h := newHarness(t, "America/New_York", "Brooklyn", london)
	h.api.address = &alexa.Address{City: "Brooklyn", StateOrRegion: "NY", CountryCode: "US", PostalCode: "11201"}
	r := h.ask("en-US", "NextPrayerIntent", nil, "address")
	contains(t, speech(r), "The next prayer in Brooklyn")
	if k := h.times.keys[0]; k.Place != "Brooklyn, NY, US" {
		t.Errorf("place sent %q: only the city, region and country", k.Place)
	}
	// the user takes the permission away: the place from the address is forgotten
	body, _ := json.Marshal(map[string]any{"acceptedPermissions": []any{}})
	e := h.request("AlexaSkillEvent.SkillPermissionChanged", "en-US", "", nil)
	e.Request.Body = body
	h.skill.Handle(context.Background(), e)
	if u, _ := h.st.SalatUser("user-1"); u.Place != "" {
		t.Errorf("place kept: %q", u.Place)
	}
}

func TestRemindersNeedPermission(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	h.setCity("London")
	r := h.ask("en-GB", "RemindersOnIntent", nil)
	if len(r.Response.Directives) != 1 {
		t.Fatalf("no permission request: %+v", r.Response)
	}
	d, _ := json.Marshal(r.Response.Directives[0])
	contains(t, string(d), `"type":"Connections.SendRequest"`, `"name":"AskFor"`, alexa.ScopeReminders, `"token":"reminders|fajr,dhuhr,asr,maghrib,isha,suhoor"`)
	if r.Response.Reprompt != nil {
		t.Error("no reprompt with a permission request")
	}
	if len(h.api.active()) != 0 {
		t.Fatal("reminders set without permission")
	}

	// the user says yes
	e := h.request("Connections.Response", "en-GB", "", nil, "reminders")
	e.Request.Name = "AskFor"
	e.Request.Token = "reminders|fajr,dhuhr,asr,maghrib,isha,suhoor"
	e.Request.Payload = json.RawMessage(`{"status":"ACCEPTED","permissionScope":"alexa::alerts:reminders:skill:readwrite"}`)
	r = h.skill.Handle(context.Background(), e)
	contains(t, speech(r), "Done. I'll remind you at every prayer in London. The next one is Asr at 3:00 PM.", "two weeks ahead", "can't play the adhan")
	got := h.api.active()
	if len(got) != 3+5*Horizon { // today's Asr, Maghrib and Isha, then five a day
		t.Fatalf("%d reminders set, want %d", len(got), 3+5*Horizon)
	}
	var sawFirst bool
	for _, rem := range got {
		if rem.TimeZone != "Europe/London" || rem.Locale != "en-GB" {
			t.Fatalf("reminder %+v", rem)
		}
		if rem.At == "2026-12-11T15:00:00" {
			sawFirst = true
			if rem.Text != "It's time for Asr in London." {
				t.Errorf("text %q", rem.Text)
			}
		}
		if strings.Contains(rem.At, "T05:30:00") && strings.HasPrefix(rem.Text, "It's time for Fajr") == false {
			t.Errorf("Fajr text %q", rem.Text)
		}
	}
	if !sawFirst {
		t.Error("no reminder at today's Asr")
	}

	// the user says no
	e.Request.Payload = json.RawMessage(`{"status":"DENIED"}`)
	contains(t, speech(h.skill.Handle(context.Background(), e)), "Okay, no reminders.")
}

func TestRemindersTopUpAndOff(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	h.setCity("London")
	contains(t, speech(h.ask("en-GB", "RemindersOnIntent", map[string]slotv{"prayer": {"fajr", "fajr"}}, "reminders")), "I'll remind you at Fajr in London. The next one is Fajr at 5:30 AM.")
	if n := len(h.api.active()); n != Horizon+1 && n != Horizon {
		t.Fatalf("%d Fajr reminders", n)
	}
	firstBatch := len(h.api.active())

	// two days later the user asks something: the reminders are topped up without being asked
	h.now = h.now.Add(48 * time.Hour)
	h.ask("en-GB", "NextPrayerIntent", nil, "reminders")
	recorded, _ := h.st.Reminders("user-1")
	future := 0
	for _, r := range recorded {
		if r.At.After(h.now) {
			future++
		}
	}
	if future < firstBatch-1 {
		t.Errorf("after the top-up only %d future reminders", future)
	}
	var lasts int
	for _, r := range recorded {
		if strings.HasSuffix(r.Prayer, "!") {
			lasts++
		}
	}
	if lasts != 1 {
		t.Errorf("%d reminders marked last", lasts)
	}

	// adding Maghrib keeps Fajr
	contains(t, speech(h.ask("en-GB", "RemindersOnIntent", map[string]slotv{"prayer": {"maghrib", "maghrib"}}, "reminders")), "Fajr and Maghrib")
	contains(t, speech(h.ask("en-GB", "RemindersStatusIntent", nil, "reminders")), "Reminders are on for Fajr and Maghrib in London.")

	// moving to another city replaces the reminders (other times)
	before := len(h.api.deleted)
	h.ask("en-GB", "SetCityIntent", map[string]slotv{"city": {"Leeds", ""}}, "reminders")
	if len(h.api.deleted) == before {
		// the fake gives every city the same clock times, so nothing needs replacing; check the timetable was asked for Leeds
		if k := h.times.keys[len(h.times.keys)-1]; k.Place != "Leeds" {
			t.Errorf("replanned for %+v", k)
		}
	}

	// off deletes every future reminder
	contains(t, speech(h.ask("en-GB", "RemindersOffIntent", nil, "reminders")), "Prayer reminders are off.")
	for _, r := range h.api.active() {
		if r.At > h.now.In(h.times.loc).Format("2006-01-02T15:04:05") {
			t.Fatalf("future reminder left: %+v", r)
		}
	}
	if left, _ := h.st.Reminders("user-1"); len(left) != 0 {
		t.Errorf("%d reminders still recorded", len(left))
	}
}

func TestRemindersRefused(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	h.setCity("London")
	h.api.refuse = true // the permission was granted in the request but Alexa refuses (taken away meanwhile)
	r := h.ask("en-GB", "RemindersOnIntent", nil, "reminders")
	contains(t, speech(r), "Okay, no reminders.")
	if u, _ := h.st.SalatUser("user-1"); len(u.Prayers) != 0 {
		t.Errorf("reminders left on: %v", u.Prayers)
	}
}

func TestSkillDisabledForgetsEverything(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	h.setCity("London")
	h.ask("en-GB", "RemindersOnIntent", nil, "reminders")
	h.skill.Handle(context.Background(), h.request("AlexaSkillEvent.SkillDisabled", "en-GB", "", nil))
	u, _ := h.st.SalatUser("user-1")
	rem, _ := h.st.Reminders("user-1")
	if u.Place != "" || len(u.Prayers) != 0 || len(rem) != 0 {
		t.Errorf("kept after disable: %+v, %d reminders", u, len(rem))
	}
}

func TestAdhan(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	contains(t, speech(h.ask("en-GB", "PlayAdhanIntent", nil)), `<audio src="https://alexa.muslimsalat.com/audio/adhan.mp3"/>`)
	contains(t, speech(h.ask("en-GB", "PlayAdhanIntent", map[string]slotv{"prayer": {"fajr", "fajr"}})), "/audio/adhan-fajr.mp3")
}

func TestPlaceNotFound(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	h.times.notFound["atlantis"] = true
	r := h.ask("en-GB", "SetCityIntent", map[string]slotv{"city": {"Atlantis", ""}})
	contains(t, speech(r), "I couldn't find Atlantis.")
	if u, _ := h.st.SalatUser("user-1"); u.Place != "" {
		t.Error("an unknown place was saved")
	}
}

func TestLaunch(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	r := h.skill.Handle(context.Background(), h.request("LaunchRequest", "en-GB", "", nil))
	contains(t, speech(r), "welcome to MuslimSalat", "Which city are you in?")
	h.setCity("London")
	r = h.skill.Handle(context.Background(), h.request("LaunchRequest", "en-GB", "", nil))
	contains(t, speech(r), "As-salamu alaykum. The next prayer in London is Asr at 3:00 PM", "What would you like?")
	if r.Response.Reprompt == nil {
		t.Error("launch keeps the session open")
	}
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{30 * time.Second: "less than a minute", 61 * time.Minute: "1 hour and 1 minute", 2 * time.Hour: "2 hours"} {
		if got := duration("en", d); got != want {
			t.Errorf("%s: %q", d, got)
		}
	}
	for d, want := range map[time.Duration]string{time.Hour: "ساعة", 2 * time.Hour: "ساعتين", 5*time.Hour + 2*time.Minute: "5 ساعات ودقيقتين", 11 * time.Minute: "11 دقيقة"} {
		if got := duration("ar", d); got != want {
			t.Errorf("%s: %q", d, got)
		}
	}
	_ = prayer.Fajr
}

func TestForgetMe(t *testing.T) {
	h := newHarness(t, "Europe/London", "London", london)
	h.setCity("London")
	h.ask("en-GB", "RemindersOnIntent", nil, "reminders")
	contains(t, speech(h.ask("en-GB", "ForgetIntent", nil, "reminders")), "Nothing about you is kept.")
	u, _ := h.st.SalatUser("user-1")
	rem, _ := h.st.Reminders("user-1")
	if u.Place != "" || len(rem) != 0 || len(h.api.active()) != 0 {
		t.Errorf("kept: %+v, %d records, %d reminders at Alexa", u, len(rem), len(h.api.active()))
	}
}
