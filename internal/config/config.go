package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	DefaultPort         = 53117
	DefaultKeyword      = "INFO"
	DefaultInvite       = "Thanks for commenting."
	DefaultLinkTitle    = "Open"
	DefaultSentText     = "@{user} sent!"
	DefaultBlockedText  = "Hey @{user}, we could not send a DM. Message us {keyword} and we will reply there."
	DefaultQuietOver    = 20
	DefaultGraphHost    = "https://graph.facebook.com"
	DefaultGraphVersion = "v27.0"
)

type Config struct {
	AppSecret     string
	VerifyToken   string
	AccessToken   string
	IGUserID      string
	IGUsername    string
	Keyword       string
	InsideWord    bool
	Fuzzy         bool
	Comments      bool
	LiveComments  bool
	DMs           bool
	InviteText    string
	LinkTitle     string
	LinkURL       string
	PublicOnSent  bool
	PublicSent    string
	PublicOnBlock bool
	PublicBlocked string
	QuietOver     int
	GraphVersion  string
	GraphBaseURL  string
	Bind          string
	Port          int
	RefreshToken  bool
}

func (c Config) Addr() string {
	return net.JoinHostPort(c.Bind, strconv.Itoa(c.Port))
}

func Load() (Config, error) {
	cfg := Config{
		AppSecret:     strings.TrimSpace(os.Getenv("META_APP_SECRET")),
		VerifyToken:   strings.TrimSpace(os.Getenv("META_VERIFY_TOKEN")),
		AccessToken:   strings.TrimSpace(os.Getenv("IG_ACCESS_TOKEN")),
		IGUserID:      strings.TrimSpace(os.Getenv("IG_USER_ID")),
		IGUsername:    strings.TrimPrefix(strings.TrimSpace(os.Getenv("IG_USERNAME")), "@"),
		Keyword:       envOr("KEYWORD", DefaultKeyword),
		InsideWord:    flag("MATCH_INSIDE_WORD", "off"),
		Fuzzy:         flag("MATCH_FUZZY", "off"),
		Comments:      flag("COMMENTS", "on"),
		LiveComments:  flag("LIVE_COMMENTS", "off"),
		DMs:           flag("DMS", "off"),
		InviteText:    envOr("INVITE_TEXT", DefaultInvite),
		LinkTitle:     envOr("LINK_TITLE", ""),
		LinkURL:       envOr("LINK_URL", ""),
		PublicOnSent:  flag("PUBLIC_ON_SENT", "off"),
		PublicSent:    envOr("PUBLIC_SENT_TEXT", DefaultSentText),
		PublicOnBlock: flag("PUBLIC_ON_BLOCKED", "off"),
		PublicBlocked: envOr("PUBLIC_BLOCKED_TEXT", DefaultBlockedText),
		GraphVersion:  envOr("GRAPH_API_VERSION", DefaultGraphVersion),
		GraphBaseURL:  strings.TrimRight(envOr("GRAPH_BASE_URL", DefaultGraphHost), "/"),
		Bind:          envOr("BIND", "0.0.0.0"),
		RefreshToken:  flag("IG_TOKEN_REFRESH", "off"),
	}
	if cfg.LinkURL != "" && cfg.LinkTitle == "" {
		cfg.LinkTitle = DefaultLinkTitle
	}

	quietText := envOr("PUBLIC_QUIET_OVER", strconv.Itoa(DefaultQuietOver))
	quiet, err := strconv.Atoi(quietText)
	if err != nil || quiet < 0 || quiet > 2000 {
		return Config{}, fmt.Errorf("PUBLIC_QUIET_OVER must be 0-2000")
	}
	cfg.QuietOver = quiet

	portText := envOr("PORT", strconv.Itoa(DefaultPort))
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("PORT must be 1-65535")
	}
	cfg.Port = port

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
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
	if !keyword(c.Keyword) {
		return fmt.Errorf("KEYWORD must be 1-64 letters or digits")
	}
	if !c.Comments && !c.LiveComments && !c.DMs {
		return fmt.Errorf("turn on COMMENTS, LIVE_COMMENTS, or DMS")
	}
	if c.InviteText == "" || len(c.InviteText) > 640 {
		return fmt.Errorf("INVITE_TEXT must be 1-640 bytes")
	}
	if c.LinkURL != "" {
		if !buttonTitle(c.LinkTitle) {
			return fmt.Errorf("LINK_TITLE must be 1-20 characters")
		}
		if err := linkURL(c.LinkURL); err != nil {
			return err
		}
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
	if err := allowedGraph(c.GraphBaseURL); err != nil {
		return err
	}
	if net.ParseIP(c.Bind) == nil {
		return fmt.Errorf("BIND must be an IP address")
	}
	return nil
}

func envOr(key, fallback string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	return v
}

func flag(key, fallback string) bool {
	return strings.EqualFold(envOr(key, fallback), "on")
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

func linkURL(raw string) error {
	if len(raw) > 500 {
		return fmt.Errorf("LINK_URL must be an https URL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("LINK_URL must be an https URL")
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("LINK_URL must be an https URL")
	}
	return nil
}

func keyword(s string) bool {
	if len(s) < 1 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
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
