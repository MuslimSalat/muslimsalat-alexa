// Command models writes both skills' skill packages (ASK CLI layout): skill.json and one interaction model per
// locale, from the sample utterances below and the surah and reciter lists in package quranskill.
//
//	go run ./tools/models
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	quranskill "github.com/MuslimSalat/muslimsalat-alexa/quran"
)

const host = "https://alexa.muslimsalat.com"

var englishLocales = []string{"en-US", "en-GB", "en-CA", "en-AU", "en-IN"}
var allLocales = append(append([]string{}, englishLocales...), "ar-SA")

// ---------- interaction model JSON ----------

type model struct {
	InteractionModel struct {
		LanguageModel languageModel `json:"languageModel"`
	} `json:"interactionModel"`
}

type languageModel struct {
	InvocationName string     `json:"invocationName"`
	Intents        []intent   `json:"intents"`
	Types          []slotType `json:"types,omitempty"`
}

type intent struct {
	Name    string   `json:"name"`
	Slots   []slot   `json:"slots,omitempty"`
	Samples []string `json:"samples,omitempty"`
}

type slot struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type slotType struct {
	Name   string      `json:"name"`
	Values []typeValue `json:"values"`
}

type typeValue struct {
	ID   string `json:"id"`
	Name struct {
		Value    string   `json:"value"`
		Synonyms []string `json:"synonyms,omitempty"`
	} `json:"name"`
}

func value(id, v string, syn ...string) typeValue {
	var tv typeValue
	tv.ID = id
	tv.Name.Value = v
	seen := map[string]bool{strings.ToLower(v): true}
	for _, s := range syn {
		s = strings.TrimSpace(s)
		if s != "" && !seen[strings.ToLower(s)] {
			seen[strings.ToLower(s)] = true
			tv.Name.Synonyms = append(tv.Name.Synonyms, s)
		}
	}
	return tv
}

// expand turns "a (b|c) d" style alternatives into every combination, so samples stay short to write.
func expand(s string) []string {
	i := strings.Index(s, "(")
	if i < 0 {
		return []string{strings.Join(strings.Fields(s), " ")}
	}
	j := strings.Index(s[i:], ")") + i
	var out []string
	for _, alt := range strings.Split(s[i+1:j], "|") {
		out = append(out, expand(s[:i]+alt+s[j+1:])...)
	}
	return out
}

