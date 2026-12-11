//go:build live

package main

// go test -tags live -run Live -v .   (the skills against the real MuslimSalat and Global Quran APIs and ffmpeg)

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/clips"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
	gq "github.com/MuslimSalat/muslimsalat-alexa/internal/quran"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
	quranskill "github.com/MuslimSalat/muslimsalat-alexa/quran"
	"github.com/MuslimSalat/muslimsalat-alexa/salat"
)

func liveEnv(t *testing.T, locale, intent string, slots map[string][2]string) *alexa.Envelope {
	s := map[string]any{}
	for k, v := range slots {
		slot := map[string]any{"name": k, "value": v[0]}
		if v[1] != "" {
			slot["resolutions"] = map[string]any{"resolutionsPerAuthority": []any{map[string]any{"status": map[string]string{"code": "ER_SUCCESS_MATCH"},
				"values": []any{map[string]any{"value": map[string]string{"name": v[0], "id": v[1]}}}}}}
		}
		s[k] = slot
	}
	b, _ := json.Marshal(map[string]any{"context": map[string]any{"System": map[string]any{"user": map[string]any{"userId": "live"},
		"device": map[string]any{"supportedInterfaces": map[string]any{"AudioPlayer": map[string]any{}}}}},
		"request": map[string]any{"type": "IntentRequest", "locale": locale, "intent": map[string]any{"name": intent, "slots": s}}})
	var e alexa.Envelope
	_ = json.Unmarshal(b, &e)
	return &e
}

func TestLive(t *testing.T) {
	st, _ := store.Open("")
	defer st.Close()
	times := prayer.NewService(prayer.NewClient("https://muslimsalat.com", os.Getenv("MUSLIMSALAT_API_KEY"), "muslimsalat-alexa-test"), st, nil)
	sk := &salat.Skill{Times: times, Store: st, API: &alexa.API{}, BaseURL: "https://alexa.muslimsalat.com"}
	ctx := context.Background()
	for _, c := range []struct {
		locale, intent string
		slots          map[string][2]string
	}{
		{"en-GB", "TodayTimesIntent", map[string][2]string{"city": {"London", ""}}},
		{"en-US", "PrayerTimeIntent", map[string][2]string{"city": {"Brooklyn, NY", ""}, "prayer": {"maghrib", "maghrib"}}},
		{"en-GB", "QiblaIntent", map[string][2]string{"city": {"Manchester", ""}}},
		{"en-GB", "IftarIntent", map[string][2]string{"city": {"Birmingham", ""}}},
		{"ar-SA", "NextPrayerIntent", map[string][2]string{"city": {"الرياض", ""}}},
		{"ar-SA", "HijriDateIntent", map[string][2]string{"city": {"القاهرة", ""}}},
	} {
		r := sk.Handle(ctx, liveEnv(t, c.locale, c.intent, c.slots))
		t.Logf("%s %s: %s", c.locale, c.intent, alexa.PlainText(r.Response.OutputSpeech.SSML))
	}
	dir := t.TempDir()
	q := &quranskill.Skill{Quran: gq.NewClient("https://api.globalquran.com", os.Getenv("GLOBALQURAN_API_KEY"), "muslimsalat-alexa-test"), Store: st,
		Clips: &clips.Maker{Dir: dir, BaseURL: "https://alexa.muslimsalat.com", Allowed: gq.AudioBase}}
	for _, c := range []struct {
		intent string
		slots  map[string][2]string
	}{
		{"PlaySurahIntent", map[string][2]string{"surah": {"mulk", "67"}}},
		{"PlaySurahIntent", map[string][2]string{"surah": {"yasin", "36"}, "reciter": {"sudais", "ar.abdurrahmaansudais"}}},
		{"PlayAyahIntent", map[string][2]string{"surah": {"kahf", "18"}, "ayah": {"10", ""}, "reciter": {"shuraim", "ar.saoodshuraym"}}},
		{"TranslateIntent", map[string][2]string{"passage": {"ayat al kursi", "2:255"}}},
	} {
		r := q.Handle(ctx, liveEnv(t, "en-GB", c.intent, c.slots))
		b, _ := json.Marshal(r.Response.Directives)
		sp := ""
		if r.Response.OutputSpeech != nil {
			sp = r.Response.OutputSpeech.SSML
		}
		t.Logf("%s: %s %s", c.intent, sp, b)
		if strings.Contains(sp, "can't reach") {
			t.Error("API failed")
		}
	}
	time.Sleep(5 * time.Second)
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		t.Logf("clip made: %s", f.Name())
	}
}
