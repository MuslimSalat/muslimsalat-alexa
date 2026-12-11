package quranskill

// SurahInfo is one surah (surahs_gen.go has all 114).
type SurahInfo struct {
	Number      int
	English     string // "Al-Mulk"
	Arabic      string // "الملك"
	Translation string // "The Sovereignty"
	Ayahs       int
	StartAyah   int // global number of the first ayah (1…6236)
	SpokenEN    []string
	SpokenAR    []string
}

// ReciterInfo is a reciter the skill offers by voice. The id is Global Quran's; whether a reciter has whole-surah
// files, ayah files or both comes from the API's list at run time.
type ReciterInfo struct {
	ID       string
	English  string
	Arabic   string
	SpokenEN []string
	SpokenAR []string
}

// DefaultReciter has both whole-surah and ayah-by-ayah recordings.
const DefaultReciter = "ar.alafasy"

// Reciters are the best-known reciters Global Quran has (ids checked against /v2/list/recitor on 11 Dec 2026).
var Reciters = []ReciterInfo{
	{"ar.alafasy", "Mishary Rashid Alafasy", "مشاري راشد العفاسي", []string{"mishary", "mishary alafasy", "alafasy", "afasy", "al afasy", "mishary rashid", "mishari"}, []string{"العفاسي", "مشاري", "مشاري العفاسي"}},
	{"ar.abdurrahmaansudais", "Abdul Rahman al-Sudais", "عبد الرحمن السديس", []string{"sudais", "al sudais", "abdul rahman al sudais", "abdurrahman sudais", "sudays"}, []string{"السديس", "عبد الرحمن السديس"}},
	{"ar.saoodshuraym", "Saud al-Shuraim", "سعود الشريم", []string{"shuraim", "shuraym", "saud al shuraim", "saud shuraim", "saood shuraym"}, []string{"الشريم", "سعود الشريم"}},
	{"ar.husary", "Mahmoud Khalil al-Husary", "محمود خليل الحصري", []string{"husary", "al husary", "hussary", "mahmoud khalil al husary", "husari"}, []string{"الحصري", "محمود خليل الحصري"}},
	{"ar.abdulbasitmurattal", "Abdul Basit Abdul Samad", "عبد الباسط عبد الصمد", []string{"abdul basit", "abdulbasit", "abdul basit abdul samad", "abdul baset"}, []string{"عبد الباسط", "عبد الباسط عبد الصمد"}},
	{"ar.abdulbasitmujawwad", "Abdul Basit Abdul Samad (mujawwad)", "عبد الباسط عبد الصمد (مجوّد)", []string{"abdul basit mujawwad", "abdul basit tajweed", "mujawwad"}, []string{"عبد الباسط مجود", "المجود"}},
	{"ar.minshawi", "Muhammad Siddiq al-Minshawi", "محمد صديق المنشاوي", []string{"minshawi", "al minshawi", "muhammad siddiq al minshawi", "minshawy"}, []string{"المنشاوي", "محمد صديق المنشاوي"}},
	{"ar.mahermuaiqly", "Maher al-Muaiqly", "ماهر المعيقلي", []string{"maher", "maher al muaiqly", "muaiqly", "maher al mueaqly", "maher muaiqly"}, []string{"ماهر المعيقلي", "المعيقلي"}},
	{"ar.ghamadi", "Saad al-Ghamdi", "سعد الغامدي", []string{"ghamdi", "al ghamdi", "saad al ghamdi", "saad ghamadi", "ghamadi"}, []string{"الغامدي", "سعد الغامدي"}},
	{"ar.shaatree", "Abu Bakr al-Shatri", "أبو بكر الشاطري", []string{"shatri", "al shatri", "abu bakr al shatri", "shaatree"}, []string{"الشاطري", "أبو بكر الشاطري"}},
	{"ar.ahmedajamy", "Ahmed al-Ajamy", "أحمد بن علي العجمي", []string{"ajamy", "al ajamy", "ahmed al ajamy", "ajmi", "ahmed al ajmi"}, []string{"العجمي", "أحمد العجمي"}},
	{"ar.yasserdussary", "Yasser al-Dosari", "ياسر الدوسري", []string{"yasser al dosari", "dosari", "dossary", "yasser dossary", "yasser"}, []string{"ياسر الدوسري", "الدوسري"}},
	{"ar.nasseralqatami", "Nasser al-Qatami", "ناصر القطامي", []string{"qatami", "nasser al qatami", "al qatami"}, []string{"القطامي", "ناصر القطامي"}},
	{"ar.hudhaify", "Ali al-Hudhaify", "علي بن عبد الرحمن الحذيفي", []string{"hudhaify", "huthaifi", "al hudhaifi", "ali al hudhaify"}, []string{"الحذيفي", "علي الحذيفي"}},
	{"ar.muhammadayyoub", "Muhammad Ayyub", "محمد أيوب", []string{"muhammad ayyub", "ayyub", "ayyoub", "mohammed ayub"}, []string{"محمد أيوب"}},
	{"ar.abdullahbasfar", "Abdullah Basfar", "عبد الله بصفر", []string{"basfar", "abdullah basfar"}, []string{"بصفر", "عبد الله بصفر"}},
	{"ar.hanirifai", "Hani ar-Rifai", "هاني الرفاعي", []string{"hani rifai", "rifai", "hani ar rifai"}, []string{"هاني الرفاعي", "الرفاعي"}},
	{"ar.faresabbad", "Fares Abbad", "فارس عباد", []string{"fares abbad", "abbad", "faris abbad"}, []string{"فارس عباد"}},
	{"ar.muhammadjibreel", "Muhammad Jibreel", "محمد جبريل", []string{"jibreel", "muhammad jibreel", "jibril"}, []string{"محمد جبريل", "جبريل"}},
	{"ar.alijaber", "Ali Jaber", "علي جابر", []string{"ali jaber", "jaber"}, []string{"علي جابر"}},
}