func samples(patterns ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range patterns {
		for _, s := range expand(p) {
			s = strings.TrimSpace(s)
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

func builtins(names ...string) []intent {
	var out []intent
	for _, n := range names {
		out = append(out, intent{Name: "AMAZON." + n})
	}
	return out
}

// ---------- MuslimSalat ----------

func prayerType(ar bool) slotType {
	if ar {
		return slotType{Name: "PRAYER", Values: []typeValue{
			value("fajr", "الفجر", "فجر", "صلاة الفجر", "الصبح", "صلاة الصبح"),
			value("sunrise", "الشروق", "شروق", "شروق الشمس"),
			value("dhuhr", "الظهر", "ظهر", "صلاة الظهر"),
			value("jumuah", "الجمعة", "صلاة الجمعة"),
			value("asr", "العصر", "عصر", "صلاة العصر"),
			value("maghrib", "المغرب", "مغرب", "صلاة المغرب", "الغروب"),
			value("isha", "العشاء", "عشاء", "صلاة العشاء"),
			value("iftar", "الإفطار", "الفطور", "إفطار"),
			value("suhoor", "السحور", "سحور", "الإمساك", "إمساك"),
			value("all", "كل الصلوات", "جميع الصلوات", "الصلوات الخمس", "كل صلاة"),
		}}
	}
	return slotType{Name: "PRAYER", Values: []typeValue{
		value("fajr", "fajr", "fajar", "fudger", "fadger", "fujr", "dawn", "dawn prayer", "morning prayer", "subh", "fajr prayer"),
		value("sunrise", "sunrise", "shurooq", "shuruq", "shurook", "ishraq"),
		value("dhuhr", "dhuhr", "zuhr", "zohar", "zohr", "duhr", "dhuhur", "duhur", "zuhar", "noon prayer", "midday prayer", "lunch prayer", "dhuhr prayer", "zuhr prayer"),
		value("jumuah", "jumuah", "jummah", "juma", "jumma", "jumu'ah", "friday prayer", "jumah"),
		value("asr", "asr", "asar", "assr", "ussr", "aser", "afternoon prayer", "asr prayer"),
		value("maghrib", "maghrib", "magrib", "maghreb", "mugrib", "muhgrib", "sunset prayer", "evening prayer", "maghrib prayer", "mahgrib"),
		value("isha", "isha", "esha", "ishaa", "eesha", "isha'a", "night prayer", "isha prayer", "aisha"),
		value("iftar", "iftar", "iftaar", "breaking the fast", "fast breaking", "if tar"),
		value("suhoor", "suhoor", "sehri", "sahur", "suhur", "sehar", "sahoor", "imsak"),
		value("all", "all prayers", "every prayer", "all the prayers", "each prayer", "the five prayers", "all five prayers", "prayer times", "prayers"),
	}}
}

func asrType(ar bool) slotType {
	if ar {
		return slotType{Name: "ASR_TYPE", Values: []typeValue{
			value("hanafi", "الحنفي", "حنفي", "المذهب الحنفي"),
			value("standard", "الجمهور", "الشافعي", "شافعي", "المالكي", "الحنبلي"),
			value("local", "المسجد المحلي", "مسجدي", "المسجد"),
		}}
	}
	return slotType{Name: "ASR_TYPE", Values: []typeValue{
		value("hanafi", "hanafi", "hanafee", "hanfi", "hanafi asr", "the later asr"),
		value("standard", "standard", "shafi", "shafii", "shafi'i", "maliki", "hanbali", "jumhur", "the earlier asr", "normal"),
		value("local", "local mosque", "my mosque", "the mosque", "mosque"),
	}}
}

// arCities seed the Arabic city slot (it accepts any city; these help recognition).
var arCities = []string{"الرياض", "جدة", "مكة المكرمة", "المدينة المنورة", "الدمام", "الخبر", "الطائف", "أبها", "تبوك", "بريدة",
	"دبي", "أبوظبي", "الشارقة", "الكويت", "الدوحة", "المنامة", "مسقط", "القاهرة", "الإسكندرية", "عمّان", "بيروت", "دمشق", "بغداد",
	"الدار البيضاء", "الرباط", "تونس", "الجزائر", "الخرطوم", "صنعاء", "القدس", "إسطنبول", "لندن", "باريس", "نيويورك", "تورونتو"}

func salatModel(ar bool) model {
	var m model
	lm := &m.InteractionModel.LanguageModel
	city := slot{"city", "AMAZON.City"}
	if ar {
		city = slot{"city", "CITY"}
	}
	p, d, a := slot{"prayer", "PRAYER"}, slot{"date", "AMAZON.DATE"}, slot{"asr", "ASR_TYPE"}
	if ar {
		lm.InvocationName = "مسلم صلاة"
		lm.Intents = []intent{
			{"PrayerTimeIntent", []slot{p, city, d}, samples(
				"متى (صلاة |)(موعد |){prayer}", "متى {prayer}", "(كم الساعة|ما وقت|ما موعد) {prayer}", "وقت {prayer}", "موعد {prayer}",
				"متى {prayer} في {city}", "وقت {prayer} في {city}", "متى {prayer} {date}", "وقت {prayer} {date}", "متى أذان {prayer}", "متى يؤذن {prayer}")},
			{"NextPrayerIntent", []slot{city}, samples("(ما|متى) الصلاة القادمة", "الصلاة القادمة", "الصلاة القادمة في {city}", "كم باقي على الصلاة", "متى الأذان القادم", "الأذان القادم")},
			{"TodayTimesIntent", []slot{city, d}, samples("مواقيت الصلاة", "(أوقات|مواقيت) الصلاة (اليوم|لليوم)", "(أوقات|مواقيت) الصلاة في {city}", "(أوقات|مواقيت) الصلاة {date}", "(أوقات|مواقيت) الصلاة في {city} {date}", "إمساكية اليوم")},
			{"QiblaIntent", []slot{city}, samples("(أين|ما) (اتجاه |)القبلة", "اتجاه القبلة", "القبلة", "القبلة في {city}", "اتجاه القبلة من {city}")},
			{"HijriDateIntent", []slot{city}, samples("(ما|كم) التاريخ الهجري", "التاريخ الهجري (اليوم|)", "كم التاريخ بالهجري", "ما تاريخ اليوم بالهجري", "التاريخ الهجري في {city}")},
			{"SuhoorIntent", []slot{city}, samples("متى (ينتهي |)السحور", "متى الإمساك", "وقت (السحور|الإمساك)", "موعد (السحور|الإمساك)", "متى السحور في {city}", "وقت الإمساك في {city}")},
			{"IftarIntent", []slot{city}, samples("متى (الإفطار|الفطور)", "وقت (الإفطار|الفطور)", "موعد (الإفطار|الفطور)", "كم باقي على الإفطار", "متى الإفطار في {city}")},
			{"RamadanIntent", []slot{city}, samples("متى رمضان", "متى يبدأ رمضان", "كم باقي على رمضان", "أي يوم من رمضان", "رمضان", "متى يبدأ رمضان في {city}")},
			{"SetCityIntent", []slot{city}, samples("مدينتي {city}", "أنا في {city}", "أسكن في {city}", "غير (المدينة|مدينتي) إلى {city}", "{city}", "المدينة {city}")},
			{"UseAddressIntent", nil, samples("استخدم عنوان (الجهاز|جهازي)", "استخدم عنواني", "استخدم موقعي")},
			{"WhereIntent", nil, samples("ما مدينتي", "أي مدينة", "ما المدينة المحفوظة", "من أين المواقيت", "حسب أي مسجد")},
			{"AsrIntent", []slot{a}, samples("(اجعل |)العصر {asr}", "عصر {asr}", "استخدم العصر {asr}", "حساب العصر {asr}")},
			{"LocalMosqueIntent", nil, samples("استخدم مواقيت مسجدي", "اتبع مسجدي المحلي", "مواقيت المسجد المحلي")},
			{"RemindersOnIntent", []slot{p, city}, samples("ذكرني (بأوقات الصلاة|بالصلاة|بمواعيد الصلاة)", "ذكرني عند {prayer}", "ذكرني بصلاة {prayer}",
				"(فعل|شغل) التذكير", "(فعل|شغل) تذكير الصلاة", "(فعل|شغل) تذكيرات الصلاة", "ذكرني بأوقات الصلاة في {city}", "نبهني (بأوقات الصلاة|بالصلاة)")},
			{"RemindersOffIntent", []slot{p}, samples("(أوقف|ألغ|أطفئ) (التذكير|التذكيرات|تذكيرات الصلاة)", "لا تذكرني", "(أوقف|ألغ) تذكير {prayer}")},
			{"RemindersStatusIntent", nil, samples("ما (هي |)تذكيراتي", "هل التذكير مفعل", "أي تذكيرات عندي")},
			{"ForgetIntent", nil, samples("احذف بياناتي", "انسني", "امسح بياناتي", "احذف معلوماتي")},
			{"PlayAdhanIntent", []slot{p}, samples("(شغل|ارفع|أسمعني) الأذان", "الأذان", "(شغل|ارفع) أذان {prayer}", "أذان {prayer}")},
		}
		lm.Types = []slotType{prayerType(true), asrType(true), {Name: "CITY", Values: cityValues(arCities)}}
	} else {
		lm.InvocationName = "muslim salat"
		lm.Intents = []intent{
			{"PrayerTimeIntent", []slot{p, city, d}, samples(
				"(when|what time) is {prayer}", "when's {prayer}", "what time's {prayer}", "{prayer} time", "{prayer} times", "time for {prayer}",
				"(when|what time) is {prayer} (today|tonight)", "(when|what time) is {prayer} in {city}", "(when|what time) is {prayer} {date}",
				"(when|what time) is {prayer} in {city} {date}", "when does {prayer} start", "when does {prayer} begin", "what time does {prayer} start",
				"when is the {prayer} prayer", "when is the {prayer} adhan", "when is adhan for {prayer}", "what time is {prayer} prayer in {city}")},
			{"NextPrayerIntent", []slot{city}, samples("(what's|what is|when is) the next prayer", "next prayer", "the next prayer", "next prayer time",
				"next prayer in {city}", "what is the next prayer in {city}", "how long until the next prayer", "how long (until|till) prayer",
				"when do I pray next", "when is the next adhan", "how much time (is left|until) the next prayer")},
			{"TodayTimesIntent", []slot{city, d}, samples("prayer times", "(today's|todays) prayer times", "the prayer times", "all prayer times", "salat times",
				"prayer times (for |)today", "prayer times in {city}", "prayer times for {city}", "prayer times {date}", "prayer times for {date}",
				"prayer times in {city} {date}", "(what are|tell me) the prayer times", "(what are|tell me) (today's|the) prayer times", "namaz times", "salah times")},
			{"QiblaIntent", []slot{city}, samples("(which way|where) is (the |)qibla", "qibla", "qibla direction", "the qibla", "(the |)qibla direction (in|from) {city}",
				"which direction (do I pray|is the qibla|should I pray)", "where is mecca", "which way is mecca", "direction of the kaaba", "where should I face")},
			{"HijriDateIntent", []slot{city}, samples("(what's|what is) the (islamic|hijri) date", "(islamic|hijri) date", "(today's|the) (islamic|hijri) date",
				"what is the date in the (islamic|hijri) calendar", "what (islamic|hijri) month is it", "what's the date in the hijri calendar", "(islamic|hijri) date in {city}")},
			{"SuhoorIntent", []slot{city}, samples("(when|what time) is (suhoor|sehri|suhur|imsak)", "(when|what time) does (suhoor|sehri) end", "(suhoor|sehri) time",
				"when do I (stop|have to stop) eating", "when does the fast start", "when should I stop eating", "(suhoor|sehri) time in {city}")},
			{"IftarIntent", []slot{city}, samples("(when|what time) is (iftar|iftaar)", "iftar time", "when (do I|can I) break (my|the) fast", "when does the fast end",
				"how long (until|till) iftar", "(when|what time) is iftar in {city}", "iftar time in {city}")},
			{"RamadanIntent", []slot{city}, samples("when is ramadan", "when does ramadan (start|begin)", "how long (until|till) ramadan", "ramadan times",
				"what day of ramadan is it", "which day of ramadan is it", "ramadan", "ramadan timetable", "ramadan (times|timetable) (in|for) {city}", "when does ramadan start in {city}")},
			{"SetCityIntent", []slot{city}, samples("my city is {city}", "I (live|am) in {city}", "I'm in {city}", "(set|change) my (city|location|place) to {city}",
				"(use|set) {city}", "{city}", "the city is {city}", "(change|set) (the |)(city|location) to {city}", "I moved to {city}")},
			{"UseAddressIntent", nil, samples("use my (device |)(address|location)", "use (the |)device address", "use my home address", "find my location")},
			{"WhereIntent", nil, samples("(what|which) (city|place|location) (do you have|am I set to|is set)", "where am I", "what is my city",
				"whose (times|timetable) (are these|is this)", "which mosque (timetable|times) (is this|do you use)", "what is my location")},
			{"AsrIntent", []slot{a}, samples("use {asr} asr", "(set|change) asr to {asr}", "asr {asr}", "{asr} asr", "I follow {asr}", "use the {asr} time for asr", "use {asr}")},
			{"LocalMosqueIntent", nil, samples("use my local mosque", "follow my local mosque", "use the local mosque times", "use my mosque's (times|timetable)", "reset (the |)(method|calculation)")},
			{"RemindersOnIntent", []slot{p, city}, samples("remind me (at|for|of) prayer times", "remind me (at|for|of) (each|every) prayer", "remind me to pray",
				"remind me (at|for|of) {prayer}", "remind me (at|for) {prayer} time", "set (a |)(prayer |){prayer} reminder", "set prayer reminders",
				"(turn on|enable|start) (prayer |)reminders", "(turn on|enable) {prayer} reminders", "remind me at prayer times in {city}",
				"give me prayer reminders", "set reminders (for|at) prayer times", "notify me at prayer times", "alert me at prayer times", "set reminders for {prayer}")},
			{"RemindersOffIntent", []slot{p}, samples("(turn off|stop|cancel|disable|delete) (my |the |)(prayer |)reminders", "(turn off|stop|cancel) {prayer} reminders",
				"don't remind me (at|for|of) {prayer}", "stop reminding me", "no more reminders", "(stop|cancel) reminding me (at|for|of) {prayer}")},
			{"RemindersStatusIntent", nil, samples("(what|which) reminders do I have", "are my reminders on", "(what are|list) my (prayer |)reminders", "reminder status")},
			{"ForgetIntent", nil, samples("forget me", "(delete|erase|remove) my (data|information|details)", "forget my (data|city|information)")},
			{"PlayAdhanIntent", []slot{p}, samples("play (the |an |)(adhan|azan|athan|adhaan|call to prayer)", "(adhan|azan|athan)", "play the {prayer} (adhan|azan|athan)",
				"(adhan|azan|athan) for {prayer}", "play {prayer} (adhan|azan)", "give the (adhan|azan|call to prayer)", "call to prayer")},
		}
		lm.Types = []slotType{prayerType(false), asrType(false)}
	}
	lm.Intents = append(lm.Intents, builtins("HelpIntent", "CancelIntent", "StopIntent", "NavigateHomeIntent", "FallbackIntent", "YesIntent", "NoIntent", "PauseIntent")...)
	return m
}

func cityValues(names []string) []typeValue {
	var out []typeValue
	for i, n := range names {
		out = append(out, value("c"+strconv.Itoa(i+1), n))
	}
	return out
}

// ---------- Global Quran ----------

func quranModel(ar bool) model {
	var m model
	lm := &m.InteractionModel.LanguageModel
	su, num, ay, rc, ps := slot{"surah", "SURAH"}, slot{"number", "AMAZON.NUMBER"}, slot{"ayah", "AMAZON.NUMBER"}, slot{"reciter", "RECITER"}, slot{"passage", "PASSAGE"}
	if ar {
		lm.InvocationName = "القرآن العالمي"
		lm.Intents = []intent{
			{"PlaySurahIntent", []slot{su, num, rc}, samples("(اقرأ|شغل|رتل|اتل|أسمعني) سورة {surah}", "سورة {surah}", "(اقرأ|شغل) {surah}",
				"(اقرأ|شغل) السورة رقم {number}", "السورة رقم {number}", "(اقرأ|شغل) سورة {surah} (بصوت|للقارئ) {reciter}", "سورة {surah} بصوت {reciter}")},
			{"PlayAyahIntent", []slot{su, num, ay, rc}, samples("(اقرأ|شغل) سورة {surah} من الآية {ayah}", "(اقرأ|شغل) الآية {ayah} من سورة {surah}",
				"سورة {surah} الآية {ayah}", "(اقرأ|شغل) السورة رقم {number} من الآية {ayah}", "(اقرأ|شغل) سورة {surah} من الآية {ayah} بصوت {reciter}")},
			{"PlayPassageIntent", []slot{ps, rc}, samples("(اقرأ|شغل) {passage}", "{passage}", "(اقرأ|شغل) {passage} بصوت {reciter}")},
			{"ContinueIntent", nil, samples("تابع", "أكمل", "تابع (التلاوة|القراءة)", "أكمل من حيث توقفت", "استأنف (التلاوة|القراءة)", "أكمل التلاوة")},
			{"ChooseReciterIntent", []slot{rc}, samples("القارئ {reciter}", "(اختر|غير) القارئ (إلى |){reciter}", "(بصوت|استخدم) {reciter}", "أريد {reciter}")},
			{"ListRecitersIntent", nil, samples("(من|ما) (هم |)القراء", "القراء المتاحون", "أي قراء عندك")},
			{"TranslateIntent", []slot{su, num, ay, ps}, samples("(تفسير|معنى) سورة {surah} الآية {ayah}", "(تفسير|معنى) الآية {ayah} من سورة {surah}",
				"(تفسير|معنى) {passage}", "(فسر|اشرح) الآية {ayah} من سورة {surah}", "(تفسير|معنى) السورة رقم {number} الآية {ayah}")},
			{"VerseOfTheDayIntent", nil, samples("آية اليوم", "(ما|ما هي) آية اليوم", "أسمعني آية اليوم")},
			{"WhatIsPlayingIntent", nil, samples("ما (هذه|هذي) السورة", "أي سورة هذه", "ماذا يشغل", "من القارئ")},
			{"ForgetIntent", nil, samples("احذف بياناتي", "انسني", "امسح بياناتي", "احذف معلوماتي")},
		}
		lm.Types = []slotType{surahType(true), reciterType(true), passageType(true)}
	} else {
		lm.InvocationName = "global quran"
		lm.Intents = []intent{
			{"PlaySurahIntent", []slot{su, num, rc}, samples("(recite|play|read) (surah|sura|surat|chapter) {surah}", "(surah|sura|surat) {surah}",
				"(recite|play|read) {surah}", "(recite|play|read) (surah|sura|chapter) (number |){number}", "(surah|chapter) (number |){number}",
				"(recite|play) (surah|sura) {surah} by {reciter}", "(recite|play) {surah} by {reciter}", "(recite|play) (surah|sura) {surah} (with|in the voice of) {reciter}",
				"(recite|play) (surah|chapter) (number |){number} by {reciter}", "I want to (listen to|hear) (surah|sura) {surah}", "(listen to|let me hear) (surah|sura) {surah}")},
			{"PlayAyahIntent", []slot{su, num, ay, rc}, samples("(recite|play|read) (surah|sura) {surah} from (verse|ayah|ayat|aya) {ayah}",
				"(recite|play|read) (verse|ayah) {ayah} of (surah|sura) {surah}", "(surah|sura) {surah} (verse|ayah) {ayah}", "{surah} (verse|ayah) {ayah}",
				"(recite|play) (surah|chapter) (number |){number} from (verse|ayah) {ayah}", "(recite|play) (surah|chapter) {number} (verse|ayah) {ayah}",
				"(recite|play) (surah|sura) {surah} from (verse|ayah) {ayah} by {reciter}", "start (surah|sura) {surah} at (verse|ayah) {ayah}")},
			{"PlayPassageIntent", []slot{ps, rc}, samples("(recite|play|read) {passage}", "{passage}", "(recite|play) {passage} by {reciter}")},
			{"ContinueIntent", nil, samples("continue", "continue (where I left off|where I stopped|from where I stopped|my recitation|the quran|listening)",
				"pick up where I left off", "keep going", "carry on", "resume (the quran|recitation|my recitation)")},
			{"ChooseReciterIntent", []slot{rc}, samples("(use|choose|switch to|change to) {reciter}", "(change|set|switch) (the |my |)reciter to {reciter}",
				"(use|choose) (the |)reciter {reciter}", "{reciter}", "I want {reciter}", "play with {reciter}", "make {reciter} the reciter")},
			{"ListRecitersIntent", nil, samples("(which|what|who are the) reciters (do you have|are there|are available)", "list (the |)reciters", "what reciters can I choose", "reciters")},
			{"TranslateIntent", []slot{su, num, ay, ps}, samples("(translate|translation of|meaning of) (surah|sura) {surah} (verse|ayah) {ayah}",
				"(translate|translation of|meaning of) (verse|ayah) {ayah} of (surah|sura) {surah}", "what does (verse|ayah) {ayah} of (surah|sura) {surah} mean",
				"(translate|translation of|meaning of) {passage}", "what does {passage} mean", "(translate|translation of) (surah|chapter) {number} (verse|ayah) {ayah}",
				"read the translation of (surah|sura) {surah} (verse|ayah) {ayah}", "read the translation of {passage}", "(tell me |)the meaning of {passage}")},
			{"VerseOfTheDayIntent", nil, samples("(the |a |)verse of the day", "(today's|todays) verse", "ayah of the day", "(give me|tell me|read me) (the |a |)verse of the day", "daily verse")},
			{"ForgetIntent", nil, samples("forget me", "(delete|erase|remove) my (data|information|details)", "forget (my data|where I stopped)")},
			{"WhatIsPlayingIntent", nil, samples("what (surah|sura) is this", "which (surah|sura) is (this|playing)", "what is playing", "who is (reciting|this reciter)", "what am I listening to")},
		}
		lm.Types = []slotType{surahType(false), reciterType(false), passageType(false)}
	}
	lm.Intents = append(lm.Intents, builtins("HelpIntent", "CancelIntent", "StopIntent", "NavigateHomeIntent", "FallbackIntent", "YesIntent", "NoIntent",
		"PauseIntent", "ResumeIntent", "NextIntent", "PreviousIntent", "StartOverIntent", "RepeatIntent", "LoopOnIntent", "LoopOffIntent", "ShuffleOnIntent", "ShuffleOffIntent")...)
	return m
}

func surahType(ar bool) slotType {
	st := slotType{Name: "SURAH"}
	for _, s := range quranskill.Surahs {
		if ar {
			st.Values = append(st.Values, value(strconv.Itoa(s.Number), s.Arabic, s.SpokenAR...))
		} else {
			st.Values = append(st.Values, value(strconv.Itoa(s.Number), s.SpokenEN[0], s.SpokenEN[1:]...))
		}
	}
	return st
}

func reciterType(ar bool) slotType {
	st := slotType{Name: "RECITER"}
	for _, r := range quranskill.Reciters {
		if ar {
			st.Values = append(st.Values, value(r.ID, r.SpokenAR[0], r.SpokenAR[1:]...))
		} else {
			st.Values = append(st.Values, value(r.ID, strings.ToLower(r.English), r.SpokenEN...))
		}
	}
	return st
}

func passageType(ar bool) slotType {
	st := slotType{Name: "PASSAGE"}
	for _, p := range quranskill.Passages {
		if ar {
			st.Values = append(st.Values, value(p.ID, p.SpokenAR[0], p.SpokenAR[1:]...))
		} else {
			st.Values = append(st.Values, value(p.ID, p.SpokenEN[0], p.SpokenEN[1:]...))
		}
	}
	return st
}

// ---------- manifests ----------

type listing struct {
	Name, Summary, Description string
	Examples, Keywords         []string
}

func manifest(endpoint, icon string, perms []string, audio bool, testing string, listings map[string]listing) map[string]any {
	locales := map[string]any{}
	privacy := map[string]any{}
	for _, loc := range allLocales {
		l := listings["en"]
		if strings.HasPrefix(loc, "ar") {
			l = listings["ar"]
		}
		locales[loc] = map[string]any{
			"name": l.Name, "summary": l.Summary, "description": l.Description, "examplePhrases": l.Examples, "keywords": l.Keywords,
			"smallIconUri": host + "/static/" + icon + "-108.png", "largeIconUri": host + "/static/" + icon + "-512.png",
		}
		privacy[loc] = map[string]any{"privacyPolicyUrl": host + "/privacy", "termsOfUseUrl": host + "/terms"}
	}
	ep := map[string]any{"uri": host + endpoint, "sslCertificateType": "Trusted"}
	custom := map[string]any{"endpoint": ep}
	if audio {
		custom["interfaces"] = []map[string]string{{"type": "AUDIO_PLAYER"}}
	}
	var permissions []map[string]string
	for _, p := range perms {
		permissions = append(permissions, map[string]string{"name": p})
	}
	m := map[string]any{
		"manifestVersion": "1.0",
		"publishingInformation": map[string]any{
			"locales": locales, "isAvailableWorldwide": true, "category": "RELIGION_AND_SPIRITUALITY", "distributionMode": "PUBLIC",
			"testingInstructions": testing,
		},
		"apis": map[string]any{"custom": custom},
		"privacyAndCompliance": map[string]any{"allowsPurchases": false, "usesPersonalInfo": len(perms) > 0, "isChildDirected": false,
			"isExportCompliant": true, "containsAds": false, "usesHealthInfo": false, "locales": privacy},
		"events": map[string]any{"endpoint": ep, "subscriptions": []map[string]string{
			{"eventName": "SKILL_DISABLED"}, {"eventName": "SKILL_PERMISSION_ACCEPTED"}, {"eventName": "SKILL_PERMISSION_CHANGED"}}},
	}
	if len(permissions) > 0 {
		m["permissions"] = permissions
	}
	return map[string]any{"manifest": m}
}

var salatListing = map[string]listing{
	"en": {
		Name:    "MuslimSalat",
		Summary: "Prayer times from your local mosque's timetable, prayer reminders, Qibla, Ramadan and the adhan.",
		Description: "MuslimSalat gives you prayer times from your local mosque's own timetable wherever MuslimSalat.com knows one " +
			"(for example, London follows Regent's Park Mosque), and otherwise your country's usual calculation method. It always says whose times they are.\n\n" +
			"Ask:\n• \"When is Maghrib?\" or \"When is Fajr tomorrow?\"\n• \"What's the next prayer?\"\n• \"Prayer times\" for all of today's times\n" +
			"• \"Remind me at prayer times\": a reminder at each prayer (or the ones you choose), set from the timetable so it moves with the times every day, with Jumu'ah on Fridays and a suhoor reminder in Ramadan\n" +
			"• \"Which way is the Qibla?\"\n• \"When is iftar?\", \"When does suhoor end?\" and \"When is Ramadan?\"\n• \"What's the Islamic date?\"\n" +
			"• \"Play the adhan\" (Fajr has its own adhan)\n• \"Use Hanafi Asr\", or \"Use my local mosque\" to go back to the mosque's timetable\n\n" +
			"Tell it your city (\"my city is Manchester\"), or allow it to use your device's address: only the city is used. " +
			"Free, with no ads, from MuslimSalat.com. Source code: github.com/MuslimSalat/muslimsalat-alexa",
		Examples: []string{"Alexa, open Muslim Salat", "Alexa, ask Muslim Salat when is Maghrib", "Alexa, ask Muslim Salat to remind me at prayer times"},
		Keywords: []string{"prayer times", "salat", "salah", "namaz", "adhan", "azan", "athan", "islam", "muslim", "mosque", "qibla", "ramadan", "iftar", "suhoor", "hijri"},
	},
	"ar": {
		Name:    "مسلم صلاة",
		Summary: "مواقيت الصلاة حسب تقويم مسجدك المحلي، مع تذكير بالصلاة والقبلة ورمضان والأذان.",
		Description: "مسلم صلاة يعطيك مواقيت الصلاة حسب تقويم مسجدك المحلي حيث يعرفه موقع MuslimSalat.com، وإلا فحسب طريقة الحساب المعتمدة في بلدك، ويذكر دائماً مصدر المواقيت.\n\n" +
			"اسأل:\n• \"متى المغرب؟\" أو \"متى الفجر غداً؟\"\n• \"ما الصلاة القادمة؟\"\n• \"مواقيت الصلاة\"\n" +
			"• \"ذكرني بأوقات الصلاة\": تذكرة عند كل صلاة تتبع تغير المواقيت يوماً بيوم، مع الجمعة وتذكير السحور في رمضان\n" +
			"• \"أين القبلة؟\"\n• \"متى الإفطار؟\" و\"متى السحور؟\" و\"متى رمضان؟\"\n• \"ما التاريخ الهجري؟\"\n• \"شغل الأذان\" (للفجر أذانه الخاص)\n\n" +
			"قل اسم مدينتك (\"مدينتي الرياض\")، أو اسمح باستخدام عنوان الجهاز: تُستخدم المدينة فقط. مجاني وبدون إعلانات من MuslimSalat.com.",
		Examples: []string{"أليكسا، افتحي مسلم صلاة", "أليكسا، اسألي مسلم صلاة متى المغرب", "أليكسا، اطلبي من مسلم صلاة ذكرني بأوقات الصلاة"},
		Keywords: []string{"مواقيت الصلاة", "الصلاة", "الأذان", "القبلة", "رمضان", "الإفطار", "السحور", "التاريخ الهجري", "مسجد", "إسلام"},
	},
}

var quranListing = map[string]listing{
	"en": {
		Name:    "Global Quran",
		Summary: "Listen to the whole Quran by 20 well-known reciters, continue where you stopped, and hear the translation of any verse.",
		Description: "Global Quran recites any surah or verse of the Quran by the reciter you choose, among them Mishary Alafasy, Abdul Rahman al-Sudais, " +
			"Saud al-Shuraim, Mahmoud Khalil al-Husary, Abdul Basit, al-Minshawi, Maher al-Muaiqly and Saad al-Ghamdi.\n\n" +
			"Say:\n• \"Recite Surah Al-Mulk\" or \"Play surah number 36\"\n• \"Play Surah Al-Kahf from verse 10\"\n• \"Play Ayat al-Kursi\"\n" +
			"• \"Continue\": picks up exactly where you stopped, even days later\n• \"Use Sudais\" to change the reciter, \"Which reciters do you have?\"\n" +
			"• \"Translate Surah Al-Baqarah verse 255\": the verse recited, then Saheeh International's translation\n• \"Verse of the day\"\n" +
			"• Pause, resume, next, previous, start over and loop work as usual.\n\n" +
			"Recitation plays on into the next surah. Free, with no ads, from GlobalQuran.com. Source code: github.com/MuslimSalat/muslimsalat-alexa",
		Examples: []string{"Alexa, ask Global Quran to recite Surah Al-Mulk", "Alexa, ask Global Quran to continue", "Alexa, ask Global Quran for the verse of the day"},
		Keywords: []string{"quran", "koran", "qur'an", "recitation", "surah", "ayah", "islam", "muslim", "tilawat", "reciter", "sudais", "alafasy", "translation"},
	},
	"ar": {
		Name:    "القرآن العالمي",
		Summary: "استمع إلى القرآن الكريم كاملاً بأصوات عشرين قارئاً، وتابع من حيث توقفت، واسمع تفسير أي آية.",
		Description: "القرآن العالمي يتلو أي سورة أو آية بصوت القارئ الذي تختاره، ومنهم مشاري العفاسي وعبد الرحمن السديس وسعود الشريم ومحمود خليل الحصري وعبد الباسط والمنشاوي وماهر المعيقلي وسعد الغامدي.\n\n" +
			"قل:\n• \"اقرأ سورة الملك\"\n• \"شغل سورة الكهف من الآية العاشرة\"\n• \"شغل آية الكرسي\"\n• \"تابع\": يكمل من حيث توقفت\n• \"القارئ السديس\" لتغيير القارئ\n" +
			"• \"تفسير سورة البقرة الآية مئتين وخمسة وخمسين\": الآية بصوت القارئ ثم التفسير الميسر\n• \"آية اليوم\"\n\nمجاني وبدون إعلانات من GlobalQuran.com.",
		Examples: []string{"أليكسا، اطلبي من القرآن العالمي اقرأ سورة الملك", "أليكسا، اطلبي من القرآن العالمي تابع", "أليكسا، اسألي القرآن العالمي آية اليوم"},
		Keywords: []string{"القرآن", "القرآن الكريم", "تلاوة", "سورة", "آية", "قارئ", "تفسير", "السديس", "العفاسي"},
	},
}

const salatTesting = `Endpoint: https://alexa.muslimsalat.com/salat (Go service, source github.com/MuslimSalat/muslimsalat-alexa). No account linking.
1. "open muslim salat": with no place it asks for a city. Say "my city is London". Times for London follow Regent's Park Mosque; every answer names whose timetable it is.
2. "ask muslim salat when is Maghrib", "next prayer", "prayer times", "prayer times tomorrow", "which way is the qibla", "what's the Islamic date", "when is iftar" (outside Ramadan it gives the expected start of Ramadan and the first day's times).
3. Reminders: "ask muslim salat to remind me at prayer times". The user's request is their consent for the batch the skill describes: one reminder at each prayer (Fajr, Dhuhr, Asr, Maghrib, Isha; in Ramadan also suhoor) for the next 14 days. Prayer times change daily, so these are one-off reminders at each day's exact time, not a repeating reminder; the skill adds the following days whenever the user talks to it (Alexa allows creating reminders only in session), and the last reminder says how to renew. Without the reminders permission the skill asks for it by voice (Connections AskFor). "turn off reminders" deletes them. "remind me at fajr" adds one prayer.
4. "ask muslim salat to play the adhan" plays a 3.5-minute adhan in SSML (Fajr: "play the fajr adhan", 4 minutes).
5. The device address permission is optional: "use my device address". Only city, region and country are read.
6. "ask muslim salat to forget me" deletes everything the skill keeps for the user, including their reminders.`

const quranTesting = `Endpoint: https://alexa.muslimsalat.com/quran (Go service, source github.com/MuslimSalat/muslimsalat-alexa). No account linking. Audio: AudioPlayer, MP3 from https://audio.globalquran.com.
1. "ask global quran to recite surah al mulk" plays the whole surah (Mishary Alafasy by default), then continues into the next surah.
2. "ask global quran to play surah yasin from verse 10" plays ayah by ayah. "ask global quran to play ayat al kursi".
3. Pause ("Alexa, pause"/"stop"), then "Alexa, resume" or later "ask global quran to continue" resumes at the same point. Next/Previous move by surah (or ayah when playing ayah by ayah). Start over, repeat and loop on/off work; shuffle says it is not available.
4. "ask global quran to use sudais", "which reciters do you have".
5. "ask global quran to translate surah al baqarah verse 255" and "verse of the day": the verse is recited (an SSML clip) and the translation is read. The Arabic Quran text itself is never read by text-to-speech: Arabic-locale users get the recitation and al-Muyassar's explanation.
6. "ask global quran to forget me" deletes the saved reciter and position.`

func write(path string, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("wrote", path)
}

func main() {
	for _, loc := range allLocales {
		ar := strings.HasPrefix(loc, "ar")
		write(filepath.Join("salat", "skill-package", "interactionModels", "custom", loc+".json"), salatModel(ar))
		write(filepath.Join("quran", "skill-package", "interactionModels", "custom", loc+".json"), quranModel(ar))
	}
	write(filepath.Join("salat", "skill-package", "skill.json"),
		manifest("/salat", "salat", []string{"alexa::alerts:reminders:skill:readwrite", "read::alexa:device:all:address"}, false, salatTesting, salatListing))
	write(filepath.Join("quran", "skill-package", "skill.json"), manifest("/quran", "quran", nil, true, quranTesting, quranListing))
}
