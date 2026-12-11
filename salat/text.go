package salat

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
)

// The skill speaks English and Arabic. Every sentence is here, by language; "%s" values are already SSML-safe.
var texts = map[string]map[string]string{
	"en": {
		"welcome":        "As-salamu alaykum. ",
		"welcome_first":  "As-salamu alaykum, welcome to MuslimSalat, prayer times from your local mosque's timetable. ",
		"ask_city":       "Which city are you in? For example, say: my city is London. Or allow MuslimSalat to use your device's address in the Alexa app.",
		"ask_city_short": "Which city are you in? For example, say: my city is London.",
		"help":           "You can ask: when is Maghrib, what's the next prayer, today's prayer times, which way is the Qibla, when is iftar, or what's the Islamic date. Say: remind me at prayer times, to get a reminder at each prayer, or: play the adhan. To change your city, say: my city is, and the city. What would you like?",
		"reprompt":       "What would you like to know? For example: when is the next prayer?",
		"bye":            "As-salamu alaykum.",
		"fallback":       "Sorry, I didn't get that. You can ask: when is the next prayer, or say help.",
		"not_found":      "I couldn't find %s. Try a larger city nearby, or add the country, for example: my city is Springfield, Illinois.",
		"api_down":       "Sorry, I can't reach MuslimSalat right now. Please try again in a minute.",
		"source":         " Times from %s.",
		"prayer_at":      "%s in %s is at %s, in %s.",
		"prayer_was":     "%s in %s was at %s today. Tomorrow it's at %s.",
		"prayer_on":      "On %s, %s in %s is at %s.",
		"next":           "The next prayer in %s is %s at %s, in %s.",
		"next_short":     "The next prayer is %s at %s, in %s.",
		"today":          "Prayer times in %s today: %s.",
		"on_day":         "Prayer times in %s on %s: %s.",
		"no_day":         "I don't have times for that day. Try today or tomorrow.",
		"qibla":          "From %s, the Qibla is %d degrees from true north, roughly %s. The Kaaba is about %s away.",
		"hijri":          "Today in %s is %s.",
		"ramadan_today":  "Today is day %d of Ramadan in %s. Iftar is at Maghrib, %s.",
		"ramadan_done":   " Iftar was at %s today; tomorrow it's at %s.",
		"suhoor_ends":    "In %s, suhoor ends at Fajr, %s %s. Imsak, the precautionary time to stop eating, is %s.",
		"iftar_at":       "In %s, iftar is at Maghrib, %s %s.",
		"ramadan_coming": "Ramadan %d is expected to begin on %s, depending on the moon sighting, %s from now. On the first day in %s, suhoor ends at Fajr, %s, and iftar is at %s.",
		"ramadan_nodata": "I don't have next Ramadan's times yet. Please ask again closer to Ramadan.",
		"today_word":     "today",
		"tomorrow_word":  "tomorrow",
		"city_set":       "Got it: %s.%s",
		"city_is":        "Your city is %s.%s To change it, say: my city is, and the city.",
		"address_card":   "I've sent a card to your Alexa app: allow MuslimSalat to use your device's address there. Or just tell me your city, for example: my city is London.",
		"address_empty":  "Your device has no address set in the Alexa app. Tell me your city instead, for example: my city is London.",
		"asr_set":        "From now on, Asr follows the %s time.",
		"asr_standard":   "standard (Shafi'i, Maliki and Hanbali)",
		"asr_hanafi":     "Hanafi",
		"local_set":      "Done. Your times follow your local mosque's timetable again, including its Asr.",
		"rem_ask":        "To remind you at prayer times, MuslimSalat needs permission to set reminders.",
		"rem_denied":     "Okay, no reminders. If you change your mind, allow reminders for MuslimSalat in the Alexa app, then say: remind me at prayer times.",
		"rem_set":        "Done. I'll remind you at %s in %s. The next one is %s at %s.",
		"rem_ahead":      " They're set two weeks ahead, and each time you talk to MuslimSalat I add the days after. If you don't, the last reminder tells you to renew them.",
		"rem_adhan":      " Alexa reminders can't play the adhan, but you can say: Alexa, ask MuslimSalat to play the adhan.",
		"rem_off":        "Done. Prayer reminders are off.",
		"forgotten":      "Done. I've deleted your city, your choices and your prayer reminders. Nothing about you is kept.",
		"rem_none":       "You don't have prayer reminders. Say: remind me at prayer times, to turn them on.",
		"rem_status":     "Reminders are on for %s in %s. The next one is %s at %s.",
		"rem_failed":     "Sorry, Alexa didn't let me set the reminders just now. Please try again later.",
		"rem_text":       "It's time for %s in %s.",
		"rem_text_last":  " These are your last MuslimSalat reminders: to renew them, say: Alexa, open MuslimSalat.",
		"rem_text_iftar": "It's time for iftar and Maghrib in %s.",
		"rem_text_suhur": "Suhoor ends in 30 minutes in %s. Imsak is at %s, and Fajr at %s.",
		"all_prayers":    "every prayer",
		"adhan_card":     "Adhan",
		"card_title":     "MuslimSalat",
		"and":            " and ",
		"hour":           "hour", "hours": "hours", "minute": "minute", "minutes": "minutes",
		"less_minute": "less than a minute",
		"km":          "%s kilometres", "mi": "%s miles",
	},
	"ar": {
		"welcome":        "السلام عليكم. ",
		"welcome_first":  "السلام عليكم، أهلاً بك في مسلم صلاة، مواقيت الصلاة حسب تقويم مسجدك المحلي. ",
		"ask_city":       "في أي مدينة أنت؟ قل مثلاً: مدينتي الرياض. أو اسمح لمسلم صلاة باستخدام عنوان جهازك من تطبيق أليكسا.",
		"ask_city_short": "في أي مدينة أنت؟ قل مثلاً: مدينتي الرياض.",
		"help":           "يمكنك أن تسأل: متى المغرب، ما الصلاة القادمة، مواقيت اليوم، أين القبلة، متى الإفطار، أو ما التاريخ الهجري. قل: ذكرني بأوقات الصلاة، لتصلك تذكرة عند كل صلاة، أو: شغل الأذان. ولتغيير مدينتك قل: مدينتي، ثم اسم المدينة. ماذا تريد؟",
		"reprompt":       "ماذا تريد أن تعرف؟ مثلاً: متى الصلاة القادمة؟",
		"bye":            "في أمان الله.",
		"fallback":       "عذراً، لم أفهم. يمكنك أن تسأل: متى الصلاة القادمة، أو قل: مساعدة.",
		"not_found":      "لم أجد %s. جرّب مدينة أكبر قريبة، أو أضف اسم الدولة.",
		"api_down":       "عذراً، لا أستطيع الوصول إلى مسلم صلاة الآن. حاول مرة أخرى بعد دقيقة.",
		"source":         " المواقيت حسب %s.",
		"prayer_at":      "%s في %s الساعة %s، بعد %s.",
		"prayer_was":     "كان %s في %s اليوم الساعة %s. وغداً الساعة %s.",
		"prayer_on":      "يوم %s، %s في %s الساعة %s.",
		"next":           "الصلاة القادمة في %s هي %s الساعة %s، بعد %s.",
		"next_short":     "الصلاة القادمة %s الساعة %s، بعد %s.",
		"today":          "مواقيت الصلاة في %s اليوم: %s.",
		"on_day":         "مواقيت الصلاة في %s يوم %s: %s.",
		"no_day":         "ليست عندي مواقيت ذلك اليوم. جرّب اليوم أو غداً.",
		"qibla":          "من %s، القبلة على %d درجة من الشمال الحقيقي، تقريباً نحو %s. والكعبة على بعد %s تقريباً.",
		"hijri":          "اليوم في %s هو %s.",
		"ramadan_today":  "اليوم هو يوم %d من رمضان في %s. والإفطار عند المغرب، الساعة %s.",
		"ramadan_done":   " كان الإفطار اليوم الساعة %s، وغداً الساعة %s.",
		"suhoor_ends":    "في %s، ينتهي السحور بأذان الفجر، الساعة %s %s. والإمساك احتياطاً الساعة %s.",
		"iftar_at":       "في %s، الإفطار عند المغرب، الساعة %s %s.",
		"ramadan_coming": "يُتوقع أن يبدأ رمضان %d يوم %s، حسب رؤية الهلال، بعد %s. وفي أول يوم في %s، ينتهي السحور بالفجر الساعة %s، والإفطار الساعة %s.",
		"ramadan_nodata": "ليست عندي مواقيت رمضان القادم بعد. اسأل مرة أخرى عندما يقترب رمضان.",
		"today_word":     "اليوم",
		"tomorrow_word":  "غداً",
		"city_set":       "حسناً: %s.%s",
		"city_is":        "مدينتك %s.%s ولتغييرها قل: مدينتي، ثم اسم المدينة.",
		"address_card":   "أرسلت بطاقة إلى تطبيق أليكسا: اسمح فيها لمسلم صلاة باستخدام عنوان جهازك. أو قل اسم مدينتك، مثلاً: مدينتي الرياض.",
		"address_empty":  "لا يوجد عنوان لجهازك في تطبيق أليكسا. قل اسم مدينتك بدلاً من ذلك، مثلاً: مدينتي الرياض.",
		"asr_set":        "من الآن، العصر حسب التوقيت %s.",
		"asr_standard":   "الجمهور (الشافعي والمالكي والحنبلي)",
		"asr_hanafi":     "الحنفي",
		"local_set":      "تم. مواقيتك تتبع تقويم مسجدك المحلي من جديد، ومنها العصر.",
		"rem_ask":        "ليذكرك مسلم صلاة بأوقات الصلاة، يحتاج إلى إذن بضبط التذكيرات.",
		"rem_denied":     "حسناً، بدون تذكيرات. إن غيرت رأيك فاسمح بالتذكيرات لمسلم صلاة من تطبيق أليكسا، ثم قل: ذكرني بأوقات الصلاة.",
		"rem_set":        "تم. سأذكرك عند %s في %s. والتذكرة القادمة %s الساعة %s.",
		"rem_ahead":      " التذكيرات مضبوطة لأسبوعين، وكلما تحدثت إلى مسلم صلاة أضفت الأيام التالية. وإن لم تفعل، فآخر تذكرة تنبهك لتجديدها.",
		"rem_adhan":      " تذكيرات أليكسا لا تشغل الأذان، لكن يمكنك أن تقول: أليكسا، اطلبي من مسلم صلاة تشغيل الأذان.",
		"rem_off":        "تم. أوقفت تذكيرات الصلاة.",
		"forgotten":      "تم. حذفت مدينتك واختياراتك وتذكيرات الصلاة. لم يعد محفوظاً عنك شيء.",
		"rem_none":       "ليست عندك تذكيرات صلاة. قل: ذكرني بأوقات الصلاة، لتفعيلها.",
		"rem_status":     "التذكيرات مفعّلة عند %s في %s. والقادمة %s الساعة %s.",
		"rem_failed":     "عذراً، لم تسمح أليكسا بضبط التذكيرات الآن. حاول لاحقاً.",
		"rem_text":       "حان موعد صلاة %s في %s.",
		"rem_text_last":  " هذه آخر تذكيرات مسلم صلاة: لتجديدها قل: أليكسا، افتحي مسلم صلاة.",
		"rem_text_iftar": "حان موعد الإفطار وصلاة المغرب في %s.",
		"rem_text_suhur": "بقي نصف ساعة على نهاية السحور في %s. الإمساك الساعة %s، والفجر الساعة %s.",
		"all_prayers":    "كل صلاة",
		"adhan_card":     "الأذان",
		"card_title":     "مسلم صلاة",
		"and":            " و",
		"less_minute":    "أقل من دقيقة",
		"km":             "%s كيلومتر", "mi": "%s ميل",
	},
}

