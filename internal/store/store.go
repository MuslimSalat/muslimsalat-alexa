// Package store keeps what the skills must remember between requests, in SQLite: a user's place and reminder
// choices (MuslimSalat), where they stopped listening (Quran), and cached timetables. Users are known only by the
// opaque id Alexa gives each skill; nothing else about them is stored.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS months (
	key TEXT NOT NULL, month TEXT NOT NULL, body BLOB NOT NULL, fetched INTEGER NOT NULL,
	PRIMARY KEY (key, month));
CREATE TABLE IF NOT EXISTS salat_users (
	user_id TEXT PRIMARY KEY,
	place TEXT NOT NULL DEFAULT '',        -- a city or lat,lng the user chose, or the device address's city
	place_source TEXT NOT NULL DEFAULT '', -- spoken or address
	asr TEXT NOT NULL DEFAULT '',          -- only when the user chose one: empty means the local mosque's
	locale TEXT NOT NULL DEFAULT '',
	api_endpoint TEXT NOT NULL DEFAULT '',
	prayers TEXT NOT NULL DEFAULT '',      -- reminders: comma-separated prayers, empty means off
	topped_up INTEGER NOT NULL DEFAULT 0,  -- when reminders were last planned
	updated INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS salat_reminders (
	user_id TEXT NOT NULL, day TEXT NOT NULL, prayer TEXT NOT NULL,
	at INTEGER NOT NULL, alert_token TEXT NOT NULL,
	PRIMARY KEY (user_id, day, prayer));
CREATE TABLE IF NOT EXISTS quran_users (
	user_id TEXT PRIMARY KEY,
	reciter TEXT NOT NULL DEFAULT '',
	token TEXT NOT NULL DEFAULT '',       -- the stream last played
	offset_ms INTEGER NOT NULL DEFAULT 0, -- where it stopped
	loop INTEGER NOT NULL DEFAULT 0,
	updated INTEGER NOT NULL DEFAULT 0);
`

func Open(dir string) (*Store, error) {
	path := ":memory:"
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		path = filepath.Join(dir, "alexa.db")
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	if dir == "" {
		db.SetMaxOpenConns(1) // one shared in-memory database
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---------- timetable cache (prayer.MonthStore) ----------

func (s *Store) LoadMonth(key, month string) ([]byte, time.Time, bool) {
	var body []byte
	var f int64
	err := s.db.QueryRow(`SELECT body, fetched FROM months WHERE key=? AND month=?`, key, month).Scan(&body, &f)
	if err != nil {
		return nil, time.Time{}, false
	}
	return body, time.Unix(f, 0), true
}

func (s *Store) SaveMonth(key, month string, body []byte, fetched time.Time) error {
	_, err := s.db.Exec(`INSERT INTO months (key, month, body, fetched) VALUES (?,?,?,?)
		ON CONFLICT(key, month) DO UPDATE SET body=excluded.body, fetched=excluded.fetched`, key, month, body, fetched.Unix())
	return err
}

// PruneMonths drops cached months older than a cutoff month (YYYY-MM).
func (s *Store) PruneMonths(before string) error {
	_, err := s.db.Exec(`DELETE FROM months WHERE month < ?`, before)
	return err
}

// ---------- MuslimSalat users ----------

type SalatUser struct {
	UserID      string
	Place       string
	PlaceSource string
	Asr         string
	Locale      string
	APIEndpoint string
	Prayers     []string // reminders on for these; empty is off
	ToppedUp    time.Time
}

func (s *Store) SalatUser(id string) (*SalatUser, error) {
	u := &SalatUser{UserID: id}
	var prayers string
	var t int64
	err := s.db.QueryRow(`SELECT place, place_source, asr, locale, api_endpoint, prayers, topped_up FROM salat_users WHERE user_id=?`, id).
		Scan(&u.Place, &u.PlaceSource, &u.Asr, &u.Locale, &u.APIEndpoint, &prayers, &t)
	if errors.Is(err, sql.ErrNoRows) {
		return u, nil
	}
	if err != nil {
		return nil, err
	}
	if prayers != "" {
		u.Prayers = strings.Split(prayers, ",")
	}
	if t > 0 {
		u.ToppedUp = time.Unix(t, 0)
	}
	return u, nil
}

func (s *Store) SaveSalatUser(u *SalatUser) error {
	var t int64
	if !u.ToppedUp.IsZero() {
		t = u.ToppedUp.Unix()
	}
	_, err := s.db.Exec(`INSERT INTO salat_users (user_id, place, place_source, asr, locale, api_endpoint, prayers, topped_up, updated)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET place=excluded.place, place_source=excluded.place_source, asr=excluded.asr,
		locale=excluded.locale, api_endpoint=excluded.api_endpoint, prayers=excluded.prayers, topped_up=excluded.topped_up, updated=excluded.updated`,
		u.UserID, u.Place, u.PlaceSource, u.Asr, u.Locale, u.APIEndpoint, strings.Join(u.Prayers, ","), t, time.Now().Unix())
	return err
}

// SetReminder is one reminder this skill has created.
type SetReminder struct {
	Day        string // the place's local date, YYYY-MM-DD
	Prayer     string
	At         time.Time
	AlertToken string
}

func (s *Store) Reminders(userID string) ([]SetReminder, error) {
	rows, err := s.db.Query(`SELECT day, prayer, at, alert_token FROM salat_reminders WHERE user_id=? ORDER BY at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SetReminder
	for rows.Next() {
		var r SetReminder
		var at int64
		if err := rows.Scan(&r.Day, &r.Prayer, &at, &r.AlertToken); err != nil {
			return nil, err
		}
		r.At = time.Unix(at, 0)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) AddReminder(userID string, r SetReminder) error {
	_, err := s.db.Exec(`INSERT INTO salat_reminders (user_id, day, prayer, at, alert_token) VALUES (?,?,?,?,?)
		ON CONFLICT(user_id, day, prayer) DO UPDATE SET at=excluded.at, alert_token=excluded.alert_token`,
		userID, r.Day, r.Prayer, r.At.Unix(), r.AlertToken)
	return err
}

func (s *Store) RemoveReminder(userID, day, prayer string) error {
	_, err := s.db.Exec(`DELETE FROM salat_reminders WHERE user_id=? AND day=? AND prayer=?`, userID, day, prayer)
	return err
}

// ForgetSalatUser deletes everything kept for a user (they disabled the skill).
func (s *Store) ForgetSalatUser(id string) error {
	if _, err := s.db.Exec(`DELETE FROM salat_reminders WHERE user_id=?`, id); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM salat_users WHERE user_id=?`, id)
	return err
}

// ---------- Quran users ----------

type QuranUser struct {
	UserID   string
	Reciter  string
	Token    string
	OffsetMs int64
	Loop     bool
}

func (s *Store) QuranUser(id string) (*QuranUser, error) {
	u := &QuranUser{UserID: id}
	var loop int
	err := s.db.QueryRow(`SELECT reciter, token, offset_ms, loop FROM quran_users WHERE user_id=?`, id).Scan(&u.Reciter, &u.Token, &u.OffsetMs, &loop)
	if errors.Is(err, sql.ErrNoRows) {
		return u, nil
	}
	u.Loop = loop == 1
	return u, err
}

func (s *Store) SaveQuranUser(u *QuranUser) error {
	loop := 0
	if u.Loop {
		loop = 1
	}
	_, err := s.db.Exec(`INSERT INTO quran_users (user_id, reciter, token, offset_ms, loop, updated) VALUES (?,?,?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET reciter=excluded.reciter, token=excluded.token, offset_ms=excluded.offset_ms,
		loop=excluded.loop, updated=excluded.updated`, u.UserID, u.Reciter, u.Token, u.OffsetMs, loop, time.Now().Unix())
	return err
}

func (s *Store) ForgetQuranUser(id string) error {
	_, err := s.db.Exec(`DELETE FROM quran_users WHERE user_id=?`, id)
	return err
}

// PurgeInactive deletes users who have not used a skill since a time (and their reminder records).
func (s *Store) PurgeInactive(before time.Time) (int64, error) {
	cut := before.Unix()
	if _, err := s.db.Exec(`DELETE FROM salat_reminders WHERE user_id IN (SELECT user_id FROM salat_users WHERE updated < ? AND topped_up < ?)`, cut, cut); err != nil {
		return 0, err
	}
	r1, err := s.db.Exec(`DELETE FROM salat_users WHERE updated < ? AND topped_up < ?`, cut, cut)
	if err != nil {
		return 0, err
	}
	r2, err := s.db.Exec(`DELETE FROM quran_users WHERE updated < ?`, cut)
	if err != nil {
		return 0, err
	}
	a, _ := r1.RowsAffected()
	b, _ := r2.RowsAffected()
	return a + b, nil
}

// Counts are for /health.
func (s *Store) Counts() (salatUsers, reminderUsers, quranUsers int) {
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM salat_users`).Scan(&salatUsers)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM salat_users WHERE prayers != ''`).Scan(&reminderUsers)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quran_users`).Scan(&quranUsers)
	return
}
