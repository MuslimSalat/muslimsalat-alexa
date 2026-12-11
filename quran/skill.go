// Package quranskill is the Global Quran Alexa skill: recitation of any surah or ayah with a choice of reciter,
// continuing where the user stopped (AudioPlayer), the translation of a verse, and a verse of the day.
// Text and audio come from the Global Quran API (api.globalquran.com, audio.globalquran.com).
package quranskill

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	gq "github.com/MuslimSalat/muslimsalat-alexa/internal/quran"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
)

// Source is what the skill needs from the Global Quran API (a fake in tests).
type Source interface {
	Reciters(ctx context.Context) ([]gq.Reciter, error)
	Passage(ctx context.Context, r gq.Ref, editions []string) ([]gq.Ayah, error)
}

// Clipper makes an ayah playable inside speech (nil: translations are read without the recitation).
type Clipper interface {
	Clip(ctx context.Context, src string, wait time.Duration) (string, bool)
}

type Skill struct {
	Quran   Source
	Store   *store.Store
	Clips   Clipper
	BaseURL string // https://alexa.muslimsalat.com, for the cover art
	Now     func() time.Time
}

func (s *Skill) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// ---------- stream tokens ----------

// item is one stream: a whole surah (Ayah 0) or one ayah, by one reciter. Its token is "gq1|reciter|surah|ayah".
type item struct {
	Reciter string
	Surah   int
	Ayah    int
}

func (i item) token() string { return fmt.Sprintf("gq1|%s|%d|%d", i.Reciter, i.Surah, i.Ayah) }

func parseToken(tok string) (item, bool) {
	p := strings.Split(tok, "|")
	if len(p) != 4 || p[0] != "gq1" {
		return item{}, false
	}
	su, e1 := strconv.Atoi(p[2])
	ay, e2 := strconv.Atoi(p[3])
	if e1 != nil || e2 != nil || su < 1 || su > 114 || ay < 0 || ay > Surahs[su-1].Ayahs {
		return item{}, false
	}
	return item{Reciter: p[1], Surah: su, Ayah: ay}, true
}

// next is what follows an item: the next ayah, or the next surah. ok is false after the end of the Quran.
func (i item) next() (item, bool) {
	s := Surahs[i.Surah-1]
	if i.Ayah > 0 && i.Ayah < s.Ayahs {
		return item{i.Reciter, i.Surah, i.Ayah + 1}, true
	}
	n := i.Surah + 1
	if n > 114 {
		return item{}, false
	}
	first := 0
	if i.Ayah > 0 {
		first = 1
	}
	return item{i.Reciter, n, first}, true
}

// afterLoop is what plays after an item: with loop on, the same surah again from its start.
func afterLoop(it item, loop bool) (item, bool) {
	if loop {
		switch {
		case it.Ayah == 0:
			return it, true
		case it.Ayah == Surahs[it.Surah-1].Ayahs:
			return item{it.Reciter, it.Surah, 1}, true
		}
	}
	return it.next()
}

// prev is the previous ayah or surah.
func (i item) prev() item {
	if i.Ayah > 1 {
		return item{i.Reciter, i.Surah, i.Ayah - 1}
	}
	if i.Surah == 1 {
		return i
	}
	if i.Ayah == 0 {
		return item{i.Reciter, i.Surah - 1, 0}
	}
	return item{i.Reciter, i.Surah - 1, Surahs[i.Surah-2].Ayahs}
}

func gqSurah(s SurahInfo) gq.Surah {
	return gq.Surah{Number: s.Number, NameArabic: s.Arabic, NameEnglish: s.English, Translation: s.Translation, Ayahs: s.Ayahs, StartAyah: s.StartAyah}
}

// reciter finds a reciter in the API's list, and which recordings it has.
func (s *Skill) reciter(ctx context.Context, id string) (gq.Reciter, bool, bool, error) {
	list, err := s.Quran.Reciters(ctx)
	if err != nil {
		return gq.Reciter{}, false, false, err
	}
	find := func(id string) (gq.Reciter, bool) {
		for _, r := range list {
			if r.ID == id {
				return r, true
			}
		}
		return gq.Reciter{}, false
	}
	r, ok := find(id)
	if !ok {
		r, ok = find(DefaultReciter)
		if !ok {
			return gq.Reciter{}, false, false, fmt.Errorf("the reciter list has no %s", DefaultReciter)
		}
	}
	var surahs, ayahs bool
	for _, m := range r.Media {
		if m.Type == "mp3" {
			surahs = surahs || m.Mode == "surahbysurah"
			ayahs = ayahs || m.Mode == "versebyverse"
		}
	}
	return r, surahs, ayahs, nil
}