var prayerNames = map[string]map[string]string{
	"en": {prayer.Fajr: "Fajr", prayer.Sunrise: "sunrise", prayer.Dhuhr: "Dhuhr", prayer.Asr: "Asr", prayer.Maghrib: "Maghrib",
		prayer.Isha: "Isha", "jumuah": "Jumu'ah", "suhoor": "the end of suhoor", "iftar": "iftar"},
	"ar": {prayer.Fajr: "الفجر", prayer.Sunrise: "الشروق", prayer.Dhuhr: "الظهر", prayer.Asr: "العصر", prayer.Maghrib: "المغرب",
		prayer.Isha: "العشاء", "jumuah": "الجمعة", "suhoor": "نهاية السحور", "iftar": "الإفطار"},
}

// spoken names that English voices say better than the spelling (cards keep the spelling)
var spokenEN = map[string]string{"Dhuhr": `<sub alias="Zuhr">Dhuhr</sub>`, "Jumu'ah": `<sub alias="Jummah">Jumu'ah</sub>`}

var hijriMonths = map[string][]string{
	"en": {"Muharram", "Safar", "Rabi al-Awwal", "Rabi al-Thani", "Jumada al-Ula", "Jumada al-Akhirah", "Rajab", "Sha'ban", "Ramadan", "Shawwal", "Dhul Qa'dah", "Dhul Hijjah"},
	"ar": {"محرم", "صفر", "ربيع الأول", "ربيع الآخر", "جمادى الأولى", "جمادى الآخرة", "رجب", "شعبان", "رمضان", "شوال", "ذو القعدة", "ذو الحجة"},
}

