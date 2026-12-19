package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const tokenEndpoint = "https://oauth2.googleapis.com/token"

type APIError struct {
	Status    int
	Reason    string
	Message   string
	Temporary bool
	Quota     bool
	Auth      bool
}

func (e *APIError) Error() string {
	msg := e.Message
	if len(msg) > 180 {
		msg = msg[:180]
	}
	if e.Reason != "" && msg != "" {
		return fmt.Sprintf("youtube status=%d reason=%s %s", e.Status, e.Reason, msg)
	}
	if e.Reason != "" {
		return fmt.Sprintf("youtube status=%d reason=%s", e.Status, e.Reason)
	}
	if msg == "" {
		return fmt.Sprintf("youtube status=%d", e.Status)
	}
	return fmt.Sprintf("youtube status=%d %s", e.Status, msg)
}

func IsTemporary(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Temporary
}

func IsQuota(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Quota
}

func IsAuth(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Auth
}

type Comment struct {
	ID              string
	ParentID        string
	AuthorChannelID string
	AuthorName      string
	Text            string
	PublishedAt     time.Time
}

type Thread struct {
	ID           string
	VideoID      string
	CanReply     bool
	TotalReplies int
	Top          Comment
	Replies      []Comment
}

type Client struct {
	apiBase      string
	tokenURL     string
	clientID     string
	clientSecret string
	refreshToken string
	http         *http.Client
	sleep        func(time.Duration)

	mu     sync.Mutex
	access string
	expiry time.Time
}

func New(apiBase, clientID, clientSecret, refreshToken string, httpClient *http.Client) *Client {
	return NewWithTokenURL(apiBase, tokenEndpoint, clientID, clientSecret, refreshToken, httpClient)
}

func NewWithTokenURL(apiBase, tokenURL, clientID, clientSecret, refreshToken string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{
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
				ForceAttemptHTTP2:     true,
				MaxIdleConns:          2,
				MaxIdleConnsPerHost:   2,
				IdleConnTimeout:       60 * time.Second,
				TLSHandshakeTimeout:   5 * time.Second,
				ResponseHeaderTimeout: 10 * time.Second,
				ExpectContinueTimeout: 1 * time.Second,
				DisableCompression:    true,
			},
		}
	}
	return &Client{
		apiBase:      strings.TrimRight(apiBase, "/"),
		tokenURL:     tokenURL,
		clientID:     clientID,
		clientSecret: clientSecret,
		refreshToken: refreshToken,
		http:         httpClient,
	}
}

func (c *Client) ListThreads(ctx context.Context, channelID, pageToken string) ([]Thread, string, error) {
	if !channelIDOK(channelID) {
		return nil, "", &APIError{Status: 400, Message: "refusing channel id"}
	}
	q := url.Values{}
	q.Set("part", "snippet,replies")
	q.Set("allThreadsRelatedToChannelId", channelID)
	q.Set("order", "time")
	q.Set("maxResults", "100")
	q.Set("textFormat", "plainText")
	if pageToken != "" {
		if !pageTokenOK(pageToken) {
			return nil, "", &APIError{Status: 400, Message: "refusing page token"}
		}
		q.Set("pageToken", pageToken)
	}
	var parsed threadList
	if err := c.get(ctx, "/youtube/v3/commentThreads", q, &parsed); err != nil {
		return nil, "", err
	}
	out := make([]Thread, 0, len(parsed.Items))
	for _, item := range parsed.Items {
		thread, ok := item.thread()
		if ok {
			out = append(out, thread)
		}
	}
	return out, parsed.NextPageToken, nil
}

func (c *Client) ListReplies(ctx context.Context, parentID, pageToken string) ([]Comment, string, error) {
	if !commentIDOK(parentID) {
		return nil, "", &APIError{Status: 400, Message: "refusing comment id"}
	}
	q := url.Values{}
	q.Set("part", "snippet")
	q.Set("parentId", parentID)
	q.Set("maxResults", "100")
	q.Set("textFormat", "plainText")
	if pageToken != "" {
		if !pageTokenOK(pageToken) {
			return nil, "", &APIError{Status: 400, Message: "refusing page token"}
		}
		q.Set("pageToken", pageToken)
	}
	var parsed commentList
	if err := c.get(ctx, "/youtube/v3/comments", q, &parsed); err != nil {
		return nil, "", err
	}
	out := make([]Comment, 0, len(parsed.Items))
	for _, item := range parsed.Items {
		if comment, ok := item.comment(); ok {
			out = append(out, comment)
		}
	}
	return out, parsed.NextPageToken, nil
}