func (s *Skill) url(ctx context.Context, it item) (string, error) {
	r, _, _, err := s.reciter(ctx, it.Reciter)
	if err != nil {
		return "", err
	}
	return gq.AudioURL(r, gqSurah(Surahs[it.Surah-1]), it.Ayah)
}

func (s *Skill) meta(l string, it item) *alexa.AudioMetadata {
	su := Surahs[it.Surah-1]
	title := su.English + " · " + su.Arabic
	if it.Ayah > 0 {
		title = fmt.Sprintf("%s %d:%d", title, it.Surah, it.Ayah)
	}
	m := &alexa.AudioMetadata{Title: title, Subtitle: alexa.PlainText(reciterName(l, it.Reciter, it.Reciter))}
	if s.BaseURL != "" {
		m.Art = &alexa.Image{Sources: []alexa.ImageSource{{URL: strings.TrimRight(s.BaseURL, "/") + "/static/quran-512.png"}}}
	}
	return m
}

// ---------- requests ----------

type req struct {
	ctx context.Context
	e   *alexa.Envelope
	u   *store.QuranUser
	l   string
}

func (s *Skill) Handle(ctx context.Context, e *alexa.Envelope) *alexa.ResponseEnvelope {
	uid := e.UserID()
	switch e.Request.Type {
	case "AlexaSkillEvent.SkillDisabled":
		_ = s.Store.ForgetQuranUser(uid)
		return alexa.Empty()
	case "SessionEndedRequest", "AlexaSkillEvent.SkillPermissionChanged", "AlexaSkillEvent.SkillPermissionAccepted":
		return alexa.Empty()
	case "System.ExceptionEncountered":
		if e.Request.Error != nil {
			log.Printf("quran: exception from Alexa: %s %s", e.Request.Error.Type, e.Request.Error.Message)
		}
		return alexa.Empty()
	}
	u, err := s.Store.QuranUser(uid)
	if err != nil {
		log.Printf("quran: load user: %v", err)
		u = &store.QuranUser{UserID: uid}
	}
	if u.Reciter == "" {
		u.Reciter = DefaultReciter
	}
	r := &req{ctx: ctx, e: e, u: u, l: lang(e.Request.Locale)}
	if strings.HasPrefix(e.Request.Type, "AudioPlayer.") {
		return s.audioEvent(r)
	}
	if strings.HasPrefix(e.Request.Type, "PlaybackController.") {
		return s.controller(r)
	}
	switch e.Request.Type {
	case "LaunchRequest":
		return s.launch(r)
	case "IntentRequest":
		return s.intent(r)
	}
	return alexa.Empty()
}

func (s *Skill) launch(r *req) *alexa.ResponseEnvelope {
	if it, ok := parseToken(r.u.Token); ok {
		speech := t(r.l, "welcome_back", surahName(r.l, Surahs[it.Surah-1]))
		return alexa.NewResponse().Speak(speech).Ask(t(r.l, "reprompt")).Build()
	}
	return alexa.NewResponse().Speak(t(r.l, "welcome") + t(r.l, "help")).Ask(t(r.l, "reprompt")).Build()
}

