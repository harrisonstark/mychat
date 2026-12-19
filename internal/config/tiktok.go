package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	DefaultTikTokHost       = "https://business-api.tiktok.com"
	DefaultTikTokPoll       = 60
	DefaultTikTokLookback   = 24
	DefaultTikTokMaxReplies = 150
)

func loadTikTok(cfg *Config) {
	cfg.TTClientKey = strings.TrimSpace(os.Getenv("TT_CLIENT_KEY"))
	cfg.TTClientSecret = strings.TrimSpace(os.Getenv("TT_CLIENT_SECRET"))
	cfg.TTRefreshToken = strings.TrimSpace(os.Getenv("TT_REFRESH_TOKEN"))
	cfg.TTOpenID = strings.TrimSpace(os.Getenv("TT_OPEN_ID"))
	cfg.TTAPIBaseURL = strings.TrimRight(envOr("TT_API_BASE_URL", DefaultTikTokHost), "/")
	cfg.TTReplyText = strings.TrimSpace(os.Getenv("TT_REPLY_TEXT"))
}

func (c *Config) loadTikTokLimits() error {
	poll, err := strconv.Atoi(envOr("TT_POLL_SECONDS", strconv.Itoa(DefaultTikTokPoll)))
	if err != nil || poll < 60 || poll > 3600 {
		return fmt.Errorf("TT_POLL_SECONDS must be 60-3600")
	}
	c.TTPollSeconds = poll
	lookback, err := strconv.Atoi(envOr("TT_LOOKBACK_HOURS", strconv.Itoa(DefaultTikTokLookback)))
	if err != nil || lookback < 1 || lookback > 168 {
		return fmt.Errorf("TT_LOOKBACK_HOURS must be 1-168")
	}
	c.TTLookbackHours = lookback
	maxReplies, err := strconv.Atoi(envOr("TT_MAX_REPLIES", strconv.Itoa(DefaultTikTokMaxReplies)))
	if err != nil || maxReplies < 1 || maxReplies > 200 {
		return fmt.Errorf("TT_MAX_REPLIES must be 1-200")
	}
	c.TTMaxReplies = maxReplies
	if c.TTReplyText == "" {
		c.TTReplyText = replyCopy(c.InviteText, c.LinkURL)
	}
	return nil
}

func (c Config) validateTikTok() error {
	if !c.TikTok {
		return nil
	}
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
	return allowedTikTok(c.TTAPIBaseURL)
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
