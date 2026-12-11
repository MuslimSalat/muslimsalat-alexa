// Package clips makes short recitations playable inside Alexa speech. SSML <audio> accepts only MP3 at 48 kbps
// and 16, 22.05 or 24 kHz, up to 240 seconds, so an ayah from audio.globalquran.com (64–192 kbps, 44.1 kHz) is
// converted once with ffmpeg, kept on disk and served from this host. This is what lets the Quran skill recite
// a verse and then read its translation in one answer.
package clips

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MaxSeconds is the longest clip kept (Alexa allows 240 s of audio in one answer).
const MaxSeconds = 235

type Maker struct {
	Dir     string // where clips are kept
	BaseURL string // https://alexa.muslimsalat.com
	FFmpeg  string // path to ffmpeg; empty: found on PATH
	// Allowed is the prefix every source must have (audio.globalquran.com).
	Allowed string
	HTTP    *http.Client

	mu       sync.Mutex
	inflight map[string]chan struct{}
}

// Enabled says whether ffmpeg is there.
func (m *Maker) Enabled() bool {
	if m == nil || m.Dir == "" {
		return false
	}
	_, err := exec.LookPath(m.ffmpeg())
	return err == nil
}

func (m *Maker) ffmpeg() string {
	if m.FFmpeg != "" {
		return m.FFmpeg
	}
	return "ffmpeg"
}

func name(src string) string {
	h := sha256.Sum256([]byte(src))
	return hex.EncodeToString(h[:12])
}

// Clip returns the address of the playable copy of src, making it if needed. It waits at most wait; when the
// clip is not ready by then it goes on being made for next time and ok is false.
func (m *Maker) Clip(ctx context.Context, src string, wait time.Duration) (url string, ok bool) {
	if !m.Enabled() || (m.Allowed != "" && !strings.HasPrefix(src, m.Allowed)) {
		return "", false
	}
	n := name(src)
	path := filepath.Join(m.Dir, n+".mp3")
	public := strings.TrimRight(m.BaseURL, "/") + "/clip/" + n + ".mp3"
	if _, err := os.Stat(path); err == nil {
		return public, true
	}
	if _, err := os.Stat(path + ".long"); err == nil {
		return "", false // too long to play inside speech
	}
	m.mu.Lock()
	if m.inflight == nil {
		m.inflight = map[string]chan struct{}{}
	}
	done, running := m.inflight[n]
	if !running {
		done = make(chan struct{})
		m.inflight[n] = done
		go func() {
			defer func() {
				m.mu.Lock()
				delete(m.inflight, n)
				m.mu.Unlock()
				close(done)
			}()
			cctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := m.make(cctx, src, path); err != nil {
				fmt.Fprintf(os.Stderr, "clips: %s: %v\n", src, err)
			}
		}()
	}
	m.mu.Unlock()
	select {
	case <-done:
	case <-time.After(wait):
		return "", false
	case <-ctx.Done():
		return "", false
	}
	if _, err := os.Stat(path); err == nil {
		return public, true
	}
	return "", false
}

var durationLine = regexp.MustCompile(`Duration: (\d+):(\d+):(\d+(?:\.\d+)?)`)

func (m *Maker) make(ctx context.Context, src, path string) error {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	c := m.HTTP
	if c == nil {
		c = &http.Client{Timeout: time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "muslimsalat-alexa")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("source answered %d", resp.StatusCode)
	}
	in, err := io.ReadAll(io.LimitReader(resp.Body, 30<<20))
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	// Amazon's own recipe for SSML audio: MP3, 48 kbps, 24 kHz, no Xing header
	cmd := exec.CommandContext(ctx, m.ffmpeg(), "-hide_banner", "-y", "-i", "pipe:0", "-ac", "2", "-codec:a", "libmp3lame",
		"-b:a", "48k", "-ar", "24000", "-write_xing", "0", "-map_metadata", "-1", "-f", "mp3", tmp)
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("ffmpeg: %v: %.300s", err, stderr.String())
	}
	if secs, ok := seconds(stderr.String()); ok && secs > MaxSeconds {
		os.Remove(tmp)
		return os.WriteFile(path+".long", nil, 0o644)
	}
	return os.Rename(tmp, path)
}

// seconds reads the input's duration from ffmpeg's log.
func seconds(log string) (float64, bool) {
	m := durationLine.FindStringSubmatch(log)
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	s, _ := strconv.ParseFloat(m[3], 64)
	return float64(h*3600+mi*60) + s, true
}

var clipName = regexp.MustCompile(`^[0-9a-f]{24}\.mp3$`)

// ServeHTTP serves /clip/<name>.mp3.
func (m *Maker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := strings.TrimPrefix(r.URL.Path, "/clip/")
	if !clipName.MatchString(n) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(m.Dir, n))
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, n, st.ModTime(), f)
}

// Prune deletes clips not played for a while (each play touches nothing, so by age of creation).
func (m *Maker) Prune(maxAge time.Duration, maxFiles int) {
	entries, err := os.ReadDir(m.Dir)
	if err != nil || len(entries) < maxFiles {
		return
	}
	cut := time.Now().Add(-maxAge)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.ModTime().Before(cut) {
			os.Remove(filepath.Join(m.Dir, e.Name()))
		}
	}
}
