# MuslimSalat and Global Quran for Alexa

Two separate Alexa skills, served by one Go service at **https://alexa.muslimsalat.com**:

| Skill | Invocation | Endpoint | Skill id |
|---|---|---|---|
| **MuslimSalat**: prayer times from the local mosque's timetable, reminders at prayer times, Qibla, Ramadan, Hijri date, the adhan | "muslim salat" · ar: "مسلم صلاة" | `POST /salat` | `amzn1.ask.skill.eacebb4f-a8f3-46a0-8c27-f23cbf9c5a9a` |
| **Global Quran**: recite any surah or ayah by 20 reciters, continue where you stopped, translation of a verse, verse of the day | "global quran" · ar: "القرآن العالمي" | `POST /quran` | `amzn1.ask.skill.4688a511-d54f-4674-b04c-1b08ef6b5834` |

Locales: en-US, en-GB, en-CA, en-AU, en-IN (one English model, kept in sync), and ar-SA.
Pages on the same host: [home](https://alexa.muslimsalat.com), [privacy](https://alexa.muslimsalat.com/privacy), [terms](https://alexa.muslimsalat.com/terms).

```
Alexa ──HTTPS (signed)──▶ alexa.muslimsalat.com/salat ──▶ salat/  ──▶ cache (SQLite) ──▶ muslimsalat.com v5 API
                         alexa.muslimsalat.com/quran ──▶ quran/  ──▶ cache          ──▶ api.globalquran.com
                                                                    AudioPlayer / SSML ◀── audio.globalquran.com (+ ffmpeg clips)
salat/ ──Reminders API──▶ the user's Alexa reminders (one-off, 14 days ahead, topped up on every visit)
```

## What you can say

**MuslimSalat**

- "Alexa, ask Muslim Salat when is Maghrib" (also "…Fajr tomorrow", "…Asr in Leeds"), "what's the next prayer", "prayer times", "prayer times on Friday"
- "…to remind me at prayer times" (or "…remind me at Fajr", "…turn off reminders", "…what reminders do I have")
- "…which way is the Qibla", "…what's the Islamic date", "…when is iftar", "…when does suhoor end", "…when is Ramadan"
- "…to play the adhan" / "…play the Fajr adhan"
- "…my city is Manchester", "…use my device address", "…use Hanafi Asr", "…use my local mosque", "…forget me"

**Global Quran**

- "Alexa, ask Global Quran to recite Surah Al-Mulk" / "…play surah number 36" / "…play Surah Al-Kahf from verse 10" / "…play Ayat al-Kursi"
- "…continue" (exactly where you stopped, days later), "Alexa, pause / resume / next / previous / start over / loop on"
- "…use Sudais", "…which reciters do you have", "…what surah is this"
- "…translate Surah Al-Baqarah verse 255" (the verse recited, then Saheeh International), "…verse of the day", "…forget me"

## Research (December 2026)

Sources and the full notes, with what is confirmed and what is not, are in the session notes; the decisions:

### Alexa Skills Kit today

- **Classic custom skills are still certified and published.** Amazon's own new tools go to Alexa+, but custom skills keep
  working; on Alexa+ devices they sit under "Original Alexa Skills", and users may need to say the name ("Alexa, ask Muslim
  Salat…"). So every intent works with explicit invocation, and nothing relies on name-free invocation.
- **Alexa-hosted skills cannot be created since 8 December 2026** (existing ones must move by March 2027). Self-hosting was
  therefore not a choice but the only way; it is also the Discord bot's pattern (Go, Docker, Traefik on the GQ server).
- The Routines Kit is gone (May 2026). Reminders, Timers, AudioPlayer, Proactive Events and Skill Messaging are not deprecated.
- **Locales:** 17 for custom skills; `ar-SA` is one. Policy allows religious texts in a language Alexa does not speak, so Arabic
  recitation in an English skill is fine.
- **Alexa+ add-ons** (MCP Toolkit, Category SDK) are a separate, partner-gated preview, en-US only. The MuslimSalat MCP server
  could become one later (apply when it opens); it does not replace these skills.

### Certification rules this code follows

- **Signature verification** (`internal/alexa/verify.go`): the `SignatureCertChainUrl` must be `https://s3.amazonaws.com/echo.api/…`
  (port 443 if given, path checked after normalising); the chain is downloaded, verified against the system roots, valid now,
  and the signing certificate names `echo-api.amazon.com`; `Signature-256` (SHA-256 RSA) must match the exact body; the
  timestamp must be within 150 s; and the request must be for one of this service's skill ids. Anything else gets HTTP 400.
  `verify_test.go` covers each case with a test CA.
- HTTPS with a trusted certificate: Cloudflare's `*.muslimsalat.com` certificate (console setting "sub-domain of a domain that
  has a wildcard certificate").
- A privacy policy and terms on our own host (both skills use permissions or keep data).
- **AudioPlayer** (Quran): Pause and Resume are required; Next, Previous, StartOver, Repeat, LoopOn/Off and Shuffle must each do
  something sensible or say they are not available; while audio plays "Alexa, stop" arrives as PauseIntent; remote buttons send
  `PlaybackController.*`; answers to `AudioPlayer.*` and `PlaybackController.*` carry no speech. All of this is in `quran/skill.go`
  and tested in `quran/skill_test.go`.
- **SSML audio** (the adhan, verse clips): MP3, 48 kbps, 24 kHz, at most 240 s per answer. The adhan is 213 s; Fajr's adhan
  (242 s) is played 2% faster (237.6 s), which keeps every word.
- No yes/no questions are asked anywhere, so a stray "yes" or "no" never strands the user; YesIntent and NoIntent still answer.

### Reminders: how they stay right

The Reminders API (`alexa::alerts:reminders:skill:readwrite`) sets a reminder at a fixed time or repeating at a fixed time.
Prayer times move every day (up to two minutes, and an hour at a clock change), so one repeating reminder per prayer would drift.
And, decisive for the design: **Alexa lets a skill create reminders only in session** (out of session it may only change or
delete them, `401 NOT_IN_SESSION`), so a silent nightly top-up through Skill Messaging is not allowed. A reminder can only say
text after Alexa's tone: **it cannot play the adhan.**

So (`salat/plan.go`, `salat/reminders.go`):

1. "Remind me at prayer times" asks for the permission by voice (`Connections.SendRequest` AskFor) if it is missing.
2. The skill sets **one-off reminders at each prayer's exact time for the next 14 days** (at most 80), from the timetable
   MuslimSalat serves for the user's place, with the place's `timeZoneId`. The words follow the shared app rules
   (`apps/SPEC.md` section 3): "It's time for Asr in London", Jumu'ah on Fridays, "iftar and Maghrib" in Ramadan (one reminder,
   never two), and in Ramadan a suhoor reminder 30 minutes before Imsak. Sunrise never gets one.
3. **Every later visit tops them up** (more than 12 hours after the last time): it plans again and compares with what is set,
   adds the new days, replaces any reminder whose time changed (a new city or Asr, a corrected mosque timetable) and deletes
   unwanted ones. A change of city or Asr re-plans at once.
4. The **last reminder of the batch also says** "These are your last MuslimSalat reminders: to renew them, say: Alexa, open
   MuslimSalat." Each top-up moves that note to the new last reminder.
5. The answer says how it works, and that "Alexa, ask MuslimSalat to play the adhan" plays the adhan on demand.

Tests: the spring-forward change in London, Sydney's autumn change and New York's spring change (`TestPlanAcrossSpringForward`,
`TestPlanOtherZones`), the day change after Isha by the place's own date in Karachi and Honolulu (`TestPlanDayChange`), Ramadan
suhoor, the 80 cap and the "last" note, and diffing after a day or a city change.

**An automatic adhan at prayer time** is what users ask for most and what no Alexa skill can do by itself. Two ways exist and
are the next step once the skill is live: Amazon's **custom triggers for routines** (developer preview; it needs a live skill
and an email to alexa-custom-triggers-support@amazon.com; the skill would fire a routine per user at each prayer that opens
MuslimSalat, which plays the adhan), or a companion smart-home skill with a virtual sensor the user puts in a routine (the trick
Smart Azan and Voice Monkey use).