func (s *Skill) intent(r *req) *alexa.ResponseEnvelope {
	switch r.e.IntentName() {
	case "PlaySurahIntent", "PlayAyahIntent":
		return s.playRequested(r)
	case "PlayPassageIntent":
		return s.playPassage(r)
	case "ContinueIntent", "AMAZON.ResumeIntent":
		return s.resume(r)
	case "ChooseReciterIntent":
		return s.chooseReciter(r)
	case "ListRecitersIntent":
		return s.listReciters(r)
	case "TranslateIntent":
		return s.translate(r, false)
	case "VerseOfTheDayIntent":
		return s.translate(r, true)
	case "WhatIsPlayingIntent":
		return s.whatIsPlaying(r)
	case "ForgetIntent":
		_ = s.Store.ForgetQuranUser(r.u.UserID)
		return alexa.NewResponse().Speak(t(r.l, "forgotten")).End().Build()
	case "AMAZON.PauseIntent", "AMAZON.CancelIntent", "AMAZON.StopIntent":
		// while audio plays, "Alexa, stop" comes as PauseIntent: stop and keep the place
		if s.playing(r) {
			return alexa.NewResponse().Directive(alexa.Stop()).End().Build()
		}
		return alexa.NewResponse().Speak(t(r.l, "bye")).End().Build()
	case "AMAZON.NextIntent":
		return s.step(r, true)
	case "AMAZON.PreviousIntent":
		return s.step(r, false)
	case "AMAZON.StartOverIntent", "AMAZON.RepeatIntent":
		return s.startOver(r)
	case "AMAZON.LoopOnIntent", "AMAZON.LoopOffIntent":
		r.u.Loop = r.e.IntentName() == "AMAZON.LoopOnIntent"
		_ = s.Store.SaveQuranUser(r.u)
		key := "loop_off"
		if r.u.Loop {
			key = "loop_on"
		}
		return alexa.NewResponse().Speak(t(r.l, key)).Leave().Build()
	case "AMAZON.ShuffleOnIntent", "AMAZON.ShuffleOffIntent":
		return alexa.NewResponse().Speak(t(r.l, "shuffle")).Leave().Build()
	case "AMAZON.HelpIntent":
		return alexa.NewResponse().Speak(t(r.l, "help")).Ask(t(r.l, "reprompt")).Build()
	case "AMAZON.NavigateHomeIntent", "AMAZON.NoIntent":
		return alexa.NewResponse().Speak(t(r.l, "bye")).End().Build()
	case "AMAZON.YesIntent":
		return s.resume(r)
	}
	return alexa.NewResponse().Speak(t(r.l, "fallback")).Ask(t(r.l, "reprompt")).Build()
}

func (s *Skill) playing(r *req) bool {
	ap := r.e.Context.AudioPlayer
	return ap != nil && ap.PlayerActivity == "PLAYING"
}

// current is the item playing or last played.
func (s *Skill) current(r *req) (item, int64, bool) {
	if ap := r.e.Context.AudioPlayer; ap != nil {
		if it, ok := parseToken(ap.Token); ok {
			return it, ap.OffsetInMilliseconds, true
		}
	}
	it, ok := parseToken(r.u.Token)
	return it, r.u.OffsetMs, ok
}

// surahFromSlots reads the surah from its name or its number.
func surahFromSlots(e *alexa.Envelope) (SurahInfo, bool, bool) {
	if id := e.SlotID("surah"); id != "" {
		n, _ := strconv.Atoi(id)
		su, ok := SurahByNumber(n)
		return su, ok, true
	}
	if v := e.Slot("number"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return SurahInfo{}, false, true
		}
		su, ok := SurahByNumber(n)
		return su, ok, true
	}
	return SurahInfo{}, false, e.Slot("surah") != ""
}

// reciterFromSlot chooses the reciter named in the request, and keeps it as the user's reciter.
func (s *Skill) reciterFromSlot(r *req) {
	if id := r.e.SlotID("reciter"); id != "" {
		if _, ok := ReciterByID(id); ok && id != r.u.Reciter {
			r.u.Reciter = id
			_ = s.Store.SaveQuranUser(r.u)
		}
	}
}

func (s *Skill) playRequested(r *req) *alexa.ResponseEnvelope {
	s.reciterFromSlot(r)
	su, ok, asked := surahFromSlots(r.e)
	if !ok {
		key := "which_surah"
		if asked {
			key = "no_surah"
		}
		return alexa.NewResponse().Speak(t(r.l, key)).Ask(t(r.l, "which_surah")).Build()
	}
	ayah := 0
	if v := r.e.Slot("ayah"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > su.Ayahs {
			return alexa.NewResponse().Speak(t(r.l, "no_ayah", surahName(r.l, su), su.Ayahs)).Ask(t(r.l, "reprompt")).Build()
		}
		ayah = n
	}
	return s.start(r, su, ayah)
}

