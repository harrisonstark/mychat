package main

import (
	"context"
	"errors"
	"fmt"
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
	_ "time/tzdata"

	"mychat/internal/config"
	"mychat/internal/dedup"
	"mychat/internal/meta"
	"mychat/internal/tiktok"
	"mychat/internal/webhook"
	"mychat/internal/youtube"
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.LUTC)
	log.SetPrefix("")

	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "-healthcheck":
			os.Exit(healthcheck())
		case "-youtube-auth":
			runAuth("youtube", youtube.AuthFromEnv)
			return
		case "-tiktok-auth":
			runAuth("tiktok", tiktok.AuthFromEnv)
			return
		case "-h", "-help", "--help":
			fmt.Fprintf(os.Stderr, "usage: mychat [-healthcheck|-youtube-auth|-tiktok-auth]\n")
			return
		}
	}

	cfg, err := config.Load()
	if err != nil {
		log.Printf("config: %s", err.Error())
		log.Printf("staying up unhealthy until the env is set and the container is recreated")
		waitForShutdown()
		return
	}

	seen := dedup.New(8192)
	jobs := make(chan webhook.Job, 512)
	var wg sync.WaitGroup
	handler, igClient := instagramHandler(cfg, seen, jobs, &wg)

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

	if cfg.Instagram && cfg.RefreshToken && strings.Contains(cfg.GraphBaseURL, "://graph.instagram.com") {
		go refreshLoop(ctx, igClient)
		log.Printf("token refresh on")
	}
	if cfg.YouTube {
		startYouTube(ctx, cfg, &wg)
	}
	if cfg.TikTok {
		startTikTok(ctx, cfg, &wg)
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		if cfg.Instagram {
			close(jobs)
		}
	}()

	log.Printf("listening addr=%s keyword=%s instagram=%t youtube=%t tiktok=%t comments=%t live=%t dms=%t",
		cfg.Addr(), cfg.Keyword, cfg.Instagram, cfg.YouTube, cfg.TikTok, cfg.Comments, cfg.LiveComments, cfg.DMs)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server: %s", err.Error())
	}
	wg.Wait()
}

func runAuth(name string, auth func(context.Context) error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := auth(ctx); err != nil {
		log.Printf("%s auth: %s", name, err.Error())
		os.Exit(1)
	}
}

func instagramHandler(cfg config.Config, seen *dedup.Set, jobs chan webhook.Job, wg *sync.WaitGroup) (http.Handler, *meta.Client) {
	if !cfg.Instagram {
		close(jobs)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/health" && r.Method == http.MethodGet {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "ok\n")
				return
			}
			http.NotFound(w, r)
		}), nil
	}

	client := meta.New(cfg.GraphBaseURL, cfg.GraphVersion, cfg.AccessToken, meta.Copy{
		Invite:    cfg.InviteText,
		LinkTitle: cfg.LinkTitle,
		LinkURL:   cfg.LinkURL,
	}, nil)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				deliver(client, seen, cfg, job)
			}
		}()
	}
	return &webhook.Handler{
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
	}, client
}

func startYouTube(ctx context.Context, cfg config.Config, wg *sync.WaitGroup) {
	yt := youtube.New(cfg.YTAPIBaseURL, cfg.YTClientID, cfg.YTClientSecret, cfg.YTRefreshToken, nil)
	mineCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	mine, mineErr := yt.MineChannel(mineCtx)
	cancel()
	if mineErr != nil {
		log.Printf("youtube channel check failed: %s", mineErr.Error())
	}
	if mineErr == nil && mine != cfg.YTChannelID {
		log.Printf("youtube channel mismatch token=%s env=%s", mine, cfg.YTChannelID)
		return
	}
	poller := &youtube.Poller{
		Client:     yt,
		ChannelID:  cfg.YTChannelID,
		Keyword:    cfg.Keyword,
		InsideWord: cfg.InsideWord,
		Fuzzy:      cfg.Fuzzy,
		ReplyText:  cfg.YTReplyText,
		LinkURL:    cfg.LinkURL,
		Lookback:   time.Duration(cfg.YTLookbackHours) * time.Hour,
		Interval:   time.Duration(cfg.YTPollSeconds) * time.Second,
		MaxReplies: cfg.YTMaxReplies,
		Seen:       dedup.New(8192),
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		poller.Run(ctx)
	}()
	log.Printf("youtube poll on channel=%s every=%ds", cfg.YTChannelID, cfg.YTPollSeconds)
}

func startTikTok(ctx context.Context, cfg config.Config, wg *sync.WaitGroup) {
	tt := tiktok.New(cfg.TTAPIBaseURL, cfg.TTClientKey, cfg.TTClientSecret, cfg.TTRefreshToken, nil)
	mineCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	_, _, _, mineErr := tt.ListVideos(mineCtx, cfg.TTOpenID, "")
	cancel()
	if mineErr != nil {
		log.Printf("tiktok account check failed: %s", mineErr.Error())
	}
	if mine := tt.OpenID(); mine != "" && mine != cfg.TTOpenID {
		log.Printf("tiktok account mismatch token=%s env=%s", mine, cfg.TTOpenID)
		return
	}
	poller := &tiktok.Poller{
		Client:     tt,
		OpenID:     cfg.TTOpenID,
		Keyword:    cfg.Keyword,
		InsideWord: cfg.InsideWord,
		Fuzzy:      cfg.Fuzzy,
		ReplyText:  cfg.TTReplyText,
		LinkURL:    cfg.LinkURL,
		Lookback:   time.Duration(cfg.TTLookbackHours) * time.Hour,
		Interval:   time.Duration(cfg.TTPollSeconds) * time.Second,
		MaxReplies: cfg.TTMaxReplies,
		Seen:       dedup.New(8192),
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		poller.Run(ctx)
	}()
	log.Printf("tiktok poll on open_id=%s every=%ds", cfg.TTOpenID, cfg.TTPollSeconds)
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
