package youtube

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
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
	authListen = "127.0.0.1:53682"
	authScope  = "https://www.googleapis.com/auth/youtube.force-ssl"
	authURL    = "https://accounts.google.com/o/oauth2/v2/auth"
)

// Auth runs a localhost OAuth loop and prints a refresh token.
func Auth(ctx context.Context, clientID, clientSecret string, out io.Writer) error {
	if clientID == "" || clientSecret == "" {
		return fmt.Errorf("YT_CLIENT_ID and YT_CLIENT_SECRET must be set")
	}
	verifier, challenge, state, err := pkce()
	if err != nil {
		return err
	}
	redirect := "http://" + authListen + "/youtube/callback"
	consent := authURL + "?" + url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {authScope},
		"access_type":           {"offline"},
		"prompt":                {"consent"},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}.Encode()

	ln, err := net.Listen("tcp", authListen)
	if err != nil {
		return fmt.Errorf("could not listen on %s", authListen)
	}
	defer ln.Close()

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/youtube/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "state mismatch", http.StatusForbidden)
			return
		}
		if errText := r.URL.Query().Get("error"); errText != "" {
			http.Error(w, "authorization failed", http.StatusForbidden)
			select {
			case errCh <- fmt.Errorf("authorization failed"):
			default:
			}
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "YouTube is connected. You can close this tab.\n")
		select {
		case codeCh <- code:
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	fmt.Fprintf(out, "Open this URL, sign in as the channel owner, and allow access:\n\n%s\n\n", consent)
	fmt.Fprintf(out, "Waiting on %s\n", redirect)

	var code string
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errCh:
		return err
	case code = <-codeCh:
	}

	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("redirect_uri", redirect)
	form.Set("grant_type", "authorization_code")
	form.Set("code_verifier", verifier)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("token exchange failed")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token exchange status=%d", resp.StatusCode)
	}
	var parsed struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.RefreshToken == "" {
		return fmt.Errorf("Google did not return a refresh token")
	}
	fmt.Fprintf(out, "\nYT_REFRESH_TOKEN=%s\n", parsed.RefreshToken)
	fmt.Fprintf(out, "Put that value in .env, then recreate the container.\n")
	return nil
}

func AuthFromEnv(ctx context.Context) error {
	return Auth(ctx, strings.TrimSpace(getenv("YT_CLIENT_ID")), strings.TrimSpace(getenv("YT_CLIENT_SECRET")), os.Stdout)
}

func getenv(key string) string { return strings.TrimSpace(os.Getenv(key)) }

func pkce() (verifier, challenge, state string, err error) {
	verifier, err = randomURL(32)
	if err != nil {
		return "", "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	state, err = randomURL(16)
	return verifier, challenge, state, err
}

func randomURL(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
