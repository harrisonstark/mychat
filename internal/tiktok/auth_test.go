package tiktok

import "testing"

func TestRedirectOK(t *testing.T) {
	if err := redirectOK("https://example.com/tiktok/callback/"); err != nil {
		t.Fatal(err)
	}
	bad := []string{
		"http://example.com/tiktok/callback/",
		"https://example.com/tiktok/callback",
		"https://example.com:8443/tiktok/callback/",
		"https://example.com/tiktok/callback/?x=1",
	}
	for _, raw := range bad {
		if err := redirectOK(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestParseAuthPaste(t *testing.T) {
	code, state := parseAuthPaste("https://example.com/tiktok/callback/?code=abc123&state=xyz")
	if code != "abc123" || state != "xyz" {
		t.Fatalf("code %q state %q", code, state)
	}
	code, state = parseAuthPaste("plain-code")
	if code != "plain-code" || state != "" {
		t.Fatalf("code %q state %q", code, state)
	}
}