func (c *Client) Reply(ctx context.Context, parentID, text string) error {
	if !commentIDOK(parentID) || strings.TrimSpace(text) == "" || len(text) > 10000 {
		return &APIError{Status: 400, Message: "refusing comment reply"}
	}
	var payload struct {
		Snippet struct {
			ParentID     string `json:"parentId"`
			TextOriginal string `json:"textOriginal"`
		} `json:"snippet"`
	}
	payload.Snippet.ParentID = parentID
	payload.Snippet.TextOriginal = text
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	// comments.insert is not idempotent. A timeout after YouTube accepted the
	// reply must not post a second public invite.
	return c.do(ctx, http.MethodPost, "/youtube/v3/comments?part=snippet", body, nil)
}

func (c *Client) MineChannel(ctx context.Context) (string, error) {
	q := url.Values{}
	q.Set("part", "id")
	q.Set("mine", "true")
	var parsed struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := c.get(ctx, "/youtube/v3/channels", q, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Items) == 0 || !channelIDOK(parsed.Items[0].ID) {
		return "", &APIError{Status: 404, Message: "youtube returned no channel"}
	}
	return parsed.Items[0].ID, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, dest any) error {
	return c.withRetryGET(ctx, path+"?"+query.Encode(), dest)
}

func (c *Client) withRetryGET(ctx context.Context, path string, dest any) error {
	pause := c.sleep
	if pause == nil {
		pause = time.Sleep
	}
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		err = c.do(ctx, http.MethodGet, path, nil, dest)
		if err == nil || !IsTemporary(err) {
			return err
		}
		if attempt < 3 {
			pause(time.Duration(attempt*attempt) * 200 * time.Millisecond)
		}
	}
	return err
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, dest any) error {
	err := c.doOnce(ctx, method, path, body, dest)
	if err == nil {
		return nil
	}
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusUnauthorized {
		return err
	}
	c.mu.Lock()
	c.access = ""
	c.expiry = time.Time{}
	c.mu.Unlock()
	return c.doOnce(ctx, method, path, body, dest)
}

