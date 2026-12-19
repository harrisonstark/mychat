package youtube

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"mychat/internal/dedup"
)

func TestPollRepliesOncePerPersonPerVideo(t *testing.T) {
	var replies atomic.Int32
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
			return
		}
		if r.URL.Path == "/youtube/v3/commentThreads" {
			_, _ = w.Write([]byte(`{"items":[
				{"id":"UgxOne","snippet":{"videoId":"vid1","canReply":true,"totalReplyCount":0,"topLevelComment":{"id":"UgxOne","snippet":{"authorChannelId":{"value":"UCfanfanfanfanfanfanfanf"},"textOriginal":"MATCH","publishedAt":"2026-12-18T19:00:00Z"}}}},
				{"id":"UgxTwo","snippet":{"videoId":"vid1","canReply":true,"totalReplyCount":0,"topLevelComment":{"id":"UgxTwo","snippet":{"authorChannelId":{"value":"UCfanfanfanfanfanfanfanf"},"textOriginal":"please MATCH","publishedAt":"2026-12-18T19:05:00Z"}}}}
			]}`))
			return
		}
		if r.Method == http.MethodPost {
			replies.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := &Poller{
		Client:    NewWithTokenURL(srv.URL, srv.URL+"/token", "client-id", "client-secret", "refresh-token-0123456789", nil),
		ChannelID: "UCabcdefghijklmnopqrstuv",
		Keyword:   "MATCH",
		ReplyText: "Thanks\n\nhttps://example.com/welcome",
		LinkURL:   "https://example.com/welcome",
		Lookback:  24 * time.Hour,
		Interval:  15 * time.Second,
		Seen:      dedup.New(32),
		Now:       func() time.Time { return now },
		Log:       func(string, ...any) {},
	}
	p.poll(context.Background())
	if replies.Load() != 1 {
		t.Fatalf("replies %d", replies.Load())
	}
}

func TestPollSkipsOwnInviteAndOldComments(t *testing.T) {
	var replies atomic.Int32
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
			return
		}
		if r.URL.Path == "/youtube/v3/commentThreads" {
			_, _ = w.Write([]byte(`{"items":[
				{"id":"UgxOwn","snippet":{"videoId":"vid1","canReply":true,"totalReplyCount":0,"topLevelComment":{"id":"UgxOwn","snippet":{"authorChannelId":{"value":"UCabcdefghijklmnopqrstuv"},"textOriginal":"MATCHFREEYEAR","publishedAt":"2026-12-18T19:00:00Z"}}}},
				{"id":"UgxOld","snippet":{"videoId":"vid1","canReply":true,"totalReplyCount":0,"topLevelComment":{"id":"UgxOld","snippet":{"authorChannelId":{"value":"UCfanfanfanfanfanfanfanf"},"textOriginal":"MATCH","publishedAt":"2026-12-16T19:00:00Z"}}}},
				{"id":"UgxDone","snippet":{"videoId":"vid2","canReply":true,"totalReplyCount":1,"topLevelComment":{"id":"UgxDone","snippet":{"authorChannelId":{"value":"UCotherotherotherotheroth"},"textOriginal":"MATCH","publishedAt":"2026-12-18T19:00:00Z"}}},"replies":{"comments":[{"id":"UgxDone.r","snippet":{"authorChannelId":{"value":"UCabcdefghijklmnopqrstuv"},"textOriginal":"Thanks\n\nhttps://example.com/welcome","publishedAt":"2026-12-18T19:01:00Z"}}]}}
			]}`))
			return
		}
		if r.Method == http.MethodPost {
			replies.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := &Poller{
		Client:    NewWithTokenURL(srv.URL, srv.URL+"/token", "client-id", "client-secret", "refresh-token-0123456789", nil),
		ChannelID: "UCabcdefghijklmnopqrstuv",
		Keyword:   "MATCH",
		ReplyText: "Thanks\n\nhttps://example.com/welcome",
		LinkURL:   "https://example.com/welcome",
		Lookback:  24 * time.Hour,
		Seen:      dedup.New(32),
		Now:       func() time.Time { return now },
		Log:       func(string, ...any) {},
	}
	p.poll(context.Background())
	if replies.Load() != 0 {
		t.Fatalf("replies %d", replies.Load())
	}
}

func TestPollMatchesNestedReplyOnParent(t *testing.T) {
	var parent atomic.Value
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
			return
		}
		if r.URL.Path == "/youtube/v3/commentThreads" {
			_, _ = w.Write([]byte(`{"items":[{"id":"UgxParent","snippet":{"videoId":"vid9","canReply":true,"totalReplyCount":1,"topLevelComment":{"id":"UgxParent","snippet":{"authorChannelId":{"value":"UCotherotherotherotheroth"},"textOriginal":"nice video","publishedAt":"2026-12-18T18:00:00Z"}}},"replies":{"comments":[{"id":"UgxParent.r1","snippet":{"authorChannelId":{"value":"UCfanfanfanfanfanfanfanf"},"textOriginal":"MATCH","publishedAt":"2026-12-18T19:00:00Z"}}]}}]}`))
			return
		}
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			var parsed struct {
				Snippet struct {
					ParentID string `json:"parentId"`
				} `json:"snippet"`
			}
			_ = json.Unmarshal(body, &parsed)
			parent.Store(parsed.Snippet.ParentID)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := &Poller{
		Client:    NewWithTokenURL(srv.URL, srv.URL+"/token", "client-id", "client-secret", "refresh-token-0123456789", nil),
		ChannelID: "UCabcdefghijklmnopqrstuv",
		Keyword:   "MATCH",
		ReplyText: "Thanks\n\nhttps://example.com/welcome",
		LinkURL:   "https://example.com/welcome",
		Lookback:  24 * time.Hour,
		Seen:      dedup.New(32),
		Now:       func() time.Time { return now },
		Log:       func(string, ...any) {},
	}
	p.poll(context.Background())
	got, _ := parent.Load().(string)
	if got != "UgxParent" {
		t.Fatalf("parent %q", got)
	}
}

