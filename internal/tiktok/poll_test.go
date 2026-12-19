package tiktok

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"mychat/internal/dedup"
)

func TestPollRepliesOncePerPersonPerVideo(t *testing.T) {
	var replies atomic.Int32
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	recent := strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open_api/v1.3/tt_user/oauth2/refresh_token/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"tok","expires_in":3600,"open_id":"open-id-123456"}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/video/list/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"videos":[{"item_id":"6990565363377392901","create_time":"1766000000"}],"has_more":false}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/comment/list/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"comments":[
				{"comment_id":"11","video_id":"6990565363377392901","unique_identifier":"fan-1","text":"MATCH","owner":false,"status":"PUBLIC","replies":0,"create_time":"` + recent + `"},
				{"comment_id":"12","video_id":"6990565363377392901","unique_identifier":"fan-1","text":"please MATCH","owner":false,"status":"PUBLIC","replies":0,"create_time":"` + recent + `"}
			],"has_more":false}}`))
			return
		}
		if r.Method == http.MethodPost {
			replies.Add(1)
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := testPoller(srv.URL, now)
	p.poll(context.Background())
	if replies.Load() != 1 {
		t.Fatalf("replies %d", replies.Load())
	}
}

func TestPollSkipsOwnInviteAndOldComments(t *testing.T) {
	var replies atomic.Int32
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	recent := strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)
	old := strconv.FormatInt(now.Add(-48*time.Hour).Unix(), 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open_api/v1.3/tt_user/oauth2/refresh_token/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"tok","expires_in":3600,"open_id":"open-id-123456"}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/video/list/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"videos":[{"item_id":"6990565363377392901","create_time":"1766000000"}],"has_more":false}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/comment/list/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"comments":[
				{"comment_id":"21","video_id":"6990565363377392901","unique_identifier":"owner-1","text":"MATCHFREEYEAR","owner":true,"status":"PUBLIC","replies":0,"create_time":"` + recent + `"},
				{"comment_id":"22","video_id":"6990565363377392901","unique_identifier":"fan-1","text":"MATCH","owner":false,"status":"PUBLIC","replies":0,"create_time":"` + old + `"},
				{"comment_id":"23","video_id":"6990565363377392901","unique_identifier":"fan-2","text":"MATCH","owner":false,"status":"PUBLIC","replies":1,"create_time":"` + recent + `","reply_list":[{"comment_id":"24","parent_comment_id":"23","unique_identifier":"owner-1","text":"Thanks\n\nhttps://example.com/welcome","owner":true,"status":"PUBLIC","create_time":"` + recent + `"}]}
			],"has_more":false}}`))
			return
		}
		if r.Method == http.MethodPost {
			replies.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := testPoller(srv.URL, now)
	p.poll(context.Background())
	if replies.Load() != 0 {
		t.Fatalf("replies %d", replies.Load())
	}
}

func TestPollMatchesNestedReplyOnParent(t *testing.T) {
	var parent atomic.Value
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	recent := strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open_api/v1.3/tt_user/oauth2/refresh_token/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"tok","expires_in":3600,"open_id":"open-id-123456"}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/video/list/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"videos":[{"item_id":"6990565363377392901","create_time":"1766000000"}],"has_more":false}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/comment/list/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"comments":[{"comment_id":"31","video_id":"6990565363377392901","unique_identifier":"fan-9","text":"nice video","owner":false,"status":"PUBLIC","replies":1,"create_time":"` + recent + `","reply_list":[{"comment_id":"32","parent_comment_id":"31","unique_identifier":"fan-1","text":"MATCH","owner":false,"status":"PUBLIC","create_time":"` + recent + `"}]}],"has_more":false}}`))
			return
		}
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			var parsed struct {
				CommentID string `json:"comment_id"`
			}
			_ = json.Unmarshal(body, &parsed)
			parent.Store(parsed.CommentID)
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := testPoller(srv.URL, now)
	p.poll(context.Background())
	got, _ := parent.Load().(string)
	if got != "31" {
		t.Fatalf("parent %q", got)
	}
}

func TestPollFetchesTruncatedReplies(t *testing.T) {
	var listed atomic.Int32
	var replies atomic.Int32
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	recent := strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open_api/v1.3/tt_user/oauth2/refresh_token/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"tok","expires_in":3600,"open_id":"open-id-123456"}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/video/list/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"videos":[{"item_id":"6990565363377392901","create_time":"1766000000"}],"has_more":false}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/comment/list/" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"comments":[{"comment_id":"41","video_id":"6990565363377392901","unique_identifier":"fan-9","text":"nice","owner":false,"status":"PUBLIC","replies":6,"create_time":"` + recent + `","reply_list":[{"comment_id":"42","parent_comment_id":"41","unique_identifier":"owner-1","text":"thanks","owner":true,"status":"PUBLIC","create_time":"` + recent + `"}]}],"has_more":false}}`))
			return
		}
		if r.URL.Path == "/open_api/v1.3/business/comment/reply/list/" {
			listed.Add(1)
			_, _ = w.Write([]byte(`{"code":0,"data":{"comments":[
				{"comment_id":"42","parent_comment_id":"41","unique_identifier":"owner-1","text":"thanks","owner":true,"status":"PUBLIC","create_time":"` + recent + `"},
				{"comment_id":"47","parent_comment_id":"41","unique_identifier":"fan-1","text":"MATCH","owner":false,"status":"PUBLIC","create_time":"` + recent + `"}
			],"has_more":false}}`))
			return
		}
		if r.Method == http.MethodPost {
			replies.Add(1)
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := testPoller(srv.URL, now)
	p.poll(context.Background())
	if listed.Load() != 1 || replies.Load() != 1 {
		t.Fatalf("listed %d replies %d", listed.Load(), replies.Load())
	}
}

func TestMatchThreadSkipsOwner(t *testing.T) {
	thread := Comment{
		ID:        "11",
		AuthorID:  "owner-1",
		Owner:     true,
		Text:      "MATCHFREEYEAR",
		CreatedAt: time.Now(),
	}
	if _, ok := matchThread(thread, nil, "6990565363377392901", "MATCH", false, false, "https://example.com/welcome", "Thanks\n\nhttps://example.com/welcome", time.Now().Add(-time.Hour)); ok {
		t.Fatal("own comment matched")
	}
}

func TestMatchThreadSkipsInviteTextWithoutOwnerFlag(t *testing.T) {
	thread := Comment{
		ID:        "11",
		AuthorID:  "owner-1",
		Text:      "Thanks\n\nhttps://example.com/welcome",
		CreatedAt: time.Now(),
	}
	if _, ok := matchThread(thread, nil, "6990565363377392901", "MATCH", false, false, "https://example.com/welcome", "Thanks\n\nhttps://example.com/welcome", time.Now().Add(-time.Hour)); ok {
		t.Fatal("invite text matched")
	}
}

func testPoller(base string, now time.Time) *Poller {
	return &Poller{
		Client:    NewWithTokenURL(base, base+"/open_api/v1.3/tt_user/oauth2/refresh_token/", "client-key", "client-secret", "refresh-token-0123456789", nil),
		OpenID:    "open-id-123456",
		Keyword:   "MATCH",
		ReplyText: "Thanks\n\nhttps://example.com/welcome",
		LinkURL:   "https://example.com/welcome",
		Lookback:  24 * time.Hour,
		Interval:  15 * time.Second,
		Seen:      dedup.New(32),
		Now:       func() time.Time { return now },
		Log:       func(string, ...any) {},
	}
}
