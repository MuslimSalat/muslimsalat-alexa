package alexa

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"
)

// Skill answers verified requests.
type Skill interface {
	Handle(ctx context.Context, e *Envelope) *ResponseEnvelope
}

// Endpoint is the HTTPS endpoint of one skill: it verifies each request, then lets the skill answer.
type Endpoint struct {
	Name     string
	Verifier *Verifier
	Skill    Skill
	// Timeout is how long the skill may take (Alexa waits about 8 seconds).
	Timeout time.Duration
}

func (h *Endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	env, err := h.Verifier.Verify(r.Header, body)
	if err != nil {
		log.Printf("%s: refused a request: %v", h.Name, err)
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	t := h.Timeout
	if t == 0 {
		t = 7 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), t)
	defer cancel()
	resp := h.safeHandle(ctx, env)
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Endpoint) safeHandle(ctx context.Context, env *Envelope) (resp *ResponseEnvelope) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("%s: panic on %s %s: %v", h.Name, env.Request.Type, env.IntentName(), p)
			resp = NewResponse().Speak("Sorry, something went wrong. Please try again.").End().Build()
		}
	}()
	resp = h.Skill.Handle(ctx, env)
	if resp == nil {
		resp = Empty()
	}
	return resp
}