var arWeekdays = []string{"الأحد", "الاثنين", "الثلاثاء", "الأربعاء", "الخميس", "الجمعة", "السبت"}
var arMonths = []string{"يناير", "فبراير", "مارس", "أبريل", "مايو", "يونيو", "يوليو", "أغسطس", "سبتمبر", "أكتوبر", "نوفمبر", "ديسمبر"}

var compassEN = map[string]string{"N": "north", "NNE": "north-northeast", "NE": "northeast", "ENE": "east-northeast", "E": "east",
	"ESE": "east-southeast", "SE": "southeast", "SSE": "south-southeast", "S": "south", "SSW": "south-southwest", "SW": "southwest",
	"WSW": "west-southwest", "W": "west", "WNW": "west-northwest", "NW": "northwest", "NNW": "north-northwest"}
var compassAR = map[string]string{"N": "الشمال", "NNE": "الشمال الشمالي الشرقي", "NE": "الشمال الشرقي", "ENE": "الشرق الشمالي الشرقي", "E": "الشرق",
	"ESE": "الشرق الجنوبي الشرقي", "SE": "الجنوب الشرقي", "SSE": "الجنوب الجنوبي الشرقي", "S": "الجنوب", "SSW": "الجنوب الجنوبي الغربي", "SW": "الجنوب الغربي",
	"WSW": "الغرب الجنوبي الغربي", "W": "الغرب", "WNW": "الغرب الشمالي الغربي", "NW": "الشمال الغربي", "NNW": "الشمال الشمالي الغربي"}

