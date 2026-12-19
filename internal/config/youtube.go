package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	DefaultYouTubeHost       = "https://youtube.googleapis.com"
	DefaultYouTubePoll       = 60
	DefaultYouTubeLookback   = 24
	DefaultYouTubeMaxReplies = 150
)

func loadYouTube(cfg *Config) {
	cfg.YTClientID = strings.TrimSpace(os.Getenv("YT_CLIENT_ID"))
	cfg.YTClientSecret = strings.TrimSpace(os.Getenv("YT_CLIENT_SECRET"))
	cfg.YTRefreshToken = strings.TrimSpace(os.Getenv("YT_REFRESH_TOKEN"))
	cfg.YTChannelID = strings.TrimSpace(os.Getenv("YT_CHANNEL_ID"))
	cfg.YTAPIBaseURL = strings.TrimRight(envOr("YT_API_BASE_URL", DefaultYouTubeHost), "/")
	cfg.YTReplyText = strings.TrimSpace(os.Getenv("YT_REPLY_TEXT"))
}

func (c *Config) loadYouTubeLimits() error {
	poll, err := strconv.Atoi(envOr("YT_POLL_SECONDS", strconv.Itoa(DefaultYouTubePoll)))
	if err != nil || poll < 15 || poll > 3600 {
		return fmt.Errorf("YT_POLL_SECONDS must be 15-3600")
	}
	c.YTPollSeconds = poll
	lookback, err := strconv.Atoi(envOr("YT_LOOKBACK_HOURS", strconv.Itoa(DefaultYouTubeLookback)))
	if err != nil || lookback < 1 || lookback > 168 {
		return fmt.Errorf("YT_LOOKBACK_HOURS must be 1-168")
	}
	c.YTLookbackHours = lookback
	maxReplies, err := strconv.Atoi(envOr("YT_MAX_REPLIES", strconv.Itoa(DefaultYouTubeMaxReplies)))
	if err != nil || maxReplies < 1 || maxReplies > 200 {
		return fmt.Errorf("YT_MAX_REPLIES must be 1-200")
	}
	c.YTMaxReplies = maxReplies
	if c.YTReplyText == "" {
		c.YTReplyText = replyCopy(c.InviteText, c.LinkURL)
	}
	return nil
}

func (c Config) validateYouTube() error {
	if !c.YouTube {
		return nil
	}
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
	return allowedYouTube(c.YTAPIBaseURL)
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
