// muslimsalat-alexa serves the MuslimSalat and Global Quran Alexa skills from one Go service at
// https://alexa.muslimsalat.com: POST /salat and POST /quran are the skills' HTTPS endpoints (every request's
// Alexa signature is verified), and /, /privacy, /terms, /audio and /clip are the pages and audio they link to.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/MuslimSalat/muslimsalat-alexa/internal/alexa"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/clips"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/prayer"
	gq "github.com/MuslimSalat/muslimsalat-alexa/internal/quran"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/store"
	"github.com/MuslimSalat/muslimsalat-alexa/internal/web"
	quranskill "github.com/MuslimSalat/muslimsalat-alexa/quran"
	"github.com/MuslimSalat/muslimsalat-alexa/salat"
)

var version = "dev"

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func ids(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	dataDir := env("DATA_DIR", "/data")
	base := env("BASE_URL", "https://alexa.muslimsalat.com")
	ua := "muslimsalat-alexa/" + version + " (+https://alexa.muslimsalat.com)"

	st, err := store.Open(dataDir)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()

	times := prayer.NewService(prayer.NewClient(env("MUSLIMSALAT_API_URL", "https://muslimsalat.com"), os.Getenv("MUSLIMSALAT_API_KEY"), ua), st, nil)
	qc := gq.NewClient(env("GLOBALQURAN_API_URL", "https://api.globalquran.com"), os.Getenv("GLOBALQURAN_API_KEY"), ua)
	clipMaker := &clips.Maker{Dir: filepath.Join(dataDir, "clips"), BaseURL: base, Allowed: gq.AudioBase}
	if !clipMaker.Enabled() {
		log.Printf("no ffmpeg: translations are read without the recitation")
	}

	salatSkill := &salat.Skill{Times: times, Store: st, API: &alexa.API{}, BaseURL: base}
	quranSkill := &quranskill.Skill{Quran: qc, Store: st, Clips: clipMaker, BaseURL: base}

	// SALAT_SKILL_IDS and QURAN_SKILL_IDS are the skill ids from the developer console (comma-separated). Requests for
	// any other skill are refused. Empty only in local tests (SKIP_APP_ID_CHECK=1).
	salatIDs, quranIDs := ids(os.Getenv("SALAT_SKILL_IDS")), ids(os.Getenv("QURAN_SKILL_IDS"))
	if (len(salatIDs) == 0 || len(quranIDs) == 0) && os.Getenv("SKIP_APP_ID_CHECK") != "1" {
		log.Printf("warning: SALAT_SKILL_IDS or QURAN_SKILL_IDS is empty: that endpoint answers no one until it is set")
		if len(salatIDs) == 0 {
			salatIDs = []string{"unset"}
		}
		if len(quranIDs) == 0 {
			quranIDs = []string{"unset"}
		}
	}

	mux := http.NewServeMux()
	mux.Handle("POST /salat", &alexa.Endpoint{Name: "salat", Verifier: &alexa.Verifier{AppIDs: salatIDs}, Skill: salatSkill})
	mux.Handle("POST /quran", &alexa.Endpoint{Name: "quran", Verifier: &alexa.Verifier{AppIDs: quranIDs}, Skill: quranSkill})
	mux.Handle("GET /clip/", clipMaker)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		su, ru, qu := st.Counts()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": version, "salat_users": su, "reminder_users": ru,
			"quran_users": qu, "clips": clipMaker.Enabled(), "salat_skill": len(salatIDs) > 0 && salatIDs[0] != "unset", "quran_skill": len(quranIDs) > 0 && quranIDs[0] != "unset"})
	})
	mux.Handle("/", web.Handler())

	srv := &http.Server{Addr: ":" + env("PORT", "8080"), Handler: mux, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 20 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() { // housekeeping: old cached months and old clips
		for {
			_ = st.PruneMonths(time.Now().AddDate(0, -2, 0).Format("2006-01"))
			if n, err := st.PurgeInactive(time.Now().AddDate(-1, 0, 0)); err == nil && n > 0 {
				log.Printf("deleted %d users inactive for a year", n)
			}
			clipMaker.Prune(60*24*time.Hour, 5000)
			select {
			case <-ctx.Done():
				return
			case <-time.After(24 * time.Hour):
			}
		}
	}()
	go func() {
		log.Printf("muslimsalat-alexa %s listening on %s", version, srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http: %v", err)
		}
	}()
	<-ctx.Done()
	shut, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
}
