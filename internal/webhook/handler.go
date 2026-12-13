package webhook

import (
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
)

const maxBody = 1 << 20

var ErrBusy = errors.New("queue full")

type Handler struct {
	AppSecret   string
	VerifyToken string
	IGUserID    string
	OwnUsername string
	Opt         Options
	Submit      func(job Job) error
	Seen        interface {
		Claim(id string) bool
		Release(id string)
	}
	Limit *Limiter
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	switch {
	case r.URL.Path == "/health" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok\n")
	case r.URL.Path == "/webhook" && r.Method == http.MethodGet:
		h.verify(w, r)
	case r.URL.Path == "/webhook" && r.Method == http.MethodPost:
		h.receive(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mode := q.Get("hub.mode")
	token := q.Get("hub.verify_token")
	challenge := q.Get("hub.challenge")
	if mode != "subscribe" || !TokenMatch(token, h.VerifyToken) || !digits(challenge) || len(challenge) > 128 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, challenge)
}

func (h *Handler) receive(w http.ResponseWriter, r *http.Request) {
	if h.Limit != nil && !h.Limit.Allow(time.Now()) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "bad payload", http.StatusBadRequest)
		return
	}
	if !ValidSignature(body, r.Header.Get("X-Hub-Signature-256"), h.AppSecret) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	jobs, err := Jobs(body, h.IGUserID, h.OwnUsername, h.Opt)
	if err != nil {
		http.Error(w, "bad payload", http.StatusBadRequest)
		return
	}

	for _, job := range jobs {
		if h.Seen != nil && !h.Seen.Claim(job.Key) {
			continue
		}
		if err := h.Submit(job); err != nil {
			if h.Seen != nil {
				h.Seen.Release(job.Key)
			}
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// Limiter is a small fixed-window cap so a scanner cannot spend the CPU
// verifying large forged bodies.
type Limiter struct {
	max    int
	mu     sync.Mutex
	window time.Time
	count  int
}

func NewLimiter(perSecond int) *Limiter {
	if perSecond < 1 {
		perSecond = 1
	}
	return &Limiter{max: perSecond}
}

func (l *Limiter) Allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.window.IsZero() || now.Sub(l.window) >= time.Second {
		l.window = now
		l.count = 0
	}
	l.count++
	return l.count <= l.max
}