func (s *Skill) playPassage(r *req) *alexa.ResponseEnvelope {
	s.reciterFromSlot(r)
	p, ok := PassageByID(r.e.SlotID("passage"))
	if !ok {
		return alexa.NewResponse().Speak(t(r.l, "which_surah")).Ask(t(r.l, "which_surah")).Build()
	}
	return s.start(r, Surahs[p.Surah-1], p.Ayah)
}

// start plays a surah from the beginning (ayah 0) or from an ayah, by the user's reciter. A whole surah plays as
// one file when the reciter has one; from an ayah it plays ayah by ayah (and then on into the next surah).
func (s *Skill) start(r *req, su SurahInfo, ayah int) *alexa.ResponseEnvelope {
	if !r.e.SupportsAudioPlayer() {
		return alexa.NewResponse().Speak(t(r.l, "no_audio")).End().Build()
	}
	rec, hasSurahs, hasAyahs, err := s.reciter(r.ctx, r.u.Reciter)
	if err != nil {
		log.Printf("quran: reciters: %v", err)
		return alexa.NewResponse().Speak(t(r.l, "api_down")).End().Build()
	}
	name := reciterName(r.l, rec.ID, rec.Name)
	it := item{Reciter: rec.ID, Surah: su.Number, Ayah: ayah}
	speech := t(r.l, "playing", surahName(r.l, su), name)
	switch {
	case ayah > 0 && hasAyahs:
		speech = t(r.l, "playing_from", surahName(r.l, su), ayah, name)
	case ayah > 0: // only whole surahs: from the beginning, and say so
		it.Ayah = 0
		speech = t(r.l, "surah_only", name, surahName(r.l, su))
	case !hasSurahs: // only ayahs: play them one after another
		it.Ayah = 1
	}
	return s.play(r, it, 0, speech)
}

func (s *Skill) play(r *req, it item, offset int64, speech string) *alexa.ResponseEnvelope {
	u, err := s.url(r.ctx, it)
	if err != nil {
		log.Printf("quran: audio url %s: %v", it.token(), err)
		return alexa.NewResponse().Speak(t(r.l, "api_down")).End().Build()
	}
	r.u.Token, r.u.OffsetMs = it.token(), offset
	_ = s.Store.SaveQuranUser(r.u)
	b := alexa.NewResponse().Directive(alexa.Play(u, it.token(), offset, s.meta(r.l, it))).End()
	if speech != "" {
		b.Speak(speech).Card(t(r.l, "card_title"), alexa.PlainText(speech))
	}
	return b.Build()
}

func (s *Skill) resume(r *req) *alexa.ResponseEnvelope {
	if !r.e.SupportsAudioPlayer() {
		return alexa.NewResponse().Speak(t(r.l, "no_audio")).End().Build()
	}
	it, offset, ok := s.current(r)
	if !ok {
		return alexa.NewResponse().Speak(t(r.l, "nothing")).Ask(t(r.l, "reprompt")).Build()
	}
	return s.play(r, it, offset, "")
}

func (s *Skill) step(r *req, forward bool) *alexa.ResponseEnvelope {
	it, _, ok := s.current(r)
	if !ok {
		return alexa.NewResponse().Speak(t(r.l, "nothing")).Ask(t(r.l, "reprompt")).Build()
	}
	if forward {
		n, more := it.next()
		if !more {
			return alexa.NewResponse().Speak(t(r.l, "end")).End().Build()
		}
		it = n
	} else {
		it = it.prev()
	}
	return s.play(r, it, 0, "")
}

func (s *Skill) startOver(r *req) *alexa.ResponseEnvelope {
	it, _, ok := s.current(r)
	if !ok {
		return alexa.NewResponse().Speak(t(r.l, "nothing")).Ask(t(r.l, "reprompt")).Build()
	}
	if r.e.IntentName() == "AMAZON.StartOverIntent" && it.Ayah > 1 {
		it.Ayah = 1 // from the start of the surah
	}
	return s.play(r, it, 0, "")
}