### Prior art and what is missing

Prayer-time skills: Islamic Prayer Times (the most reviewed, ~500 ratings), Prayer Time (digitaltrend), Prayer Times (Peace
Through Understanding), Adhaan Times (US cities only), Automatic Prayer Times (spoken reminders; its developer notes Amazon's
limits stop the azan), Beautiful Azan (UK, adhan on demand, separate Fajr adhan), Smart Azan (the smart-home trick). Quran skills:
Quran Pro, Quran Cube, The Noble Quran, Quran Lite (Arabic). Amazon offers its own "prayer calls" in the UAE.

What they lack, and what these skills do: **the local mosque's own timetable** (no other skill has it; every answer names it);
reminders that follow the daily times instead of drifting; a Fajr adhan; Hanafi or standard Asr by voice; Arabic as well as
English; in the Quran skill, reciter choice by name, resume at the exact second, verse-level play from any ayah into the next
surah, and the translation read after the recitation in one answer. (Store pages blocked automated reading, so the ratings are
approximate and no review is quoted.)

### Other voice assistants

| Platform | Status, December 2026 | Decision |
|---|---|---|
| **Google Assistant / Gemini** | Conversational Actions closed in June 2023. Their replacement is Gemini's **Connected Apps** platform, which takes a remote **MCP server** (or Android **AppFunctions**); preview, opening in phases since late October 2026. There are no third-party voice apps on Nest speakers any more. | Nothing to build here: the MuslimSalat and Global Quran MCP servers already exist. Apply for Connected Apps with `mcp.muslimsalat.com` and `mcp.globalquran.com` (handled with the MCP server's listings); AppFunctions belong in the Android app. |
| **Siri** | App Intents / App Shortcuts; the new Siri (iOS 27, September 2026) uses them. English first, no Arabic yet. | Belongs in `apps/ios`: spec below. |
| **Samsung Bixby** | Capsule SDK frozen since 2024; Bixby now leans on Gemini and Perplexity. | Skip. |
| **Cortana** | Retired. | Skip. |
| **Yandex Alice** | Alive, Russian-language skills by webhook. | Optional later (Russian content, a Yandex account). |
| **Xiaomi XiaoAI, OpenVoiceOS** | China-only / hobbyist. | Skip. |
| **Home Assistant**, **ChatGPT / Claude apps** | Done in `muslimsalat-home-assistant` and by another session. | Skip here. |