func (c *Client) doOnce(ctx context.Context, method, path string, body []byte, dest any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiBase+path, reader)
	if err != nil {
		return &APIError{Temporary: true, Message: "could not build request"}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &APIError{Temporary: true, Message: "youtube unreachable"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if dest == nil {
			return nil
		}
		if err := json.Unmarshal(raw, dest); err != nil {
			return &APIError{Status: resp.StatusCode, Message: "youtube returned bad json"}
		}
		return nil
	}
	return youtubeFailure(resp.StatusCode, raw)
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.access != "" && time.Now().Before(c.expiry) {
		token := c.access
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()

	form := url.Values{}
	form.Set("client_id", c.clientID)
	form.Set("client_secret", c.clientSecret)
	form.Set("refresh_token", c.refreshToken)
	form.Set("grant_type", "refresh_token")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", &APIError{Temporary: true, Message: "token refresh could not start"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", &APIError{Temporary: true, Message: "token refresh unreachable"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode != http.StatusOK {
		api := youtubeFailure(resp.StatusCode, raw)
		if api.Reason == "invalid_grant" || strings.Contains(strings.ToLower(api.Message), "invalid_grant") {
			api.Auth = true
			api.Temporary = false
		}
		return "", api
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.AccessToken == "" {
		return "", &APIError{Status: resp.StatusCode, Message: "token refresh returned no token"}
	}
	ttl := parsed.ExpiresIn
	if ttl < 120 {
		ttl = 120
	}
	c.mu.Lock()
	c.access = parsed.AccessToken
	c.expiry = time.Now().Add(time.Duration(ttl-60) * time.Second)
	c.mu.Unlock()
	return parsed.AccessToken, nil
}

type threadList struct {
	NextPageToken string       `json:"nextPageToken"`
	Items         []threadItem `json:"items"`
}

type commentList struct {
	NextPageToken string        `json:"nextPageToken"`
	Items         []commentItem `json:"items"`
}

type threadItem struct {
	ID      string `json:"id"`
	Snippet struct {
		VideoID         string      `json:"videoId"`
		CanReply        bool        `json:"canReply"`
		TotalReplyCount int         `json:"totalReplyCount"`
		TopLevelComment commentItem `json:"topLevelComment"`
	} `json:"snippet"`
	Replies struct {
		Comments []commentItem `json:"comments"`
	} `json:"replies"`
}

type commentItem struct {
	ID      string `json:"id"`
	Snippet struct {
		ParentID          string `json:"parentId"`
		AuthorDisplayName string `json:"authorDisplayName"`
		AuthorChannelID   struct {
			Value string `json:"value"`
		} `json:"authorChannelId"`
		TextOriginal string `json:"textOriginal"`
		TextDisplay  string `json:"textDisplay"`
		PublishedAt  string `json:"publishedAt"`
	} `json:"snippet"`
}

func (item threadItem) thread() (Thread, bool) {
	top, ok := item.Snippet.TopLevelComment.comment()
	if !ok {
		return Thread{}, false
	}
	id := item.ID
	if id == "" {
		id = top.ID
	}
	if !commentIDOK(id) {
		return Thread{}, false
	}
	thread := Thread{
		ID:           id,
		VideoID:      item.Snippet.VideoID,
		CanReply:     item.Snippet.CanReply,
		TotalReplies: item.Snippet.TotalReplyCount,
		Top:          top,
	}
	for _, raw := range item.Replies.Comments {
		if comment, ok := raw.comment(); ok {
			thread.Replies = append(thread.Replies, comment)
		}
	}
	return thread, true
}

func (item commentItem) comment() (Comment, bool) {
	if !commentIDOK(item.ID) {
		return Comment{}, false
	}
	text := item.Snippet.TextOriginal
	if text == "" {
		text = item.Snippet.TextDisplay
	}
	published := parseYouTubeTime(item.Snippet.PublishedAt)
	return Comment{
		ID:              item.ID,
		ParentID:        item.Snippet.ParentID,
		AuthorChannelID: item.Snippet.AuthorChannelID.Value,
		AuthorName:      item.Snippet.AuthorDisplayName,
		Text:            text,
		PublishedAt:     published,
	}, true
}

func youtubeFailure(status int, raw []byte) *APIError {
	api := &APIError{Status: status}
	var parsed struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		switch v := parsed.Error.(type) {
		case string:
			api.Reason = v
			api.Message = v
		case map[string]any:
			if msg, ok := v["message"].(string); ok {
				api.Message = oneLine(msg)
			}
			if errors, ok := v["errors"].([]any); ok && len(errors) > 0 {
				if first, ok := errors[0].(map[string]any); ok {
					if reason, ok := first["reason"].(string); ok {
						api.Reason = reason
					}
				}
			}
			if statusText, ok := v["status"].(string); ok && api.Reason == "" {
				api.Reason = statusText
			}
		}
	}
	reason := strings.ToLower(api.Reason + " " + api.Message)
	api.Quota = status == http.StatusForbidden && (strings.Contains(reason, "quota") || strings.Contains(reason, "ratelimit") || strings.Contains(reason, "dailylimit"))
	api.Auth = status == http.StatusUnauthorized || strings.Contains(reason, "invalid_grant") || strings.Contains(reason, "autherror")
	api.Temporary = !api.Quota && !api.Auth && (status == http.StatusTooManyRequests || status >= 500 || strings.Contains(reason, "processingfailure"))
	return api
}

func parseYouTubeTime(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t
	}
	t, _ := time.Parse(time.RFC3339, raw)
	return t
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

func commentIDOK(s string) bool {
	if len(s) < 1 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return true
}

func channelIDOK(s string) bool {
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

func pageTokenOK(s string) bool {
	if len(s) < 1 || len(s) > 256 {
		return false
	}
	for _, r := range s {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}
