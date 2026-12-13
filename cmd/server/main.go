package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"mychat/internal/config"
	"mychat/internal/dedup"
	"mychat/internal/meta"
	"mychat/internal/webhook"
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.LUTC)
	log.SetPrefix("")

	if len(os.Args) == 2 && os.Args[1] == "-healthcheck" {
		os.Exit(healthcheck())
	}

	cfg, err := config.Load()
	if err != nil {
		log.Printf("config: %s", err.Error())
		log.Printf("staying up unhealthy until the env is set and the container is recreated")
		waitForShutdown()
		return
	}

	seen := dedup.New(8192)
	client := meta.New(cfg.GraphBaseURL, cfg.GraphVersion, cfg.AccessToken, meta.Copy{
		Invite:    cfg.InviteText,
		LinkTitle: cfg.LinkTitle,
		LinkURL:   cfg.LinkURL,
	}, nil)
	jobs := make(chan webhook.Job, 512)

	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				deliver(client, seen, cfg, job)
			}
		}()
	}

	handler := &webhook.Handler{
		AppSecret:   cfg.AppSecret,
		VerifyToken: cfg.VerifyToken,
		IGUserID:    cfg.IGUserID,
		OwnUsername: cfg.IGUsername,
		Opt: webhook.Options{
			Keyword:      cfg.Keyword,
			InsideWord:   cfg.InsideWord,
			Fuzzy:        cfg.Fuzzy,
			Comments:     cfg.Comments,
			LiveComments: cfg.LiveComments,
			DMs:          cfg.DMs,
			QuietOver:    cfg.QuietOver,
		},
		Seen:  seen,
		Limit: webhook.NewLimiter(8),
		Submit: func(job webhook.Job) error {
			timer := time.NewTimer(200 * time.Millisecond)
			defer timer.Stop()
			select {
			case jobs <- job:
				return nil
			case <-timer.C:
				return webhook.ErrBusy
			}
		},
	}

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           logRequests(handler),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 14,
		ErrorLog:          log.Default(),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.RefreshToken && strings.Contains(cfg.GraphBaseURL, "://graph.instagram.com") {
		go refreshLoop(ctx, client)
		log.Printf("token refresh on")
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		close(jobs)
	}()

	log.Printf("listening addr=%s keyword=%s ig_user=%s graph=%s/%s comments=%t live=%t dms=%t",
		cfg.Addr(), cfg.Keyword, cfg.IGUserID, cfg.GraphBaseURL, cfg.GraphVersion, cfg.Comments, cfg.LiveComments, cfg.DMs)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server: %s", err.Error())
	}
	wg.Wait()
}

func deliver(client *meta.Client, seen *dedup.Set, cfg config.Config, job webhook.Job) {
	label := string(job.Kind)
	var err error
	switch job.Kind {
	case webhook.KindInvite:
		err = client.SendInvite(cfg.IGUserID, job.Target)
		if meta.IsRestricted(err) {
			log.Printf("dm blocked kind=invite target=%s err=%s", job.Target, err.Error())
			if job.Quiet || !cfg.PublicOnBlock {
				break
			}
			err = client.SendCommentReply(job.Target, meta.Fill(cfg.PublicBlocked, job.User, cfg.Keyword))
			label = "comment"
			break
		}
		if err != nil && !meta.IsDuplicate(err) {
			break
		}
		if job.Quiet || !cfg.PublicOnSent {
			seen.Complete(job.Key)
			if meta.IsDuplicate(err) {
				log.Printf("dm already sent kind=invite target=%s", job.Target)
			} else {
				log.Printf("dm sent kind=invite target=%s", job.Target)
			}
			return
		}
		noteErr := client.SendCommentReply(job.Target, meta.Fill(cfg.PublicSent, job.User, cfg.Keyword))
		if noteErr != nil && !meta.IsDuplicate(noteErr) && meta.IsTemporary(noteErr) {
			seen.Release(job.Key)
			log.Printf("dm failed kind=comment target=%s err=%s", job.Target, noteErr.Error())
			return
		}
		seen.Complete(job.Key)
		if meta.IsDuplicate(err) {
			log.Printf("dm already sent kind=invite target=%s", job.Target)
		} else {
			log.Printf("dm sent kind=invite target=%s", job.Target)
		}
		if noteErr != nil && !meta.IsDuplicate(noteErr) {
			log.Printf("dm rejected kind=comment target=%s err=%s", job.Target, noteErr.Error())
			return
		}
		log.Printf("dm sent kind=comment target=%s", job.Target)
		return
	case webhook.KindDirect:
		err = client.SendDirect(cfg.IGUserID, job.Target)
	default:
		seen.Complete(job.Key)
		log.Printf("ignored job kind=%s", job.Kind)
		return
	}
	if err == nil || meta.IsDuplicate(err) {
		seen.Complete(job.Key)
		if meta.IsDuplicate(err) {
			log.Printf("dm already sent kind=%s target=%s", label, job.Target)
			return
		}
		log.Printf("dm sent kind=%s target=%s", label, job.Target)
		return
	}
	if meta.IsTemporary(err) {
		seen.Release(job.Key)
		log.Printf("dm failed kind=%s target=%s err=%s", label, job.Target, err.Error())
		return
	}
	seen.Complete(job.Key)
	log.Printf("dm rejected kind=%s target=%s err=%s", label, job.Target, err.Error())
}

func refreshLoop(ctx context.Context, client *meta.Client) {
	timer := time.NewTimer(24 * time.Hour)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			reqCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			err := client.Refresh(reqCtx)
			cancel()
			if err != nil {
				log.Printf("token refresh failed: %s", err.Error())
				timer.Reset(6 * time.Hour)
				continue
			}
			log.Printf("token refreshed")
			timer.Reset(7 * 24 * time.Hour)
		}
	}
}

func waitForShutdown() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
}

func healthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = strconv.Itoa(config.DefaultPort)
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return 1
		}
	}
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.wrote = true
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/health" {
			return
		}
		log.Printf("http method=%s path=%s status=%d", r.Method, r.URL.Path, sw.status)
	})
}
