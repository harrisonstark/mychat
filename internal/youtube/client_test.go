package youtube

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestListThreadsAndReply(t *testing.T) {
	var tokenHits atomic.Int32
	var replyBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			tokenHits.Add(1)
			if r.Header.Get("Authorization") != "" {
				t.Error("refresh sent a bearer token")
			}
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), "grant_type=refresh_token") {
				t.Errorf("refresh body %s", body)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"ya29.access","expires_in":3600}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer ya29.access" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		if strings.Contains(r.URL.RawQuery, "access_token") {
			t.Error("access token leaked into the url")
		}
		switch {
		case r.URL.Path == "/youtube/v3/commentThreads":
			if r.URL.Query().Get("allThreadsRelatedToChannelId") != "UCabcdefghijklmnopqrstuv" {
				t.Errorf("channel %s", r.URL.Query().Get("allThreadsRelatedToChannelId"))
			}
			if r.URL.Query().Get("textFormat") != "plainText" {
				t.Errorf("textFormat %s", r.URL.Query().Get("textFormat"))
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"UgxParent","snippet":{"videoId":"vid1","canReply":true,"totalReplyCount":0,"topLevelComment":{"id":"UgxParent","snippet":{"authorChannelId":{"value":"UCfanfanfanfanfanfanfanf"},"textOriginal":"MATCH please","publishedAt":"2026-12-18T12:00:00Z"}}}}]}`))
		case r.URL.Path == "/youtube/v3/comments" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			replyBody.Store(string(body))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"UgxReply"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewWithTokenURL(srv.URL, srv.URL+"/token", "client-id", "client-secret", "refresh-token-0123456789", nil)
	c.sleep = func(time.Duration) {}
	threads, next, err := c.ListThreads(context.Background(), "UCabcdefghijklmnopqrstuv", "")
	if err != nil {
		t.Fatal(err)
	}
	if next != "" || len(threads) != 1 || threads[0].Top.Text != "MATCH please" {
		t.Fatalf("threads %#v next %q", threads, next)
	}
	if err := c.Reply(context.Background(), "UgxParent", "Thanks\n\nhttps://example.com"); err != nil {
		t.Fatal(err)
	}
	got, _ := replyBody.Load().(string)
	var parsed struct {
		Snippet struct {
			ParentID     string `json:"parentId"`
			TextOriginal string `json:"textOriginal"`
		} `json:"snippet"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Snippet.ParentID != "UgxParent" || parsed.Snippet.TextOriginal == "" {
		t.Fatalf("reply %s", got)
	}
	if tokenHits.Load() != 1 {
		t.Fatalf("token hits %d", tokenHits.Load())
	}
}

func TestReplyRefusesBadID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("youtube was called")
	}))
	defer srv.Close()
	c := NewWithTokenURL(srv.URL, srv.URL+"/token", "client-id", "client-secret", "refresh-token-0123456789", nil)
	if err := c.Reply(context.Background(), "../admin", "hello"); err == nil {
		t.Fatal("expected refusal")
	}
}

func TestParseYouTubeTimeMillis(t *testing.T) {
	got := parseYouTubeTime("2026-12-18T19:00:00.000Z")
	if got.IsZero() || got.UTC().Format(time.RFC3339) != "2026-12-18T19:00:00Z" {
		t.Fatalf("parsed %v", got)
	}
}

func TestReplyDoesNotRetry(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
			return
		}
		if r.Method == http.MethodPost {
			posts.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c := NewWithTokenURL(srv.URL, srv.URL+"/token", "client-id", "client-secret", "refresh-token-0123456789", nil)
	c.sleep = func(time.Duration) {}
	if err := c.Reply(context.Background(), "UgxParent", "hello"); err == nil {
		t.Fatal("expected error")
	}
	if posts.Load() != 1 {
		t.Fatalf("posts %d", posts.Load())
	}
}

func TestQuotaAndAuthErrors(t *testing.T) {
	quota := youtubeFailure(403, []byte(`{"error":{"message":"quota","errors":[{"reason":"quotaExceeded"}]}}`))
	if !quota.Quota || quota.Temporary {
		t.Fatalf("%+v", quota)
	}
	auth := youtubeFailure(400, []byte(`{"error":"invalid_grant"}`))
	if !auth.Auth {
		t.Fatalf("%+v", auth)
	}
}
