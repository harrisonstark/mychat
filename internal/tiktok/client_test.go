package tiktok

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

func TestListCommentsAndReply(t *testing.T) {
	var tokenHits atomic.Int32
	var replyBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open_api/v1.3/tt_user/oauth2/refresh_token/" {
			tokenHits.Add(1)
			if r.Header.Get("Access-Token") != "" {
				t.Error("refresh sent an access token")
			}
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"grant_type":"refresh_token"`) {
				t.Errorf("refresh body %s", body)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"message":"OK","data":{"access_token":"act.access","expires_in":86400,"open_id":"open-id-123456","refresh_token":"refresh-token-0123456789"}}`))
			return
		}
		if r.Header.Get("Access-Token") != "act.access" {
			t.Errorf("access token %q", r.Header.Get("Access-Token"))
		}
		if strings.Contains(r.URL.RawQuery, "act.access") {
			t.Error("access token leaked into the url")
		}
		switch {
		case r.URL.Path == "/open_api/v1.3/business/comment/list/":
			if r.URL.Query().Get("video_id") != "6990565363377392901" {
				t.Errorf("video %s", r.URL.Query().Get("video_id"))
			}
			if r.URL.Query().Get("include_replies") != "true" {
				t.Errorf("include_replies %s", r.URL.Query().Get("include_replies"))
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"OK","data":{"comments":[{"comment_id":6990565363377392902,"video_id":"6990565363377392901","unique_identifier":"fan-1","text":"MATCH please","owner":false,"status":"PUBLIC","replies":0,"create_time":"1766070000"}],"has_more":false,"cursor":1}}`))
		case r.URL.Path == "/open_api/v1.3/business/comment/reply/create/" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			replyBody.Store(string(body))
			_, _ = w.Write([]byte(`{"code":0,"message":"OK","data":{"comment_id":"6990565363377392999"}}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewWithTokenURL(srv.URL, srv.URL+"/open_api/v1.3/tt_user/oauth2/refresh_token/", "client-key", "client-secret", "refresh-token-0123456789", nil)
	c.sleep = func(time.Duration) {}
	comments, _, _, err := c.ListComments(context.Background(), "open-id-123456", "6990565363377392901", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].Text != "MATCH please" || comments[0].ID != "6990565363377392902" {
		t.Fatalf("comments %#v", comments)
	}
	if err := c.Reply(context.Background(), "open-id-123456", "6990565363377392901", "6990565363377392902", "Thanks\n\nhttps://example.com"); err != nil {
		t.Fatal(err)
	}
	got, _ := replyBody.Load().(string)
	var parsed struct {
		CommentID string `json:"comment_id"`
		Text      string `json:"text"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.CommentID != "6990565363377392902" || parsed.Text == "" {
		t.Fatalf("reply %s", got)
	}
	if tokenHits.Load() != 1 {
		t.Fatalf("token hits %d", tokenHits.Load())
	}
	if c.OpenID() != "open-id-123456" {
		t.Fatalf("open id %s", c.OpenID())
	}
}

func TestReplyRefusesBadID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("tiktok was called")
	}))
	defer srv.Close()
	c := NewWithTokenURL(srv.URL, srv.URL+"/open_api/v1.3/tt_user/oauth2/refresh_token/", "client-key", "client-secret", "refresh-token-0123456789", nil)
	if err := c.Reply(context.Background(), "open-id-123456", "6990565363377392901", "../admin", "hello"); err == nil {
		t.Fatal("expected refusal")
	}
}

func TestReplyDoesNotRetry(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open_api/v1.3/tt_user/oauth2/refresh_token/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"tok","expires_in":3600,"open_id":"open-id-123456"}}`))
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
	c := NewWithTokenURL(srv.URL, srv.URL+"/open_api/v1.3/tt_user/oauth2/refresh_token/", "client-key", "client-secret", "refresh-token-0123456789", nil)
	c.sleep = func(time.Duration) {}
	if err := c.Reply(context.Background(), "open-id-123456", "6990565363377392901", "6990565363377392902", "hello"); err == nil {
		t.Fatal("expected error")
	}
	if posts.Load() != 1 {
		t.Fatalf("posts %d", posts.Load())
	}
}

func TestEnvelopeErrorOnHTTP200(t *testing.T) {
	err := decodeAPI(200, []byte(`{"code":40105,"message":"Access token is invalid"}`), nil)
	if !IsAuth(err) {
		t.Fatalf("%v", err)
	}
	expired := decodeAPI(200, []byte(`{"code":40103,"message":"Refresh token expired"}`), nil)
	if !IsAuth(expired) {
		t.Fatalf("%v", expired)
	}
	quota := decodeAPI(200, []byte(`{"code":40100,"message":"Too many requests"}`), nil)
	if !IsQuota(quota) || IsTemporary(quota) {
		t.Fatalf("%v", quota)
	}
}

func TestParseUnixMillis(t *testing.T) {
	got := parseUnix("1766070000000")
	if got.IsZero() || got.Unix() != 1766070000 {
		t.Fatalf("parsed %v", got)
	}
}
