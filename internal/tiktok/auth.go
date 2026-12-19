package tiktok

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	authURL   = "https://www.tiktok.com/v2/auth/authorize/"
	authScope = "user.info.basic,video.list,comment.list,comment.list.manage"
	tokenHost = "https://business-api.tiktok.com"
)

// Auth prints a TikTok authorization URL, reads the pasted code, and prints
// the refresh token and open id. TikTok redirect URLs must be HTTPS with no port.
func Auth(ctx context.Context, clientKey, clientSecret, redirectURI string, in io.Reader, out io.Writer) error {
	if clientKey == "" || clientSecret == "" {
		return fmt.Errorf("TT_CLIENT_KEY and TT_CLIENT_SECRET must be set")
	}
	if err := redirectOK(redirectURI); err != nil {
		return err
	}
	state, err := randomURL(16)
	if err != nil {
		return err
	}
	consent := authURL + "?" + url.Values{
		"client_key":        {clientKey},
		"redirect_uri":      {redirectURI},
		"response_type":     {"code"},
		"scope":             {authScope},
		"state":             {state},
		"disable_auto_auth": {"1"},
	}.Encode()

	fmt.Fprintf(out, "Register this TikTok account holder redirect URL, including the trailing slash:\n%s\n\n", redirectURI)
	fmt.Fprintf(out, "Open this URL, sign in as the TikTok account owner, and allow access:\n\n%s\n\n", consent)
	fmt.Fprintf(out, "If that page fails, open the TikTok account holder authorization URL from the app page instead.\n")
	fmt.Fprintf(out, "After TikTok redirects, paste the code or the full redirect URL:\n")

	line, err := readLine(ctx, in)
	if err != nil {
		return err
	}
	code, gotState := parseAuthPaste(line)
	if code == "" {
		return fmt.Errorf("missing authorization code")
	}
	if gotState != "" && gotState != state {
		return fmt.Errorf("state mismatch")
	}

	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
		},
	}
	parsed, err := exchangeCode(ctx, client, tokenHost+tokenPath, clientKey, clientSecret, redirectURI, code)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\nTT_REFRESH_TOKEN=%s\n", parsed.RefreshToken)
	fmt.Fprintf(out, "TT_OPEN_ID=%s\n", parsed.OpenID)
	fmt.Fprintf(out, "Put those values in .env, then recreate the container.\n")
	return nil
}

func AuthFromEnv(ctx context.Context) error {
	return Auth(
		ctx,
		strings.TrimSpace(os.Getenv("TT_CLIENT_KEY")),
		strings.TrimSpace(os.Getenv("TT_CLIENT_SECRET")),
		strings.TrimSpace(os.Getenv("TT_REDIRECT_URI")),
		os.Stdin,
		os.Stdout,
	)
}

func redirectOK(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("TT_REDIRECT_URI must be an https URL ending with /")
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("TT_REDIRECT_URI cannot include a port")
	}
	if !strings.HasSuffix(u.Path, "/") {
		return fmt.Errorf("TT_REDIRECT_URI must end with /")
	}
	if n := len(raw); n < 10 || n > 512 {
		return fmt.Errorf("TT_REDIRECT_URI must be 10-512 characters")
	}
	return nil
}

func parseAuthPaste(line string) (code, state string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", ""
	}
	if strings.Contains(line, "://") || strings.Contains(line, "code=") || strings.Contains(line, "auth_code=") {
		raw := line
		if !strings.Contains(raw, "://") {
			raw = "https://local.invalid/?" + strings.TrimPrefix(raw, "?")
		}
		u, err := url.Parse(raw)
		if err != nil {
			return "", ""
		}
		q := u.Query()
		code = q.Get("code")
		if code == "" {
			code = q.Get("auth_code")
		}
		return code, q.Get("state")
	}
	return line, ""
}

func readLine(ctx context.Context, in io.Reader) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		scanner := bufio.NewScanner(in)
		if scanner.Scan() {
			ch <- result{line: scanner.Text()}
			return
		}
		if err := scanner.Err(); err != nil {
			ch <- result{err: err}
			return
		}
		ch <- result{err: io.EOF}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case got := <-ch:
		return got.line, got.err
	}
}

func randomURL(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
