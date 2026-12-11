package quranskill

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	gq "github.com/MuslimSalat/muslimsalat-alexa/internal/quran"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
)

type fakeQuran struct{}

func (fakeQuran) Reciters(ctx context.Context) ([]gq.Reciter, error) {
	return []gq.Reciter{
		{ID: "ar.alafasy", Name: "Alafasy", Media: []gq.Media{{Mode: "surahbysurah", Type: "mp3", Kbs: 128, Path: "ar.alafasy/mp3/128kbs/surah/"}, {Mode: "versebyverse", Type: "mp3", Kbs: 128, Path: "ar.alafasy/mp3/128kbs/"}}},
		{ID: "ar.abdurrahmaansudais", Name: "Sudais", Media: []gq.Media{{Mode: "versebyverse", Type: "mp3", Kbs: 64, Path: "ar.abdurrahmaansudais/mp3/64kbs/"}}},
		{ID: "ar.saoodshuraym", Name: "Shuraym", Media: []gq.Media{{Mode: "surahbysurah", Type: "mp3", Kbs: 128, Path: "ar.saoodshuraym/mp3/128kbs/surah/"}}},
	}, nil
}

func (fakeQuran) Passage(ctx context.Context, r gq.Ref, editions []string) ([]gq.Ayah, error) {
	return []gq.Ayah{{Surah: r.Surah, Number: r.From, Text: map[string]string{editions[0]: "Allah - there is no deity except Him, the Ever-Living."}}}, nil
}

type fakeClips struct{ asked []string }

func (f *fakeClips) Clip(ctx context.Context, src string, wait time.Duration) (string, bool) {
	f.asked = append(f.asked, src)
	return "https://alexa.muslimsalat.com/clip/abc.mp3", true
}

type harness struct {
	t     *testing.T
	skill *Skill
	st    *store.Store
	clips *fakeClips
}

func newHarness(t *testing.T) *harness {
	st, err := store.Open("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c := &fakeClips{}
	return &harness{t: t, st: st, clips: c, skill: &Skill{Quran: fakeQuran{}, Store: st, Clips: c, BaseURL: "https://alexa.muslimsalat.com",
		Now: func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) }}}
}

type slotv struct{ value, id string }

type opts struct {
	token    string
	offset   int64
	activity string
	noAudio  bool
}

func (h *harness) request(typ, locale, intent string, slots map[string]slotv, o opts) *alexa.Envelope {
	req := map[string]any{"type": typ, "requestId": "r", "timestamp": "2026-12-11T12:00:00Z", "locale": locale}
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
	if strings.HasPrefix(typ, "AudioPlayer.") {
		req["token"] = o.token
		req["offsetInMilliseconds"] = o.offset
	}
	ifaces := map[string]any{"AudioPlayer": map[string]any{}}
	if o.noAudio {
		ifaces = map[string]any{}
	}
	ctx := map[string]any{"System": map[string]any{"user": map[string]any{"userId": "user-1"}, "device": map[string]any{"deviceId": "d", "supportedInterfaces": ifaces}}}
	if o.activity != "" {
		ctx["AudioPlayer"] = map[string]any{"token": o.token, "offsetInMilliseconds": o.offset, "playerActivity": o.activity}
	}
	env := map[string]any{"version": "1.0", "context": ctx, "request": req}
	b, _ := json.Marshal(env)
	var e alexa.Envelope
	if err := json.Unmarshal(b, &e); err != nil {
		h.t.Fatal(err)
	}
	return &e
}

func (h *harness) do(typ, intent string, slots map[string]slotv, o opts) *alexa.ResponseEnvelope {
	return h.skill.Handle(context.Background(), h.request(typ, "en-GB", intent, slots, o))
}

type playDirective struct {
	Type         string `json:"type"`
	PlayBehavior string `json:"playBehavior"`
	AudioItem    struct {
		Stream struct {
			URL                   string `json:"url"`
			Token                 string `json:"token"`
			ExpectedPreviousToken string `json:"expectedPreviousToken"`
			OffsetInMilliseconds  int64  `json:"offsetInMilliseconds"`
		} `json:"stream"`
	} `json:"audioItem"`
}

func play(t *testing.T, r *alexa.ResponseEnvelope) playDirective {
	t.Helper()
	if len(r.Response.Directives) != 1 {
		t.Fatalf("directives: %+v", r.Response.Directives)
	}
	b, _ := json.Marshal(r.Response.Directives[0])
	var d playDirective
	_ = json.Unmarshal(b, &d)
	return d
}