// lang is the language the skill answers in: Arabic for ar-*, else English.
func lang(locale string) string {
	if strings.HasPrefix(strings.ToLower(locale), "ar") {
		return "ar"
	}
	return "en"
}

func t(l, key string, args ...any) string {
	s, ok := texts[l][key]
	if !ok {
		s = texts["en"][key]
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// prayerName is the spoken name of a prayer (SSML).
func prayerName(l, p string) string {
	n := prayerNames[l][p]
	if n == "" {
		n = p
	}
	if l == "en" {
		if s, ok := spokenEN[n]; ok {
			return s
		}
	}
	return n
}

// labelFor is a prayer's name on a given day: Jumu'ah for Dhuhr on Friday.
func labelFor(l, p string, day time.Time) string {
	if p == prayer.Dhuhr && day.Weekday() == time.Friday {
		return prayerName(l, "jumuah")
	}
	return prayerName(l, p)
}

// clock speaks a time at the place.
func clock(l string, at time.Time) string {
	if l == "ar" {
		h := at.Hour() % 12
		if h == 0 {
			h = 12
		}
		suffix := "صباحاً"
		if at.Hour() >= 12 {
			suffix = "مساءً"
		}
		return fmt.Sprintf("%d:%02d %s", h, at.Minute(), suffix)
	}
	return at.Format("3:04 PM")
}

// duration speaks how long until something: "2 hours and 5 minutes".
func duration(l string, d time.Duration) string {
	m := int(math.Ceil(d.Minutes()))
	if d < time.Minute {
		return t(l, "less_minute")
	}
	h, m := m/60, m%60
	var parts []string
	if l == "ar" {
		if h > 0 {
			parts = append(parts, arCount(h, "ساعة", "ساعتين", "ساعات"))
		}
		if m > 0 {
			parts = append(parts, arCount(m, "دقيقة", "دقيقتين", "دقائق"))
		}
		return strings.Join(parts, " و")
	}
	if h > 0 {
		parts = append(parts, plural(h, "hour", "hours"))
	}
	if m > 0 {
		parts = append(parts, plural(m, "minute", "minutes"))
	}
	return strings.Join(parts, " and ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// arCount follows Arabic number agreement: 1 ساعة، 2 ساعتين، 3-10 ساعات، 11+ ساعة.
func arCount(n int, one, two, few string) string {
	switch {
	case n == 1:
		return one
	case n == 2:
		return two
	case n%100 >= 3 && n%100 <= 10:
		return fmt.Sprintf("%d %s", n, few)
	}
	return fmt.Sprintf("%d %s", n, one)
}

// list joins items: "A, B and C" / "A، B وC".
func list(l string, items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	sep := ", "
	if l == "ar" {
		sep = "، "
	}
	return strings.Join(items[:len(items)-1], sep) + t(l, "and") + items[len(items)-1]
}

// dayName speaks a date: "Saturday, December 12" / "السبت 12 ديسمبر".
func dayName(l string, d time.Time) string {
	if l == "ar" {
		return fmt.Sprintf("%s %d %s", arWeekdays[d.Weekday()], d.Day(), arMonths[d.Month()-1])
	}
	return d.Format("Monday, January 2")
}

func hijriText(l string, h prayer.Hijri) string {
	if !h.OK() {
		return ""
	}
	if l == "ar" {
		return fmt.Sprintf("%d %s %d هـ", h.Day, hijriMonths["ar"][h.Month-1], h.Year)
	}
	return fmt.Sprintf("%d %s %d AH", h.Day, hijriMonths["en"][h.Month-1], h.Year)
}

func distance(l, locale string, km float64) string {
	if locale == "en-US" {
		return t(l, "mi", thousands(km*0.621371))
	}
	return t(l, "km", thousands(km))
}

func thousands(v float64) string {
	n := int(math.Round(v/10) * 10)
	s := fmt.Sprint(n)
	var out []byte
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, byte(c))
	}
	return string(out)
}

func compass(l string, bearing float64) string {
	p := prayer.CompassPoint(bearing)
	if l == "ar" {
		return compassAR[p]
	}
	return compassEN[p]
}

// placeName is how a place is spoken: the city the API matched, SSML-escaped.
func placeName(info prayer.Info) string {
	n := info.City
	if n == "" {
		n = info.Name
	}
	return alexa.Escape(n)
}
