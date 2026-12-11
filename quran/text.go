package quranskill

import (
	"fmt"
	"strings"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
)

var texts = map[string]map[string]string{
	"en": {
		"welcome":       "As-salamu alaykum, welcome to Global Quran. ",
		"welcome_back":  "As-salamu alaykum. Last time you were listening to %s. Say: continue, to pick up where you stopped. Or ask for any surah. ",
		"help":          "You can say: recite Surah Al-Mulk, play Surah Yasin from verse 10, or play Ayat al-Kursi. Say: use Sudais, to change the reciter, or: which reciters do you have. You can also ask for the translation of a verse, for example: translate Surah Al-Baqarah verse 255, or say: verse of the day. Which surah would you like?",
		"reprompt":      "Which surah would you like? For example: recite Surah Al-Kahf.",
		"bye":           "As-salamu alaykum.",
		"fallback":      "Sorry, I didn't get that. You can say: recite Surah Al-Mulk, or: help.",
		"which_surah":   "Which surah? For example: recite Surah Ar-Rahman, or: surah number 36.",
		"no_surah":      "There are 114 surahs. Which one would you like? For example: surah number 67.",
		"no_ayah":       "%s has %d verses. Which verse would you like?",
		"playing":       "%s, recited by %s.",
		"playing_from":  "%s from verse %d, recited by %s.",
		"surah_only":    "%s recites whole surahs only, so here is %s from the beginning.",
		"no_audio":      "Sorry, this device can't play long audio. Try on an Echo or in the Alexa app.",
		"nothing":       "There's nothing to continue yet. Which surah would you like? For example: recite Surah Al-Mulk.",
		"reciter_set":   "From now on, %s recites.",
		"reciter_which": "Which reciter? For example: use Sudais, or: use Mishary Alafasy.",
		"reciter_list":  "The reciters are: %s. Say, for example: use %s.",
		"now_playing":   "This is %s, recited by %s.",
		"not_playing":   "Nothing is playing right now.",
		"loop_on":       "Okay, I'll repeat this surah.",
		"loop_off":      "Okay, no more repeating. Recitation goes on to the next surah.",
		"shuffle":       "Shuffle isn't available: the Quran is recited in order.",
		"translation":   "%s, verse %d.%s In the translation of %s: %s",
		"votd":          "Today's verse is from %s, verse %d.%s In the translation of %s: %s",
		"api_down":      "Sorry, I can't reach Global Quran right now. Please try again in a minute.",
		"surah":         "Surah %s",
		"card_title":    "Global Quran",
		"and":           " and ",
		"end":           "That was the end of the Quran. Sadaqallahul azim.",
		"forgotten":     "Done. I've deleted your reciter and where you stopped listening. Nothing about you is kept.",
	},
	"ar": {
		"welcome":       "السلام عليكم، أهلاً بك في القرآن العالمي. ",
		"welcome_back":  "السلام عليكم. آخر مرة كنت تستمع إلى %s. قل: تابع، لتكمل من حيث توقفت. أو اطلب أي سورة. ",
		"help":          "يمكنك أن تقول: اقرأ سورة الملك، أو شغل سورة يس من الآية العاشرة، أو شغل آية الكرسي. ولتغيير القارئ قل: القارئ السديس، أو: من القراء. ويمكنك أن تطلب تفسير آية، مثلاً: تفسير سورة البقرة الآية مئتين وخمسة وخمسين، أو قل: آية اليوم. أي سورة تريد؟",
		"reprompt":      "أي سورة تريد؟ مثلاً: اقرأ سورة الكهف.",
		"bye":           "في أمان الله.",
		"fallback":      "عذراً، لم أفهم. يمكنك أن تقول: اقرأ سورة الملك، أو: مساعدة.",
		"which_surah":   "أي سورة؟ مثلاً: اقرأ سورة الرحمن، أو: السورة رقم ستة وثلاثين.",
		"no_surah":      "في القرآن مئة وأربع عشرة سورة. أيها تريد؟",
		"no_ayah":       "%s فيها %d آية. أي آية تريد؟",
		"playing":       "%s، بصوت %s.",
		"playing_from":  "%s من الآية %d، بصوت %s.",
		"surah_only":    "تسجيلات %s سور كاملة فقط، فهذه %s من أولها.",
		"no_audio":      "عذراً، هذا الجهاز لا يشغل التسجيلات الطويلة. جرّب على جهاز إيكو أو في تطبيق أليكسا.",
		"nothing":       "لا يوجد ما أتابعه بعد. أي سورة تريد؟ مثلاً: اقرأ سورة الملك.",
		"reciter_set":   "من الآن، القارئ %s.",
		"reciter_which": "أي قارئ؟ مثلاً: القارئ السديس، أو: القارئ مشاري العفاسي.",
		"reciter_list":  "القراء هم: %s. قل مثلاً: القارئ %s.",
		"now_playing":   "هذه %s، بصوت %s.",
		"not_playing":   "لا شيء يُشغَّل الآن.",
		"loop_on":       "حسناً، سأكرر هذه السورة.",
		"loop_off":      "حسناً، بدون تكرار. تستمر التلاوة إلى السورة التالية.",
		"shuffle":       "الترتيب العشوائي غير متاح: القرآن يُتلى بترتيبه.",
		"translation":   "%s، الآية %d.%s وفي %s: %s",
		"votd":          "آية اليوم من %s، الآية %d.%s وفي %s: %s",
		"api_down":      "عذراً، لا أستطيع الوصول إلى القرآن العالمي الآن. حاول مرة أخرى بعد دقيقة.",
		"surah":         "سورة %s",
		"card_title":    "القرآن العالمي",
		"and":           " و",
		"end":           "انتهت التلاوة إلى آخر المصحف. صدق الله العظيم.",
		"forgotten":     "تم. حذفت القارئ الذي اخترته وموضع توقفك. لم يعد محفوظاً عنك شيء.",
	},
}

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

// surahName is "Surah Al-Mulk" / "سورة الملك", SSML-safe.
func surahName(l string, s SurahInfo) string {
	if l == "ar" {
		return t(l, "surah", s.Arabic)
	}
	return t(l, "surah", alexa.Escape(s.English))
}

func reciterName(l string, id string, fallback string) string {
	if r, ok := ReciterByID(id); ok {
		if l == "ar" {
			return r.Arabic
		}
		return alexa.Escape(r.English)
	}
	return alexa.Escape(fallback)
}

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