func speech(r *alexa.ResponseEnvelope) string {
	if r.Response.OutputSpeech == nil {
		return ""
	}
	return r.Response.OutputSpeech.SSML
}

func TestPlaySurah(t *testing.T) {
	h := newHarness(t)
	r := h.do("IntentRequest", "PlaySurahIntent", map[string]slotv{"surah": {"mulk", "67"}}, opts{})
	d := play(t, r)
	if d.PlayBehavior != "REPLACE_ALL" || d.AudioItem.Stream.URL != "https://audio.globalquran.com/ar.alafasy/mp3/128kbs/surah/67.mp3" || d.AudioItem.Stream.Token != "gq1|ar.alafasy|67|0" {
		t.Fatalf("play %+v", d)
	}
	if !strings.Contains(speech(r), "Surah Al-Mulk, recited by Mishary Rashid Alafasy.") {
		t.Errorf("speech %q", speech(r))
	}
	if r.Response.ShouldEndSession == nil || !*r.Response.ShouldEndSession {
		t.Error("a Play answer ends the session")
	}
	if u, _ := h.st.QuranUser("user-1"); u.Token != "gq1|ar.alafasy|67|0" {
		t.Errorf("position not saved: %+v", u)
	}

	// by number, with a reciter that has only ayah recordings: it plays ayah by ayah from the first
	r = h.do("IntentRequest", "PlaySurahIntent", map[string]slotv{"number": {"36", ""}, "reciter": {"sudais", "ar.abdurrahmaansudais"}}, opts{})
	d = play(t, r)
	if d.AudioItem.Stream.Token != "gq1|ar.abdurrahmaansudais|36|1" || d.AudioItem.Stream.URL != "https://audio.globalquran.com/ar.abdurrahmaansudais/mp3/64kbs/3706.mp3" {
		t.Fatalf("ayah by ayah %+v", d.AudioItem.Stream)
	}
	if u, _ := h.st.QuranUser("user-1"); u.Reciter != "ar.abdurrahmaansudais" {
		t.Error("the reciter named in the request is kept")
	}
}

func TestPlayFromAyah(t *testing.T) {
	h := newHarness(t)
	d := play(t, h.do("IntentRequest", "PlayAyahIntent", map[string]slotv{"surah": {"kahf", "18"}, "ayah": {"10", ""}}, opts{}))
	if d.AudioItem.Stream.Token != "gq1|ar.alafasy|18|10" {
		t.Fatalf("token %s", d.AudioItem.Stream.Token)
	}
	// a reciter with whole surahs only starts at the beginning, and says so
	h.do("IntentRequest", "ChooseReciterIntent", map[string]slotv{"reciter": {"shuraim", "ar.saoodshuraym"}}, opts{})
	r := h.do("IntentRequest", "PlayPassageIntent", map[string]slotv{"passage": {"ayat al kursi", "2:255"}}, opts{})
	if play(t, r).AudioItem.Stream.Token != "gq1|ar.saoodshuraym|2|0" || !strings.Contains(speech(r), "recites whole surahs only") {
		t.Fatalf("fallback %+v %q", play(t, r).AudioItem.Stream, speech(r))
	}
	// a verse that does not exist
	r = h.do("IntentRequest", "PlayAyahIntent", map[string]slotv{"surah": {"ikhlas", "112"}, "ayah": {"9", ""}}, opts{})
	if !strings.Contains(speech(r), "Surah Al-Ikhlas has 4 verses.") {
		t.Errorf("%q", speech(r))
	}
}