func (s *Skill) chooseReciter(r *req) *alexa.ResponseEnvelope {
	id := r.e.SlotID("reciter")
	info, ok := ReciterByID(id)
	if !ok {
		return alexa.NewResponse().Speak(t(r.l, "reciter_which")).Ask(t(r.l, "reciter_which")).Build()
	}
	r.u.Reciter = id
	_ = s.Store.SaveQuranUser(r.u)
	name := alexa.Escape(info.English)
	if r.l == "ar" {
		name = info.Arabic
	}
	speech := t(r.l, "reciter_set", name)
	// if something was playing, carry on with the new voice from the start of the same surah
	if it, _, ok := s.current(r); ok && s.playing(r) {
		su := Surahs[it.Surah-1]
		ayah := 0
		if it.Ayah > 0 {
			ayah = it.Ayah
		}
		resp := s.start(r, su, ayah)
		return resp
	}
	return alexa.NewResponse().Speak(speech + " " + t(r.l, "reprompt")).Ask(t(r.l, "reprompt")).Build()
}

func (s *Skill) listReciters(r *req) *alexa.ResponseEnvelope {
	var names []string
	for _, rc := range Reciters {
		if r.l == "ar" {
			names = append(names, rc.Arabic)
		} else {
			names = append(names, alexa.Escape(rc.English))
		}
	}
	example := "Sudais"
	if r.l == "ar" {
		example = "السديس"
	}
	speech := t(r.l, "reciter_list", list(r.l, names), example)
	return alexa.NewResponse().Speak(speech).Card(t(r.l, "card_title"), alexa.PlainText(speech)).Ask(t(r.l, "reciter_which")).Build()
}

func (s *Skill) whatIsPlaying(r *req) *alexa.ResponseEnvelope {
	it, _, ok := s.current(r)
	if !ok {
		return alexa.NewResponse().Speak(t(r.l, "not_playing")).Leave().Build()
	}
	name := surahName(r.l, Surahs[it.Surah-1])
	if it.Ayah > 0 {
		name += fmt.Sprintf(" %d:%d", it.Surah, it.Ayah)
	}
	return alexa.NewResponse().Speak(t(r.l, "now_playing", name, reciterName(r.l, it.Reciter, it.Reciter))).Leave().Build()
}

// translate recites one verse (when the clip can be made in time) and reads its translation; daily picks the
// verse of the day.
func (s *Skill) translate(r *req, daily bool) *alexa.ResponseEnvelope {
	var su SurahInfo
	var ayah int
	if daily {
		ref := gq.DailyRef(s.now().UTC(), gqSurahs())
		su, ayah = Surahs[ref.Surah-1], ref.From
	} else if p, ok := PassageByID(r.e.SlotID("passage")); ok {
		su, ayah = Surahs[p.Surah-1], p.Ayah
	} else {
		var ok, asked bool
		su, ok, asked = surahFromSlots(r.e)
		if !ok {
			key := "which_surah"
			if asked {
				key = "no_surah"
			}
			return alexa.NewResponse().Speak(t(r.l, key)).Ask(t(r.l, "which_surah")).Build()
		}
		n, err := strconv.Atoi(r.e.Slot("ayah"))
		if err != nil || n < 1 || n > su.Ayahs {
			return alexa.NewResponse().Speak(t(r.l, "no_ayah", surahName(r.l, su), su.Ayahs)).Ask(t(r.l, "reprompt")).Build()
		}
		ayah = n
	}
	tr := Translations[r.l]
	ayahs, err := s.Quran.Passage(r.ctx, gq.Ref{Surah: su.Number, From: ayah, To: ayah}, []string{tr.Edition})
	if err != nil || len(ayahs) == 0 || ayahs[0].Text[tr.Edition] == "" {
		log.Printf("quran: translation %d:%d: %v", su.Number, ayah, err)
		return alexa.NewResponse().Speak(t(r.l, "api_down")).End().Build()
	}
	text := ayahs[0].Text[tr.Edition]
	recitation := ""
	if s.Clips != nil {
		if src, err := s.url(r.ctx, s.ayahItem(r, su.Number, ayah)); err == nil {
			if clip, ok := s.Clips.Clip(r.ctx, src, 3*time.Second); ok {
				recitation = " " + alexa.Audio(clip)
			}
		}
	}
	key := "translation"
	if daily {
		key = "votd"
	}
	speech := t(r.l, key, surahName(r.l, su), ayah, recitation, alexa.Escape(tr.Name), alexa.Escape(text))
	card := fmt.Sprintf("%s %d:%d\n\n%s\n\n— %s\nhttps://globalquran.com/%d:%d", su.English, su.Number, ayah, text, tr.Name, su.Number, ayah)
	if r.l == "ar" {
		card = fmt.Sprintf("سورة %s %d:%d\n\n%s\n\n— %s\nhttps://globalquran.com/%d:%d", su.Arabic, su.Number, ayah, text, tr.Name, su.Number, ayah)
	}
	return alexa.NewResponse().Speak(speech).Card(t(r.l, "card_title"), card).End().Build()
}

