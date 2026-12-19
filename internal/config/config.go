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
	DefaultPort              = 53117
	DefaultKeyword           = "INFO"
	DefaultInvite            = "Thanks for commenting."
	DefaultLinkTitle         = "Open"
	DefaultSentText          = "@{user} sent!"
	DefaultBlockedText       = "Hey @{user}, we could not send a DM. Message us {keyword} and we will reply there."
	DefaultQuietOver         = 20
	DefaultGraphHost         = "https://graph.facebook.com"
	DefaultGraphVersion      = "v27.0"
	DefaultYouTubeHost       = "https://youtube.googleapis.com"
	DefaultYouTubePoll       = 60
	DefaultYouTubeLookback   = 24
	DefaultYouTubeMaxReplies = 150
	DefaultTikTokHost        = "https://business-api.tiktok.com"
	DefaultTikTokPoll        = 60
	DefaultTikTokLookback    = 24
	DefaultTikTokMaxReplies  = 150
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
		AppSecret:      strings.TrimSpace(os.Getenv("META_APP_SECRET")),
		VerifyToken:    strings.TrimSpace(os.Getenv("META_VERIFY_TOKEN")),
		AccessToken:    strings.TrimSpace(os.Getenv("IG_ACCESS_TOKEN")),
		IGUserID:       strings.TrimSpace(os.Getenv("IG_USER_ID")),
		IGUsername:     strings.TrimPrefix(strings.TrimSpace(os.Getenv("IG_USERNAME")), "@"),
		Keyword:        envOr("KEYWORD", DefaultKeyword),
		InsideWord:     flag("MATCH_INSIDE_WORD", "off"),
		Fuzzy:          flag("MATCH_FUZZY", "off"),
		Comments:       flag("COMMENTS", "on"),
		LiveComments:   flag("LIVE_COMMENTS", "off"),
		DMs:            flag("DMS", "off"),
		InviteText:     envOr("INVITE_TEXT", DefaultInvite),
		LinkTitle:      envOr("LINK_TITLE", ""),
		LinkURL:        envOr("LINK_URL", ""),
		PublicOnSent:   flag("PUBLIC_ON_SENT", "off"),
		PublicSent:     envOr("PUBLIC_SENT_TEXT", DefaultSentText),
		PublicOnBlock:  flag("PUBLIC_ON_BLOCKED", "off"),
		PublicBlocked:  envOr("PUBLIC_BLOCKED_TEXT", DefaultBlockedText),
		GraphVersion:   envOr("GRAPH_API_VERSION", DefaultGraphVersion),
		GraphBaseURL:   strings.TrimRight(envOr("GRAPH_BASE_URL", DefaultGraphHost), "/"),
		Bind:           envOr("BIND", "0.0.0.0"),
		RefreshToken:   flag("IG_TOKEN_REFRESH", "off"),
		YTClientID:     strings.TrimSpace(os.Getenv("YT_CLIENT_ID")),
		YTClientSecret: strings.TrimSpace(os.Getenv("YT_CLIENT_SECRET")),
		YTRefreshToken: strings.TrimSpace(os.Getenv("YT_REFRESH_TOKEN")),
		YTChannelID:    strings.TrimSpace(os.Getenv("YT_CHANNEL_ID")),
		YTAPIBaseURL:   strings.TrimRight(envOr("YT_API_BASE_URL", DefaultYouTubeHost), "/"),
		YTReplyText:    strings.TrimSpace(os.Getenv("YT_REPLY_TEXT")),
		TTClientKey:    strings.TrimSpace(os.Getenv("TT_CLIENT_KEY")),
		TTClientSecret: strings.TrimSpace(os.Getenv("TT_CLIENT_SECRET")),
		TTRefreshToken: strings.TrimSpace(os.Getenv("TT_REFRESH_TOKEN")),
		TTOpenID:       strings.TrimSpace(os.Getenv("TT_OPEN_ID")),
		TTAPIBaseURL:   strings.TrimRight(envOr("TT_API_BASE_URL", DefaultTikTokHost), "/"),
		TTReplyText:    strings.TrimSpace(os.Getenv("TT_REPLY_TEXT")),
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

	igSet := cfg.AppSecret != "" || cfg.VerifyToken != "" || cfg.AccessToken != "" || cfg.IGUserID != ""
	ytSet := cfg.YTClientID != "" || cfg.YTClientSecret != "" || cfg.YTRefreshToken != "" || cfg.YTChannelID != ""
	ttSet := cfg.TTClientKey != "" || cfg.TTClientSecret != "" || cfg.TTRefreshToken != "" || cfg.TTOpenID != ""
	cfg.Instagram = cfg.AppSecret != "" && cfg.VerifyToken != "" && cfg.AccessToken != "" && cfg.IGUserID != ""
	cfg.YouTube = cfg.YTClientID != "" && cfg.YTClientSecret != "" && cfg.YTRefreshToken != "" && cfg.YTChannelID != ""
	cfg.TikTok = cfg.TTClientKey != "" && cfg.TTClientSecret != "" && cfg.TTRefreshToken != "" && cfg.TTOpenID != ""
	if igSet && !cfg.Instagram {
		return Config{}, fmt.Errorf("Instagram needs META_APP_SECRET, META_VERIFY_TOKEN, IG_ACCESS_TOKEN, and IG_USER_ID")
	}
	if ytSet && !cfg.YouTube {
		return Config{}, fmt.Errorf("YouTube needs YT_CLIENT_ID, YT_CLIENT_SECRET, YT_REFRESH_TOKEN, and YT_CHANNEL_ID")
	}
	if ttSet && !cfg.TikTok {
		return Config{}, fmt.Errorf("TikTok needs TT_CLIENT_KEY, TT_CLIENT_SECRET, TT_REFRESH_TOKEN, and TT_OPEN_ID")
	}
	if !cfg.Instagram && !cfg.YouTube && !cfg.TikTok {
		return Config{}, fmt.Errorf("set Instagram secrets, YouTube secrets, TikTok secrets, or a combination")
	}

	poll, err := strconv.Atoi(envOr("YT_POLL_SECONDS", strconv.Itoa(DefaultYouTubePoll)))
	if err != nil || poll < 15 || poll > 3600 {
		return Config{}, fmt.Errorf("YT_POLL_SECONDS must be 15-3600")
	}
	cfg.YTPollSeconds = poll
	lookback, err := strconv.Atoi(envOr("YT_LOOKBACK_HOURS", strconv.Itoa(DefaultYouTubeLookback)))
	if err != nil || lookback < 1 || lookback > 168 {
		return Config{}, fmt.Errorf("YT_LOOKBACK_HOURS must be 1-168")
	}
	cfg.YTLookbackHours = lookback
	maxReplies, err := strconv.Atoi(envOr("YT_MAX_REPLIES", strconv.Itoa(DefaultYouTubeMaxReplies)))
	if err != nil || maxReplies < 1 || maxReplies > 200 {
		return Config{}, fmt.Errorf("YT_MAX_REPLIES must be 1-200")
	}
	cfg.YTMaxReplies = maxReplies
	if cfg.YTReplyText == "" {
		cfg.YTReplyText = replyCopy(cfg.InviteText, cfg.LinkURL)
	}

	ttPoll, err := strconv.Atoi(envOr("TT_POLL_SECONDS", strconv.Itoa(DefaultTikTokPoll)))
	if err != nil || ttPoll < 60 || ttPoll > 3600 {
		return Config{}, fmt.Errorf("TT_POLL_SECONDS must be 60-3600")
	}
	cfg.TTPollSeconds = ttPoll
	ttLookback, err := strconv.Atoi(envOr("TT_LOOKBACK_HOURS", strconv.Itoa(DefaultTikTokLookback)))
	if err != nil || ttLookback < 1 || ttLookback > 168 {
		return Config{}, fmt.Errorf("TT_LOOKBACK_HOURS must be 1-168")
	}
	cfg.TTLookbackHours = ttLookback
	ttMax, err := strconv.Atoi(envOr("TT_MAX_REPLIES", strconv.Itoa(DefaultTikTokMaxReplies)))
	if err != nil || ttMax < 1 || ttMax > 200 {
		return Config{}, fmt.Errorf("TT_MAX_REPLIES must be 1-200")
	}
	cfg.TTMaxReplies = ttMax
	if cfg.TTReplyText == "" {
		cfg.TTReplyText = replyCopy(cfg.InviteText, cfg.LinkURL)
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

func (c Config) validate() error {
	if c.Instagram {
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
		if err := allowedGraph(c.GraphBaseURL); err != nil {
			return err
		}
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
	if c.YouTube {
		if n := len(c.YTClientID); n < 8 || n > 256 {
			return fmt.Errorf("YT_CLIENT_ID must be 8-256 characters")
		}
		if n := len(c.YTClientSecret); n < 8 || n > 256 {
			return fmt.Errorf("YT_CLIENT_SECRET must be 8-256 characters")
		}
		if n := len(c.YTRefreshToken); n < 20 || n > 2048 {
			return fmt.Errorf("YT_REFRESH_TOKEN must be 20-2048 characters")
		}
		if !channelID(c.YTChannelID) {
			return fmt.Errorf("YT_CHANNEL_ID must be a YouTube channel id")
		}
		if c.YTReplyText == "" || len(c.YTReplyText) > 10000 {
			return fmt.Errorf("YT_REPLY_TEXT must be 1-10000 bytes")
		}
		if err := allowedYouTube(c.YTAPIBaseURL); err != nil {
			return err
		}
	}
	if c.TikTok {
		if n := len(c.TTClientKey); n < 4 || n > 128 {
			return fmt.Errorf("TT_CLIENT_KEY must be 4-128 characters")
		}
		if n := len(c.TTClientSecret); n < 8 || n > 256 {
			return fmt.Errorf("TT_CLIENT_SECRET must be 8-256 characters")
		}
		if n := len(c.TTRefreshToken); n < 20 || n > 2048 {
			return fmt.Errorf("TT_REFRESH_TOKEN must be 20-2048 characters")
		}
		if !tiktokID(c.TTOpenID) {
			return fmt.Errorf("TT_OPEN_ID must be a TikTok open id")
		}
		if c.TTReplyText == "" || utf8.RuneCountInString(c.TTReplyText) > 1200 {
			return fmt.Errorf("TT_REPLY_TEXT must be 1-1200 characters")
		}
		if err := allowedTikTok(c.TTAPIBaseURL); err != nil {
			return err
		}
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

func channelID(s string) bool {
	if len(s) != 24 || s[0] != 'U' || s[1] != 'C' {
		return false
	}
	for _, r := range s[2:] {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func tiktokID(s string) bool {
	if len(s) < 8 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return true
}

func allowedTikTok(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Scheme != "https" || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.User != nil {
		return fmt.Errorf("TT_API_BASE_URL must be https://business-api.tiktok.com")
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("TT_API_BASE_URL must be https://business-api.tiktok.com")
	}
	if strings.ToLower(u.Hostname()) != "business-api.tiktok.com" {
		return fmt.Errorf("TT_API_BASE_URL host is not allowed")
	}
	return nil
}

func allowedYouTube(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Scheme != "https" || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.User != nil {
		return fmt.Errorf("YT_API_BASE_URL must be https://youtube.googleapis.com or https://www.googleapis.com")
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("YT_API_BASE_URL must be https://youtube.googleapis.com or https://www.googleapis.com")
	}
	switch strings.ToLower(u.Hostname()) {
	case "youtube.googleapis.com", "www.googleapis.com":
		return nil
	default:
		return fmt.Errorf("YT_API_BASE_URL host is not allowed")
	}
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