func TestQueueAndResume(t *testing.T) {
	h := newHarness(t)
	// nearly finished with the last ayah of Al-Fatihah: the next is Al-Baqarah 1, queued after it
	r := h.do("AudioPlayer.PlaybackNearlyFinished", "", nil, opts{token: "gq1|ar.alafasy|1|7"})
	d := play(t, r)
	if d.PlayBehavior != "ENQUEUE" || d.AudioItem.Stream.Token != "gq1|ar.alafasy|2|1" || d.AudioItem.Stream.ExpectedPreviousToken != "gq1|ar.alafasy|1|7" {
		t.Fatalf("enqueue %+v", d)
	}
	if r.Response.OutputSpeech != nil || r.Response.Card != nil {
		t.Error("an AudioPlayer event answer has no speech")
	}
	// a whole surah goes on to the next surah; An-Nas is the end
	if d := play(t, h.do("AudioPlayer.PlaybackNearlyFinished", "", nil, opts{token: "gq1|ar.alafasy|67|0"})); d.AudioItem.Stream.Token != "gq1|ar.alafasy|68|0" {
		t.Errorf("next surah %s", d.AudioItem.Stream.Token)
	}
	if r := h.do("AudioPlayer.PlaybackNearlyFinished", "", nil, opts{token: "gq1|ar.alafasy|114|0"}); len(r.Response.Directives) != 0 {
		t.Error("nothing after An-Nas")
	}

	// loop on: the same surah again
	h.do("IntentRequest", "AMAZON.LoopOnIntent", nil, opts{})
	if d := play(t, h.do("AudioPlayer.PlaybackNearlyFinished", "", nil, opts{token: "gq1|ar.alafasy|67|0"})); d.AudioItem.Stream.Token != "gq1|ar.alafasy|67|0" {
		t.Errorf("loop %s", d.AudioItem.Stream.Token)
	}
	if d := play(t, h.do("AudioPlayer.PlaybackNearlyFinished", "", nil, opts{token: "gq1|ar.alafasy|112|4"})); d.AudioItem.Stream.Token != "gq1|ar.alafasy|112|1" {
		t.Errorf("loop ayahs %s", d.AudioItem.Stream.Token)
	}
	h.do("IntentRequest", "AMAZON.LoopOffIntent", nil, opts{})

	// stopped part way: "continue" days later picks up at the same point
	h.do("AudioPlayer.PlaybackStopped", "", nil, opts{token: "gq1|ar.alafasy|18|0", offset: 754000})
	d = play(t, h.do("IntentRequest", "ContinueIntent", nil, opts{}))
	if d.AudioItem.Stream.Token != "gq1|ar.alafasy|18|0" || d.AudioItem.Stream.OffsetInMilliseconds != 754000 {
		t.Fatalf("resume %+v", d.AudioItem.Stream)
	}
	// launch offers to continue
	if s := speech(h.do("LaunchRequest", "", nil, opts{})); !strings.Contains(s, "Last time you were listening to Surah Al-Kahf") {
		t.Errorf("launch %q", s)
	}
}

func TestPlaybackIntents(t *testing.T) {
	h := newHarness(t)
	playing := opts{token: "gq1|ar.alafasy|36|5", offset: 3000, activity: "PLAYING"}
	r := h.do("IntentRequest", "AMAZON.PauseIntent", nil, playing)
	b, _ := json.Marshal(r.Response.Directives)
	if !strings.Contains(string(b), "AudioPlayer.Stop") || r.Response.OutputSpeech != nil {
		t.Errorf("pause %s", b)
	}
	if d := play(t, h.do("IntentRequest", "AMAZON.ResumeIntent", nil, opts{token: "gq1|ar.alafasy|36|5", offset: 3000, activity: "STOPPED"})); d.AudioItem.Stream.OffsetInMilliseconds != 3000 {
		t.Errorf("resume offset %d", d.AudioItem.Stream.OffsetInMilliseconds)
	}
	if d := play(t, h.do("IntentRequest", "AMAZON.NextIntent", nil, playing)); d.AudioItem.Stream.Token != "gq1|ar.alafasy|36|6" {
		t.Errorf("next %s", d.AudioItem.Stream.Token)
	}
	if d := play(t, h.do("IntentRequest", "AMAZON.PreviousIntent", nil, playing)); d.AudioItem.Stream.Token != "gq1|ar.alafasy|36|4" {
		t.Errorf("previous %s", d.AudioItem.Stream.Token)
	}
	if d := play(t, h.do("IntentRequest", "AMAZON.StartOverIntent", nil, playing)); d.AudioItem.Stream.Token != "gq1|ar.alafasy|36|1" || d.AudioItem.Stream.OffsetInMilliseconds != 0 {
		t.Errorf("start over %+v", d.AudioItem.Stream)
	}
	if s := speech(h.do("IntentRequest", "AMAZON.ShuffleOnIntent", nil, playing)); !strings.Contains(s, "Shuffle isn't available") {
		t.Errorf("shuffle %q", s)
	}
	if s := speech(h.do("IntentRequest", "WhatIsPlayingIntent", nil, playing)); !strings.Contains(s, "Surah Ya-Sin 36:5, recited by Mishary Rashid Alafasy") {
		t.Errorf("what is playing %q", s)
	}
	// buttons on a remote: no speech
	for _, typ := range []string{"PlaybackController.NextCommandIssued", "PlaybackController.PreviousCommandIssued", "PlaybackController.PlayCommandIssued", "PlaybackController.PauseCommandIssued"} {
		r := h.do(typ, "", nil, playing)
		if r.Response.OutputSpeech != nil || r.Response.Reprompt != nil || r.Response.ShouldEndSession != nil {
			t.Errorf("%s answered with speech or session flags", typ)
		}
		if len(r.Response.Directives) != 1 {
			t.Errorf("%s: no directive", typ)
		}
	}
	// nothing to continue yet
	h2 := newHarness(t)
	if s := speech(h2.do("IntentRequest", "ContinueIntent", nil, opts{})); !strings.Contains(s, "nothing to continue") {
		t.Errorf("%q", s)
	}
	// a device without AudioPlayer
	if s := speech(h2.do("IntentRequest", "PlaySurahIntent", map[string]slotv{"surah": {"mulk", "67"}}, opts{noAudio: true})); !strings.Contains(s, "can't play long audio") {
		t.Errorf("%q", s)
	}
	// stop when nothing plays says goodbye
	if s := speech(h2.do("IntentRequest", "AMAZON.StopIntent", nil, opts{})); !strings.Contains(s, "As-salamu alaykum") {
		t.Errorf("%q", s)
	}
}