// ayahItem is one ayah by the user's reciter, or by the default reciter when the user's has no ayah recordings.
func (s *Skill) ayahItem(r *req, surah, ayah int) item {
	if _, _, hasAyahs, err := s.reciter(r.ctx, r.u.Reciter); err == nil && hasAyahs {
		return item{r.u.Reciter, surah, ayah}
	}
	return item{DefaultReciter, surah, ayah}
}

func gqSurahs() []gq.Surah {
	out := make([]gq.Surah, len(Surahs))
	for i, s := range Surahs {
		out[i] = gqSurah(s)
	}
	return out
}

// ---------- AudioPlayer events (no speech allowed in answers) ----------

func (s *Skill) audioEvent(r *req) *alexa.ResponseEnvelope {
	tok := r.e.Request.Token
	it, ok := parseToken(tok)
	switch r.e.Request.Type {
	case "AudioPlayer.PlaybackStarted":
		if ok {
			r.u.Token, r.u.OffsetMs = tok, r.e.Request.OffsetInMilliseconds
			_ = s.Store.SaveQuranUser(r.u)
		}
	case "AudioPlayer.PlaybackStopped":
		if ok {
			r.u.Token, r.u.OffsetMs = tok, r.e.Request.OffsetInMilliseconds
			_ = s.Store.SaveQuranUser(r.u)
		}
	case "AudioPlayer.PlaybackNearlyFinished":
		if !ok {
			return alexa.Empty()
		}
		n, more := afterLoop(it, r.u.Loop)
		if !more {
			return alexa.Empty()
		}
		u, err := s.url(r.ctx, n)
		if err != nil {
			log.Printf("quran: enqueue %s: %v", n.token(), err)
			return alexa.Empty()
		}
		return alexa.NewResponse().Directive(alexa.Enqueue(u, n.token(), tok, s.meta(r.l, n))).Leave().Build()
	case "AudioPlayer.PlaybackFinished":
		if ok {
			if _, more := afterLoop(it, r.u.Loop); !more {
				r.u.Token, r.u.OffsetMs = "", 0 // the end of the Quran: nothing to continue
				_ = s.Store.SaveQuranUser(r.u)
			}
		}
	case "AudioPlayer.PlaybackFailed":
		if r.e.Request.Error != nil {
			log.Printf("quran: playback failed %s: %s %s", tok, r.e.Request.Error.Type, r.e.Request.Error.Message)
		}
	}
	return alexa.Empty()
}

// controller answers the play, pause, next and previous buttons on remotes and screens.
func (s *Skill) controller(r *req) *alexa.ResponseEnvelope {
	quiet := func(resp *alexa.ResponseEnvelope) *alexa.ResponseEnvelope {
		resp.Response.OutputSpeech, resp.Response.Card, resp.Response.Reprompt = nil, nil, nil
		resp.Response.ShouldEndSession = nil
		return resp
	}
	switch r.e.Request.Type {
	case "PlaybackController.PlayCommandIssued":
		if _, _, ok := s.current(r); ok {
			return quiet(s.resume(r))
		}
	case "PlaybackController.PauseCommandIssued":
		return alexa.NewResponse().Directive(alexa.Stop()).Build()
	case "PlaybackController.NextCommandIssued":
		if _, _, ok := s.current(r); ok {
			return quiet(s.step(r, true))
		}
	case "PlaybackController.PreviousCommandIssued":
		if _, _, ok := s.current(r); ok {
			return quiet(s.step(r, false))
		}
	}
	return alexa.Empty()
}
