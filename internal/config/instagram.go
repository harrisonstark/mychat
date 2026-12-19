package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

func loadInstagram(cfg *Config) {
	cfg.AppSecret = strings.TrimSpace(os.Getenv("META_APP_SECRET"))
	cfg.VerifyToken = strings.TrimSpace(os.Getenv("META_VERIFY_TOKEN"))
	cfg.AccessToken = strings.TrimSpace(os.Getenv("IG_ACCESS_TOKEN"))
	cfg.IGUserID = strings.TrimSpace(os.Getenv("IG_USER_ID"))
	cfg.IGUsername = strings.TrimPrefix(strings.TrimSpace(os.Getenv("IG_USERNAME")), "@")
	cfg.Comments = flag("COMMENTS", "on")
	cfg.LiveComments = flag("LIVE_COMMENTS", "off")
	cfg.DMs = flag("DMS", "off")
	cfg.PublicOnSent = flag("PUBLIC_ON_SENT", "off")
	cfg.PublicSent = envOr("PUBLIC_SENT_TEXT", DefaultSentText)
	cfg.PublicOnBlock = flag("PUBLIC_ON_BLOCKED", "off")
	cfg.PublicBlocked = envOr("PUBLIC_BLOCKED_TEXT", DefaultBlockedText)
	cfg.GraphVersion = envOr("GRAPH_API_VERSION", DefaultGraphVersion)
	cfg.GraphBaseURL = strings.TrimRight(envOr("GRAPH_BASE_URL", DefaultGraphHost), "/")
	cfg.RefreshToken = flag("IG_TOKEN_REFRESH", "off")
}

func (c Config) validateInstagram() error {
	if !c.Instagram {
		return nil
	}
	if n := len(c.AppSecret); n < 32 {
		return fmt.Errorf("META_APP_SECRET is %d characters, need at least 32", n)
	}
	if n := len(c.VerifyToken); n < 24 {
		return fmt.Errorf("META_VERIFY_TOKEN is %d characters, need at least 24", n)
	}
	if n := len(c.AccessToken); n < 40 {
		return fmt.Errorf("IG_ACCESS_TOKEN is %d characters, need at least 40", n)
	}
	if !digits(c.IGUserID) {
		return fmt.Errorf("IG_USER_ID must be 5-32 digits, got %d characters", len(c.IGUserID))
	}
	if c.IGUsername != "" && !username(c.IGUsername) {
		return fmt.Errorf("IG_USERNAME must be an Instagram username")
	}
	if !c.Comments && !c.LiveComments && !c.DMs {
		return fmt.Errorf("turn on COMMENTS, LIVE_COMMENTS, or DMS")
	}
	if c.LinkURL != "" && !buttonTitle(c.LinkTitle) {
		return fmt.Errorf("LINK_TITLE must be 1-20 characters")
	}
	if c.PublicOnSent && !publicText(c.PublicSent) {
		return fmt.Errorf("PUBLIC_SENT_TEXT must be 1-1000 characters without line breaks")
	}
	if c.PublicOnBlock && !publicText(c.PublicBlocked) {
		return fmt.Errorf("PUBLIC_BLOCKED_TEXT must be 1-1000 characters without line breaks")
	}
	if !version(c.GraphVersion) {
		return fmt.Errorf("GRAPH_API_VERSION must look like v27.0")
	}
	return allowedGraph(c.GraphBaseURL)
}

func digits(s string) bool {
	if len(s) < 5 || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func username(s string) bool {
	if len(s) < 1 || len(s) > 30 {
		return false
	}
	for _, r := range s {
		if r > unicode.MaxASCII || (!unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.' && r != '_') {
			return false
		}
	}
	return true
}

func buttonTitle(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 20 || strings.ContainsAny(s, "\r\n") {
		return false
	}
	return true
}

func publicText(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 1000 || strings.ContainsAny(s, "\r\n") {
		return false
	}
	return true
}

func version(s string) bool {
	if len(s) < 4 || s[0] != 'v' {
		return false
	}
	dot := strings.IndexByte(s, '.')
	if dot <= 1 || dot == len(s)-1 {
		return false
	}
	for i, c := range s {
		if i == 0 || i == dot {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func allowedGraph(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Scheme != "https" || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.User != nil {
		return fmt.Errorf("GRAPH_BASE_URL must be https://graph.instagram.com or https://graph.facebook.com")
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("GRAPH_BASE_URL must be https://graph.instagram.com or https://graph.facebook.com")
	}
	switch strings.ToLower(u.Hostname()) {
	case "graph.instagram.com", "graph.facebook.com":
		return nil
	default:
		return fmt.Errorf("GRAPH_BASE_URL host is not allowed")
	}
}