func TestPollFetchesTruncatedReplies(t *testing.T) {
	var listed atomic.Int32
	var replies atomic.Int32
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
			return
		}
		if r.URL.Path == "/youtube/v3/commentThreads" {
			_, _ = w.Write([]byte(`{"items":[{"id":"UgxParent","snippet":{"videoId":"vid1","canReply":true,"totalReplyCount":6,"topLevelComment":{"id":"UgxParent","snippet":{"authorChannelId":{"value":"UCotherotherotherotheroth"},"textOriginal":"nice","publishedAt":"2026-12-18T18:00:00.000Z"}}},"replies":{"comments":[{"id":"UgxParent.r1","snippet":{"authorChannelId":{"value":"UCabcdefghijklmnopqrstuv"},"textOriginal":"thanks","publishedAt":"2026-12-18T18:10:00.000Z"}}]}}]}`))
			return
		}
		if r.URL.Path == "/youtube/v3/comments" && r.Method == http.MethodGet {
			listed.Add(1)
			_, _ = w.Write([]byte(`{"items":[
				{"id":"UgxParent.r1","snippet":{"authorChannelId":{"value":"UCabcdefghijklmnopqrstuv"},"textOriginal":"thanks","publishedAt":"2026-12-18T18:10:00.000Z"}},
				{"id":"UgxParent.r6","snippet":{"authorChannelId":{"value":"UCfanfanfanfanfanfanfanf"},"textOriginal":"MATCH","publishedAt":"2026-12-18T19:00:00.000Z"}}
			]}`))
			return
		}
		if r.Method == http.MethodPost {
			replies.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := &Poller{
		Client:    NewWithTokenURL(srv.URL, srv.URL+"/token", "client-id", "client-secret", "refresh-token-0123456789", nil),
		ChannelID: "UCabcdefghijklmnopqrstuv",
		Keyword:   "MATCH",
		ReplyText: "Thanks\n\nhttps://example.com/welcome",
		LinkURL:   "https://example.com/welcome",
		Lookback:  24 * time.Hour,
		Seen:      dedup.New(32),
		Now:       func() time.Time { return now },
		Log:       func(string, ...any) {},
	}
	p.poll(context.Background())
	if listed.Load() != 1 || replies.Load() != 1 {
		t.Fatalf("listed %d replies %d", listed.Load(), replies.Load())
	}
}

func TestPollSkipsOldMillisComment(t *testing.T) {
	var replies atomic.Int32
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
			return
		}
		if r.URL.Path == "/youtube/v3/commentThreads" {
			_, _ = w.Write([]byte(`{"items":[{"id":"UgxOld","snippet":{"videoId":"vid1","canReply":true,"totalReplyCount":0,"topLevelComment":{"id":"UgxOld","snippet":{"authorChannelId":{"value":"UCfanfanfanfanfanfanfanf"},"textOriginal":"MATCH","publishedAt":"2026-12-16T19:00:00.000Z"}}}}]}`))
			return
		}
		if r.Method == http.MethodPost {
			replies.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	p := &Poller{
		Client:    NewWithTokenURL(srv.URL, srv.URL+"/token", "client-id", "client-secret", "refresh-token-0123456789", nil),
		ChannelID: "UCabcdefghijklmnopqrstuv",
		Keyword:   "MATCH",
		ReplyText: "Thanks\n\nhttps://example.com/welcome",
		LinkURL:   "https://example.com/welcome",
		Lookback:  24 * time.Hour,
		Seen:      dedup.New(32),
		Now:       func() time.Time { return now },
		Log:       func(string, ...any) {},
	}
	p.poll(context.Background())
	if replies.Load() != 0 {
		t.Fatalf("replies %d", replies.Load())
	}
}

func TestMatchThreadSkipsChannelAuthor(t *testing.T) {
	thread := Thread{
		ID:      "Ugx1",
		VideoID: "vid",
		Top: Comment{
			ID:              "Ugx1",
			AuthorChannelID: "UCabcdefghijklmnopqrstuv",
			Text:            "MATCHFREEYEAR",
			PublishedAt:     time.Now(),
		},
	}
	if _, ok := matchThread(thread, nil, "UCabcdefghijklmnopqrstuv", "MATCH", false, false, time.Now().Add(-time.Hour)); ok {
		t.Fatal("own comment matched")
	}
}
