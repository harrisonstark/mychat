package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mychat/internal/dedup"
)

const (
	testSecret = "app-secret-0123456789abcdef"
	testToken  = "verify-token-0123456789abcd"
	testUser   = "17890000000000000"
)

func sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func comment(text string) []byte {
	return []byte(`{"object":"instagram","entry":[{"id":"` + testUser + `","changes":[{"field":"comments","value":{"id":"17990000000000001","text":"` + text + `","from":{"id":"555","username":"fan"}}}]}]}`)
}

func newHandler(opt Options, submit func(Job) error) *Handler {
	return &Handler{
		AppSecret:   testSecret,
		VerifyToken: testToken,
		IGUserID:    testUser,
		Opt:         opt,
		Seen:        dedup.New(8),
		Submit:      submit,
	}
}

func baseOpt() Options {
	return Options{Keyword: "INFO", Comments: true, QuietOver: 20}
}

func post(t *testing.T, h http.Handler, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", sign(body, testSecret))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestVerifyChallenge(t *testing.T) {
	h := newHandler(baseOpt(), func(Job) error { return nil })
	req := httptest.NewRequest(http.MethodGet, "/webhook?hub.mode=subscribe&hub.verify_token="+testToken+"&hub.challenge=987654", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "987654" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
	bad := httptest.NewRequest(http.MethodGet, "/webhook?hub.mode=subscribe&hub.verify_token=nope&hub.challenge=987654", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, bad)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestCommentSendsOneDM(t *testing.T) {
	var got Job
	calls := 0
	h := newHandler(baseOpt(), func(job Job) error {
		calls++
		got = job
		return nil
	})
	rec := post(t, h, comment("please INFO!"))
	if rec.Code != http.StatusOK || got.Kind != KindInvite || got.Target != "17990000000000001" || got.User != "fan" || got.Quiet {
		t.Fatalf("status %d job %#v", rec.Code, got)
	}
	rec = post(t, h, comment("please INFO!"))
	if rec.Code != http.StatusOK || calls != 1 {
		t.Fatalf("retry status %d calls %d", rec.Code, calls)
	}
}

func TestMatchToggles(t *testing.T) {
	strict := newHandler(baseOpt(), func(Job) error {
		t.Fatal("submitted")
		return nil
	})
	for _, text := range []string{"information", "infp"} {
		if rec := post(t, strict, comment(text)); rec.Code != http.StatusOK {
			t.Fatalf("%s status %d", text, rec.Code)
		}
	}

	loose := baseOpt()
	loose.InsideWord = true
	loose.Fuzzy = true
	var got Job
	h := newHandler(loose, func(job Job) error {
		got = job
		return nil
	})
	long := "I really want some infp on this whole thing"
	if rec := post(t, h, comment(long)); rec.Code != http.StatusOK || !got.Quiet {
		t.Fatalf("status %d job %#v", rec.Code, got)
	}
	var exact Job
	inside := newHandler(loose, func(job Job) error {
		exact = job
		return nil
	})
	if rec := post(t, inside, comment("information please and thanks a lot")); rec.Code != http.StatusOK || exact.Quiet {
		t.Fatalf("inside job %#v", exact)
	}
}

func TestDMToggle(t *testing.T) {
	body := []byte(`{"object":"instagram","entry":[{"id":"` + testUser + `","messaging":[{"sender":{"id":"555"},"recipient":{"id":"` + testUser + `"},"timestamp":1,"message":{"mid":"mid-9","text":"INFO"}}]}]}`)
	off := newHandler(baseOpt(), func(Job) error {
		t.Fatal("submitted")
		return nil
	})
	if rec := post(t, off, body); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	opt := baseOpt()
	opt.DMs = true
	var got Job
	on := newHandler(opt, func(job Job) error {
		got = job
		return nil
	})
	if rec := post(t, on, body); rec.Code != http.StatusOK || got.Kind != KindDirect || got.Target != "555" {
		t.Fatalf("status %d job %#v", rec.Code, got)
	}
}

func TestRejectsBadSignature(t *testing.T) {
	h := newHandler(baseOpt(), func(Job) error {
		t.Fatal("submitted")
		return nil
	})
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(comment("INFO")))
	req.Header.Set("X-Hub-Signature-256", sign(comment("INFO"), "wrong-secret"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestHealth(t *testing.T) {
	h := newHandler(baseOpt(), func(Job) error { return nil })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("health %d %q", rec.Code, rec.Body.String())
	}
}
