package meta

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testCopy() Copy {
	return Copy{Invite: "Thanks for commenting."}
}

func TestSendPlainTextWithoutLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v27.0/1789/messages") {
			t.Errorf("path %s", r.URL.Path)
		}
		if strings.Contains(r.URL.RawQuery, "access_token") || r.Header.Get("Authorization") != "Bearer secret-token" {
			t.Fatalf("auth leaked or missing %q", r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		var got struct {
			Recipient struct {
				CommentID string `json:"comment_id"`
			} `json:"recipient"`
			Message struct {
				Text       string `json:"text"`
				Attachment any    `json:"attachment"`
			} `json:"message"`
		}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		if got.Recipient.CommentID != "555" || got.Message.Text != "Thanks for commenting." || got.Message.Attachment != nil {
			t.Fatalf("%+v", got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := New(srv.URL, "v27.0", "secret-token", testCopy(), nil)
	if err := c.SendInvite("1789", "555"); err != nil {
		t.Fatal(err)
	}
}

func TestSendButtonWhenLinkSet(t *testing.T) {
	copy := testCopy()
	copy.LinkTitle = "example.com"
	copy.LinkURL = "https://example.com"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var got struct {
			Message struct {
				Text       string `json:"text"`
				Attachment struct {
					Payload struct {
						Text    string `json:"text"`
						Buttons []struct {
							Type  string `json:"type"`
							Title string `json:"title"`
							URL   string `json:"url"`
						} `json:"buttons"`
					} `json:"payload"`
				} `json:"attachment"`
			} `json:"message"`
		}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		b := got.Message.Attachment.Payload.Buttons
		if got.Message.Text != "" || len(b) != 1 || b[0].Type != "web_url" || b[0].URL != "https://example.com" {
			t.Fatalf("%+v", got.Message)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := New(srv.URL, "v27.0", "secret-token", copy, nil)
	if err := c.SendDirect("1789", "555"); err != nil {
		t.Fatal(err)
	}
}

func TestRestrictedAndFill(t *testing.T) {
	if Fill("@{user} sent!", "fan", "INFO") != "@fan sent!" {
		t.Fatal(Fill("@{user} sent!", "fan", "INFO"))
	}
	if Fill("Hey @{user}, send {keyword}", "bad name", "INFO") != "Hey, send INFO" {
		t.Fatal(Fill("Hey @{user}, send {keyword}", "bad name", "INFO"))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"outside of allowed window","code":10,"error_subcode":2534022}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "v27.0", "secret-token", testCopy(), nil)
	c.sleep = func(time.Duration) {}
	if err := c.SendInvite("1789", "555"); !IsRestricted(err) {
		t.Fatal(err)
	}
	if IsRestricted(&APIError{Status: 400, Code: 100, Message: "not the thread owner"}) {
		t.Fatal("thread owner is a different failure")
	}
}

func TestDoesNotFollowRedirects(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, "http://127.0.0.1/stolen", http.StatusFound)
	}))
	defer srv.Close()
	c := New(srv.URL, "v27.0", "secret-token", testCopy(), nil)
	if err := c.SendInvite("1789", "555"); err == nil || hits != 1 {
		t.Fatalf("err %v hits %d", err, hits)
	}
}

func TestRefusesNonNumericID(t *testing.T) {
	c := New("https://graph.facebook.com", "v27.0", "secret-token", testCopy(), nil)
	if err := c.SendInvite("../admin", "555"); err == nil {
		t.Fatal("expected error")
	}
}