func TestTranslate(t *testing.T) {
	h := newHarness(t)
	r := h.do("IntentRequest", "TranslateIntent", map[string]slotv{"surah": {"baqarah", "2"}, "ayah": {"255", ""}}, opts{})
	s := speech(r)
	for _, want := range []string{"Surah Al-Baqarah, verse 255.", `<audio src="https://alexa.muslimsalat.com/clip/abc.mp3"/>`, "In the translation of Saheeh International: Allah - there is no deity"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q\n missing %q", s, want)
		}
	}
	if len(h.clips.asked) != 1 || h.clips.asked[0] != "https://audio.globalquran.com/ar.alafasy/mp3/128kbs/262.mp3" {
		t.Errorf("clip source %v", h.clips.asked)
	}
	if r.Response.Card == nil || !strings.Contains(r.Response.Card.Content, "https://globalquran.com/2:255") {
		t.Error("card")
	}
	r = h.do("IntentRequest", "VerseOfTheDayIntent", nil, opts{})
	if !strings.Contains(speech(r), "Today's verse is from Surah") {
		t.Errorf("%q", speech(r))
	}
	// Arabic: the explanation of al-Muyassar, never the Quran's text by synthetic voice
	e := h.request("IntentRequest", "ar-SA", "TranslateIntent", map[string]slotv{"passage": {"آية الكرسي", "2:255"}}, opts{})
	s = speech(h.skill.Handle(context.Background(), e))
	if !strings.Contains(s, "سورة البقرة، الآية 255.") || !strings.Contains(s, "التفسير الميسر") {
		t.Errorf("Arabic %q", s)
	}
}

func TestTokens(t *testing.T) {
	for _, bad := range []string{"", "x|a|1|1", "gq1|a|0|1", "gq1|a|115|0", "gq1|a|1|8", "gq1|a|1|-1"} {
		if _, ok := parseToken(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	it, ok := parseToken("gq1|ar.alafasy|2|286")
	if !ok {
		t.Fatal("good token refused")
	}
	if n, _ := it.next(); n != (item{"ar.alafasy", 3, 1}) {
		t.Errorf("after 2:286: %+v", n)
	}
	if p := (item{"r", 3, 1}).prev(); p != (item{"r", 2, 286}) {
		t.Errorf("before 3:1: %+v", p)
	}
	if p := (item{"r", 1, 0}).prev(); p != (item{"r", 1, 0}) {
		t.Errorf("before 1: %+v", p)
	}
	if len(Surahs) != 114 || Surahs[113].Ayahs != 6 || Surahs[1].StartAyah != 8 {
		t.Error("surah table")
	}
}

func TestDisableForgets(t *testing.T) {
	h := newHarness(t)
	h.do("AudioPlayer.PlaybackStopped", "", nil, opts{token: "gq1|ar.alafasy|18|0", offset: 5})
	h.do("AlexaSkillEvent.SkillDisabled", "", nil, opts{})
	if u, _ := h.st.QuranUser("user-1"); u.Token != "" {
		t.Error("kept after disable")
	}
}

func TestForgetMe(t *testing.T) {
	h := newHarness(t)
	h.do("AudioPlayer.PlaybackStopped", "", nil, opts{token: "gq1|ar.alafasy|18|0", offset: 5})
	h.do("IntentRequest", "ForgetIntent", nil, opts{})
	if u, _ := h.st.QuranUser("user-1"); u.Token != "" {
		t.Error("kept after forget")
	}
}