#### Siri spec (for `apps/ios`)

App Intents in the iOS (and watchOS, macOS) app, reading the app's own cached timetable so they work offline and follow the same
data rules (no method or Asr unless chosen; the place's time zone):

| Intent | Phrase (App Shortcut) | Result |
|---|---|---|
| `NextPrayerIntent` | "Next prayer in MuslimSalat" | Dialog "Asr at 1:37 PM, in 25 minutes" + a snippet view with the countdown |
| `PrayerTimeIntent(prayer: PrayerEnum, date: Date?)` | "When is \(prayer) in MuslimSalat" | Dialog with the time and "Times from \(prayer_method_name)" |
| `TodayTimesIntent` | "Prayer times in MuslimSalat" | Snippet with the six times, Jumu'ah on Friday |
| `QiblaIntent` | "Qibla in MuslimSalat" | Bearing + opens the astrolabe Qibla screen |
| `HijriDateIntent`, `IftarIntent` | "Islamic date in MuslimSalat", "When is iftar in MuslimSalat" | Dialog |
| `PlayAdhanIntent` | "Play the adhan in MuslimSalat" | Plays the bundled adhan (Fajr's own at Fajr) |

Mark them `AppShortcutsProvider` phrases (English first; add Arabic phrases when Siri supports Arabic), expose `PrayerEnum` as an
`AppEnum` with synonyms (Zuhr, Dhuhr; Magrib), donate `NextPrayerIntent` when the app opens so Siri suggests it, and add a
Control Center control and an interactive widget backed by the same intents. Reminders stay the app's own local notifications.

## The code

| Path | |
|---|---|
| `main.go` | The HTTP service: `/salat`, `/quran`, `/health`, `/clip/…`, the pages and `/audio/…` |
| `internal/alexa` | Request/response types, signature verification, the Device Address and Reminders APIs |
| `internal/prayer` | The MuslimSalat v5 client and month cache (shared with the Discord bot) |
| `internal/quran` | The Global Quran client (reciters, audio URLs, verses, verse of the day) |
| `internal/clips` | ffmpeg: an ayah converted to SSML-ready MP3, kept on disk, served from `/clip/` |
| `internal/store` | SQLite: users' place and choices, reminders set, listening position, cached months |
| `internal/web` | Home, privacy, terms; skill icons; the adhan clips |
| `salat/` | The MuslimSalat skill (handlers, wording in English and Arabic, reminder planning) and `skill-package/` |
| `quran/` | The Global Quran skill (AudioPlayer, translations) and `skill-package/` |
| `tools/models` | Generates both skill packages: `go run ./tools/models` |
| `tools/gen_surahs.py` | Regenerates `quran/surahs_gen.go` from the API: `curl -s https://api.globalquran.com/v1/surah \| python3 tools/gen_surahs.py` |

### Data rules (apps/SPEC.md section 2)

- `/{place}/monthly.json?date=YYYY-MM-01&ramadan=1` with the service's own key in `X-API-Key`.
- **`method` is never sent, and `asr` only after the user said "use Hanafi Asr" or "use standard Asr"**, so the server answers with
  the local mosque's timetable. "Use my local mosque" clears it. `TestOnlyChosenAsrIsSent` and `TestNoMethodUnlessChosen` check this.
- Every answer names whose timetable it is (`prayer_method_name`), and times are wall-clock times in `timezone_name`.
- The place: a city said in the question (for that answer only), else the city the user saved ("my city is…"), else the device
  address if the user allowed it (only city, region and country are read and sent), else the skill asks.
- Months are cached per place in memory and SQLite, refreshed weekly; if the API is down, the stored month is used.

### Quran playback

- A stream token is `gq1|reciter|surah|ayah` (ayah 0 = the whole surah). A whole surah plays as one file when the reciter has
  one; from an ayah (or for reciters with ayah files only) it plays ayah by ayah. `PlaybackNearlyFinished` queues the next ayah
  or surah (or the same surah with loop on).
- `PlaybackStarted`/`PlaybackStopped` save the token and offset, so "continue" resumes at the same second, even days later.
- Translations: the verse is recited first (an ffmpeg clip in SSML, made within 3 s or skipped), then the translation is read:
  Saheeh International in English, and in Arabic the explanation of al-Muyassar. The Quran's own Arabic text is never read by a
  synthetic voice.

## Run, test, deploy

```bash
go test -race ./...                        # unit tests (fakes for both APIs and Alexa)
go test -tags live -run Live -v .          # the skills against the real APIs and ffmpeg
go run ./tools/models                      # regenerate the skill packages
SKIP_APP_ID_CHECK=1 DATA_DIR=./data go run .
```

| Variable | |
|---|---|
| `MUSLIMSALAT_API_KEY`, `GLOBALQURAN_API_KEY` | The service's keys (`ms_alexa_…`, `gq_alexa_…`) from migration `000050_muslimsalat_alexa_keys` in the GlobalQuran.com database repository; deploy secrets, never in this repository |
| `SALAT_SKILL_IDS`, `QURAN_SKILL_IDS` | The skill ids above; requests for any other skill are refused |
| `DATA_DIR`, `PORT`, `BASE_URL` | `/data`, `8080`, `https://alexa.muslimsalat.com` |

**Deploy** (like the Discord bot): `deploy/deploy.sh IMAGE` on the GQ server starts the new container on the `globalquran`
network with Traefik labels for `alexa.muslimsalat.com`, waits until it is healthy, then stops the old one; logs rotate.
On the server the secrets are in root-only `/root/.config/muslimsalat-alexa.env`:

```bash
docker build -t muslimsalat-alexa:<sha> https://github.com/MuslimSalat/muslimsalat-alexa.git#<full sha>
set -a; . /root/.config/muslimsalat-alexa.env; set +a; bash deploy.sh muslimsalat-alexa:<sha>
```

`.github/workflows/ci.yml` tests and pushes `ghcr.io/muslimsalat/muslimsalat-alexa`; `deploy.yml` deploys by hand over SSH
(environment `production`: `SSH_*`, the two keys, the two skill ids). The DNS record is `alexa` in
`microservices/terraform/settings-dns.tf`.

### The skills in the developer console

Status on 11 December 2026: both skills are **submitted for certification** ("Certify and publish now"; status In Review).
They were tested in the simulator: launch, city, prayer times, Qibla, the adhan; reminders end to end (voice permission
granted, 75 reminders created for 14 days in London, status, then all removed with "stop the reminders"); recitation,
translation with the verse clip, Arabic. Store listings (all six locales), privacy, export compliance and availability are
filled in, and validation passes with zero errors.

Both skills were created in the console (self-hosted endpoint, wildcard certificate), with the interaction models from
`skill-package/` pasted into the JSON editor, the English locales synced to en-US, Arabic added, Audio Player on for Global Quran,
and the Reminders and Device Address (full) permissions on for MuslimSalat. The `skill.json` files hold the full manifests,
including the store text, icons, privacy links, testing instructions and **skill-event subscriptions** (SkillDisabled,
permission changes). The console has no page for skill events, so they take effect once the manifest is deployed with the ASK CLI:

```bash
ask configure    # signs in to the Amazon developer account in a browser
ask smapi update-skill-manifest -s amzn1.ask.skill.eacebb4f-a8f3-46a0-8c27-f23cbf9c5a9a -g development --manifest "file:salat/skill-package/skill.json"
ask smapi update-skill-manifest -s amzn1.ask.skill.4688a511-d54f-4674-b04c-1b08ef6b5834 -g development --manifest "file:quran/skill-package/skill.json"
```

Until then "forget me" and the one-year inactivity purge do what SkillDisabled would.

## License

Apache 2.0 ([LICENSE](LICENSE)). The MuslimSalat and Global Quran names and logos are not part of that license. Quran text,
translations and recitations are served by Global Quran under their publishers' terms. The adhan recordings are MuslimSalat's.