// ReciterByID finds a curated reciter.
func ReciterByID(id string) (ReciterInfo, bool) {
	for _, r := range Reciters {
		if r.ID == id {
			return r, true
		}
	}
	return ReciterInfo{}, false
}

// Passage is a well-known passage people ask for by name.
type Passage struct {
	ID       string // "2:255"
	Surah    int
	Ayah     int
	SpokenEN []string
	SpokenAR []string
}

var Passages = []Passage{
	{"2:255", 2, 255, []string{"ayat al kursi", "ayatul kursi", "ayat ul kursi", "ayah al kursi", "the throne verse", "the verse of the throne", "kursi"}, []string{"آية الكرسي"}},
	{"2:285", 2, 285, []string{"the last two verses of al baqarah", "the last verses of baqarah", "amana rasul", "aamanar rasool", "the end of surah baqarah"}, []string{"خواتيم البقرة", "آمن الرسول", "آخر آيتين من البقرة"}},
	{"59:22", 59, 22, []string{"the last verses of al hashr", "huwallahulladhi", "the end of surah hashr"}, []string{"خواتيم الحشر", "هو الله الذي لا إله إلا هو"}},
	{"24:35", 24, 35, []string{"the light verse", "ayat an nur", "the verse of light"}, []string{"آية النور"}},
	{"3:190", 3, 190, []string{"the last verses of al imran", "inna fi khalqis samawati"}, []string{"خواتيم آل عمران", "إن في خلق السماوات والأرض"}},
}

func PassageByID(id string) (Passage, bool) {
	for _, p := range Passages {
		if p.ID == id {
			return p, true
		}
	}
	return Passage{}, false
}

// SurahByNumber returns surah n (1…114).
func SurahByNumber(n int) (SurahInfo, bool) {
	if n < 1 || n > len(Surahs) {
		return SurahInfo{}, false
	}
	return Surahs[n-1], true
}

// Translations are read aloud after the recitation: a translation in English, and in Arabic the explanation of
// al-Muyassar (the Quran's own Arabic text is never read by a synthetic voice: it is recited).
var Translations = map[string]struct{ Edition, Name string }{
	"en": {"en.sahih", "Saheeh International"},
	"ar": {"ar.muyassar", "التفسير الميسر"},
}
