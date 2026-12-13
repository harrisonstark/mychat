package config

import (
	"strings"
	"testing"
)

func setBase(t *testing.T) {
	t.Helper()
	t.Setenv("META_APP_SECRET", strings.Repeat("a", 32))
	t.Setenv("META_VERIFY_TOKEN", strings.Repeat("b", 24))
	t.Setenv("IG_ACCESS_TOKEN", strings.Repeat("c", 40))
	t.Setenv("IG_USER_ID", "17890000000000000")
	for _, key := range []string{
		"IG_USERNAME", "KEYWORD", "MATCH_INSIDE_WORD", "MATCH_FUZZY",
		"COMMENTS", "LIVE_COMMENTS", "DMS", "INVITE_TEXT", "LINK_TITLE", "LINK_URL",
		"PUBLIC_ON_SENT", "PUBLIC_SENT_TEXT", "PUBLIC_ON_BLOCKED", "PUBLIC_BLOCKED_TEXT",
		"PUBLIC_QUIET_OVER", "GRAPH_API_VERSION", "GRAPH_BASE_URL", "BIND", "PORT", "IG_TOKEN_REFRESH",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	setBase(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Keyword != DefaultKeyword || cfg.InviteText != DefaultInvite || cfg.LinkURL != "" {
		t.Fatalf("%+v", cfg)
	}
	if cfg.InsideWord || cfg.Fuzzy || cfg.DMs || cfg.LiveComments || !cfg.Comments {
		t.Fatalf("toggles %+v", cfg)
	}
	if cfg.PublicOnSent || cfg.PublicOnBlock || cfg.QuietOver != DefaultQuietOver {
		t.Fatalf("public %+v", cfg)
	}
	if cfg.GraphBaseURL != DefaultGraphHost || cfg.GraphVersion != DefaultGraphVersion || cfg.Port != DefaultPort {
		t.Fatalf("graph %s %s port %d", cfg.GraphBaseURL, cfg.GraphVersion, cfg.Port)
	}
	if cfg.Addr() != "0.0.0.0:53117" {
		t.Fatal(cfg.Addr())
	}
}

func TestLoadToggles(t *testing.T) {
	setBase(t)
	t.Setenv("IG_USERNAME", "@Some.User")
	t.Setenv("MATCH_INSIDE_WORD", "on")
	t.Setenv("MATCH_FUZZY", "on")
	t.Setenv("DMS", "on")
	t.Setenv("PUBLIC_ON_SENT", "on")
	t.Setenv("LINK_URL", "https://example.com")
	t.Setenv("GRAPH_BASE_URL", "https://graph.instagram.com")
	t.Setenv("IG_TOKEN_REFRESH", "on")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IGUsername != "Some.User" || !cfg.InsideWord || !cfg.Fuzzy || !cfg.DMs || !cfg.PublicOnSent || !cfg.RefreshToken {
		t.Fatalf("%+v", cfg)
	}
	if cfg.LinkURL != "https://example.com" || cfg.LinkTitle != DefaultLinkTitle {
		t.Fatalf("link %s %s", cfg.LinkURL, cfg.LinkTitle)
	}
}

func TestLoadRejectsNothingToListenFor(t *testing.T) {
	setBase(t)
	t.Setenv("COMMENTS", "off")
	if _, err := Load(); err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadRejectsShortSecrets(t *testing.T) {
	setBase(t)
	t.Setenv("META_VERIFY_TOKEN", "short")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "is 5 characters") {
		t.Fatal(err)
	}
}

func TestLoadRejectsBadGraphURL(t *testing.T) {
	setBase(t)
	t.Setenv("GRAPH_BASE_URL", "https://evil.example")
	if _, err := Load(); err == nil {
		t.Fatal("expected error")
	}
}
