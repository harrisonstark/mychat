package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode"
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
	Instagram bool
	YouTube   bool
	TikTok    bool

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

	YTClientID      string
	YTClientSecret  string
	YTRefreshToken  string
	YTChannelID     string
	YTAPIBaseURL    string
	YTPollSeconds   int
	YTLookbackHours int
	YTMaxReplies    int
	YTReplyText     string

	TTClientKey     string
	TTClientSecret  string
	TTRefreshToken  string
	TTOpenID        string
	TTAPIBaseURL    string
	TTPollSeconds   int
	TTLookbackHours int
	TTMaxReplies    int
	TTReplyText     string
}

func (c Config) Addr() string {
	return net.JoinHostPort(c.Bind, strconv.Itoa(c.Port))
}

func Load() (Config, error) {
	cfg := Config{
		Keyword:    envOr("KEYWORD", DefaultKeyword),
		InsideWord: flag("MATCH_INSIDE_WORD", "off"),
		Fuzzy:      flag("MATCH_FUZZY", "off"),
		InviteText: envOr("INVITE_TEXT", DefaultInvite),
		LinkTitle:  envOr("LINK_TITLE", ""),
		LinkURL:    envOr("LINK_URL", ""),
		Bind:       envOr("BIND", "0.0.0.0"),
	}
	if cfg.LinkURL != "" && cfg.LinkTitle == "" {
		cfg.LinkTitle = DefaultLinkTitle
	}
	loadInstagram(&cfg)
	loadYouTube(&cfg)
	loadTikTok(&cfg)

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

	if err := cfg.choosePlatforms(); err != nil {
		return Config{}, err
	}
	if err := cfg.loadYouTubeLimits(); err != nil {
		return Config{}, err
	}
	if err := cfg.loadTikTokLimits(); err != nil {
		return Config{}, err
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func replyCopy(invite, link string) string {
	if link == "" {
		return invite
	}
	return invite + "\n\n" + link
}

func (c *Config) choosePlatforms() error {
	igSet := c.AppSecret != "" || c.VerifyToken != "" || c.AccessToken != "" || c.IGUserID != ""
	ytSet := c.YTClientID != "" || c.YTClientSecret != "" || c.YTRefreshToken != "" || c.YTChannelID != ""
	ttSet := c.TTClientKey != "" || c.TTClientSecret != "" || c.TTRefreshToken != "" || c.TTOpenID != ""
	c.Instagram = c.AppSecret != "" && c.VerifyToken != "" && c.AccessToken != "" && c.IGUserID != ""
	c.YouTube = c.YTClientID != "" && c.YTClientSecret != "" && c.YTRefreshToken != "" && c.YTChannelID != ""
	c.TikTok = c.TTClientKey != "" && c.TTClientSecret != "" && c.TTRefreshToken != "" && c.TTOpenID != ""
	if igSet && !c.Instagram {
		return fmt.Errorf("Instagram needs META_APP_SECRET, META_VERIFY_TOKEN, IG_ACCESS_TOKEN, and IG_USER_ID")
	}
	if ytSet && !c.YouTube {
		return fmt.Errorf("YouTube needs YT_CLIENT_ID, YT_CLIENT_SECRET, YT_REFRESH_TOKEN, and YT_CHANNEL_ID")
	}
	if ttSet && !c.TikTok {
		return fmt.Errorf("TikTok needs TT_CLIENT_KEY, TT_CLIENT_SECRET, TT_REFRESH_TOKEN, and TT_OPEN_ID")
	}
	if !c.Instagram && !c.YouTube && !c.TikTok {
		return fmt.Errorf("set Instagram secrets, YouTube secrets, TikTok secrets, or a combination")
	}
	return nil
}

func (c Config) validate() error {
	if err := c.validateInstagram(); err != nil {
		return err
	}
	if !keyword(c.Keyword) {
		return fmt.Errorf("KEYWORD must be 1-64 letters or digits")
	}
	if c.InviteText == "" || len(c.InviteText) > 640 {
		return fmt.Errorf("INVITE_TEXT must be 1-640 bytes")
	}
	if c.LinkURL != "" {
		if err := linkURL(c.LinkURL); err != nil {
			return err
		}
	}
	if err := c.validateYouTube(); err != nil {
		return err
	}
	if err := c.validateTikTok(); err != nil {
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
