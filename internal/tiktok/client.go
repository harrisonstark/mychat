package tiktok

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
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	refreshPath = "/open_api/v1.3/tt_user/oauth2/refresh_token/"
	tokenPath   = "/open_api/v1.3/tt_user/oauth2/token/"
)

type APIError struct {
	Status    int
	Code      int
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
	if e.Code != 0 && msg != "" {
		return fmt.Sprintf("tiktok status=%d code=%d %s", e.Status, e.Code, msg)
	}
	if e.Code != 0 {
		return fmt.Sprintf("tiktok status=%d code=%d", e.Status, e.Code)
	}
	if msg == "" {
		return fmt.Sprintf("tiktok status=%d", e.Status)
	}
	return fmt.Sprintf("tiktok status=%d %s", e.Status, msg)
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

type Video struct {
	ID        string
	CreatedAt time.Time
}

type Comment struct {
	ID        string
	ParentID  string
	VideoID   string
	AuthorID  string
	Username  string
	Text      string
	Owner     bool
	Hidden    bool
	Replies   int
	CreatedAt time.Time
	ReplyList []Comment
}

type Client struct {
	apiBase      string
	tokenURL     string
	refreshURL   string
	clientKey    string
	clientSecret string
	http         *http.Client
	sleep        func(time.Duration)

	mu           sync.Mutex
	refreshToken string
	access       string
	openID       string
	expiry       time.Time
}

func New(apiBase, clientKey, clientSecret, refreshToken string, httpClient *http.Client) *Client {
	base := strings.TrimRight(apiBase, "/")
	return NewWithTokenURL(base, base+refreshPath, clientKey, clientSecret, refreshToken, httpClient)
}

func NewWithTokenURL(apiBase, refreshURL, clientKey, clientSecret, refreshToken string, httpClient *http.Client) *Client {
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
	base := strings.TrimRight(apiBase, "/")
	tokenURL := base + tokenPath
	if strings.HasSuffix(refreshURL, refreshPath) {
		tokenURL = strings.TrimSuffix(refreshURL, refreshPath) + tokenPath
	}
	return &Client{
		apiBase:      base,
		tokenURL:     tokenURL,
		refreshURL:   refreshURL,
		clientKey:    clientKey,
		clientSecret: clientSecret,
		refreshToken: refreshToken,
		http:         httpClient,
	}
}

func (c *Client) OpenID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.openID
}

func (c *Client) ListVideos(ctx context.Context, businessID, cursor string) ([]Video, string, bool, error) {
	if !openIDOK(businessID) {
		return nil, "", false, &APIError{Status: 400, Message: "refusing business id"}
	}
	q := url.Values{}
	q.Set("business_id", businessID)
	q.Set("fields", `["item_id","create_time"]`)
	q.Set("max_count", "20")
	if cursor != "" {
		if !cursorOK(cursor) {
			return nil, "", false, &APIError{Status: 400, Message: "refusing cursor"}
		}
		q.Set("cursor", cursor)
	}
	var parsed videoList
	if err := c.get(ctx, "/open_api/v1.3/business/video/list/", q, &parsed); err != nil {
		return nil, "", false, err
	}
	out := make([]Video, 0, len(parsed.Videos))
	for _, item := range parsed.Videos {
		id := string(item.ItemID)
		if !snowflakeOK(id) {
			continue
		}
		out = append(out, Video{ID: id, CreatedAt: parseUnix(item.CreateTime)})
	}
	next := ""
	if parsed.HasMore {
		next = parsed.Cursor.String()
	}
	return out, next, parsed.HasMore, nil
}

func (c *Client) ListComments(ctx context.Context, businessID, videoID, cursor string) ([]Comment, string, bool, error) {
	if !openIDOK(businessID) || !snowflakeOK(videoID) {
		return nil, "", false, &APIError{Status: 400, Message: "refusing comment list"}
	}
	q := url.Values{}
	q.Set("business_id", businessID)
	q.Set("video_id", videoID)
	q.Set("include_replies", "true")
	q.Set("status", "PUBLIC")
	q.Set("sort_field", "create_time")
	q.Set("sort_order", "desc")
	q.Set("max_count", "30")
	if cursor != "" {
		if !cursorOK(cursor) {
			return nil, "", false, &APIError{Status: 400, Message: "refusing cursor"}
		}
		q.Set("cursor", cursor)
	}
	var parsed commentList
	if err := c.get(ctx, "/open_api/v1.3/business/comment/list/", q, &parsed); err != nil {
		return nil, "", false, err
	}
	out := make([]Comment, 0, len(parsed.Comments))
	for _, item := range parsed.Comments {
		if comment, ok := item.comment(); ok {
			out = append(out, comment)
		}
	}
	next := ""
	if parsed.HasMore {
		next = parsed.Cursor.String()
	}
	return out, next, parsed.HasMore, nil
}

func (c *Client) ListReplies(ctx context.Context, businessID, videoID, commentID, cursor string) ([]Comment, string, bool, error) {
	if !openIDOK(businessID) || !snowflakeOK(videoID) || !snowflakeOK(commentID) {
		return nil, "", false, &APIError{Status: 400, Message: "refusing reply list"}
	}
	q := url.Values{}
	q.Set("business_id", businessID)
	q.Set("video_id", videoID)
	q.Set("comment_id", commentID)
	q.Set("status", "PUBLIC")
	q.Set("sort_field", "create_time")
	q.Set("sort_order", "desc")
	q.Set("max_count", "30")
	if cursor != "" {
		if !cursorOK(cursor) {
			return nil, "", false, &APIError{Status: 400, Message: "refusing cursor"}
		}
		q.Set("cursor", cursor)
	}
	var parsed commentList
	if err := c.get(ctx, "/open_api/v1.3/business/comment/reply/list/", q, &parsed); err != nil {
		return nil, "", false, err
	}
	out := make([]Comment, 0, len(parsed.Comments))
	for _, item := range parsed.Comments {
		if comment, ok := item.comment(); ok {
			out = append(out, comment)
		}
	}
	next := ""
	if parsed.HasMore {
		next = parsed.Cursor.String()
	}
	return out, next, parsed.HasMore, nil
}

func (c *Client) Reply(ctx context.Context, businessID, videoID, commentID, text string) error {
	if !openIDOK(businessID) || !snowflakeOK(videoID) || !snowflakeOK(commentID) {
		return &APIError{Status: 400, Message: "refusing comment reply"}
	}
	if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 1200 {
		return &APIError{Status: 400, Message: "refusing comment reply"}
	}
	payload := map[string]string{
		"business_id": businessID,
		"video_id":    videoID,
		"comment_id":  commentID,
		"text":        text,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	// reply/create is not idempotent. A timeout after TikTok accepted the
	// reply must not post a second public invite.
	return c.do(ctx, http.MethodPost, "/open_api/v1.3/business/comment/reply/create/", body, nil)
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
	if !errors.As(err, &api) || !api.Auth || api.Code == 40130 {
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
	req.Header.Set("Access-Token", token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &APIError{Temporary: true, Message: "tiktok unreachable"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return decodeAPI(resp.StatusCode, raw, dest)
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.access != "" && time.Now().Before(c.expiry) {
		token := c.access
		c.mu.Unlock()
		return token, nil
	}
	refresh := c.refreshToken
	c.mu.Unlock()

	payload, err := json.Marshal(map[string]string{
		"client_id":     c.clientKey,
		"client_secret": c.clientSecret,
		"grant_type":    "refresh_token",
		"refresh_token": refresh,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.refreshURL, bytes.NewReader(payload))
	if err != nil {
		return "", &APIError{Temporary: true, Message: "token refresh could not start"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", &APIError{Temporary: true, Message: "token refresh unreachable"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	var parsed tokenData
	if err := decodeAPI(resp.StatusCode, raw, &parsed); err != nil {
		return "", err
	}
	if parsed.AccessToken == "" {
		return "", &APIError{Status: resp.StatusCode, Auth: true, Message: "token refresh returned no token"}
	}
	ttl := parsed.ExpiresIn
	if ttl < 120 {
		ttl = 120
	}
	c.mu.Lock()
	c.access = parsed.AccessToken
	c.expiry = time.Now().Add(time.Duration(ttl-60) * time.Second)
	if parsed.OpenID != "" {
		c.openID = parsed.OpenID
	}
	if parsed.RefreshToken != "" {
		c.refreshToken = parsed.RefreshToken
	}
	c.mu.Unlock()
	return parsed.AccessToken, nil
}

func exchangeCode(ctx context.Context, httpClient *http.Client, tokenURL, clientKey, clientSecret, redirectURI, code string) (tokenData, error) {
	payload, err := json.Marshal(map[string]string{
		"client_id":     clientKey,
		"client_secret": clientSecret,
		"grant_type":    "authorization_code",
		"auth_code":     code,
		"redirect_uri":  redirectURI,
	})
	if err != nil {
		return tokenData{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, bytes.NewReader(payload))
	if err != nil {
		return tokenData{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return tokenData{}, fmt.Errorf("token exchange failed")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	var parsed tokenData
	if err := decodeAPI(resp.StatusCode, raw, &parsed); err != nil {
		return tokenData{}, err
	}
	if parsed.RefreshToken == "" || parsed.OpenID == "" {
		return tokenData{}, fmt.Errorf("TikTok did not return a refresh token")
	}
	return parsed, nil
}

type tokenData struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	OpenID       string `json:"open_id"`
	ExpiresIn    int    `json:"expires_in"`
}

type videoList struct {
	Videos  []videoItem `json:"videos"`
	HasMore bool        `json:"has_more"`
	Cursor  flexString  `json:"cursor"`
}

type videoItem struct {
	ItemID     flexString `json:"item_id"`
	CreateTime flexString `json:"create_time"`
}

type commentList struct {
	Comments []commentItem `json:"comments"`
	HasMore  bool          `json:"has_more"`
	Cursor   flexString    `json:"cursor"`
}

type commentItem struct {
	CommentID        flexString    `json:"comment_id"`
	ParentCommentID  flexString    `json:"parent_comment_id"`
	VideoID          flexString    `json:"video_id"`
	UniqueIdentifier string        `json:"unique_identifier"`
	UserID           string        `json:"user_id"`
	Username         string        `json:"username"`
	Text             string        `json:"text"`
	Owner            bool          `json:"owner"`
	Status           string        `json:"status"`
	Replies          int           `json:"replies"`
	CreateTime       flexString    `json:"create_time"`
	ReplyList        []commentItem `json:"reply_list"`
}

func (item commentItem) comment() (Comment, bool) {
	id := string(item.CommentID)
	if !snowflakeOK(id) {
		return Comment{}, false
	}
	author := strings.TrimSpace(item.UniqueIdentifier)
	if author == "" {
		author = strings.TrimSpace(item.UserID)
	}
	comment := Comment{
		ID:        id,
		ParentID:  string(item.ParentCommentID),
		VideoID:   string(item.VideoID),
		AuthorID:  author,
		Username:  item.Username,
		Text:      item.Text,
		Owner:     item.Owner,
		Hidden:    strings.EqualFold(item.Status, "HIDDEN"),
		Replies:   item.Replies,
		CreatedAt: parseUnix(item.CreateTime),
	}
	for _, raw := range item.ReplyList {
		if reply, ok := raw.comment(); ok {
			comment.ReplyList = append(comment.ReplyList, reply)
		}
	}
	return comment, true
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func decodeAPI(status int, raw []byte, dest any) error {
	var env envelope
	parsed := json.Unmarshal(raw, &env) == nil
	if status >= 200 && status < 300 && parsed && env.Code == 0 {
		if dest == nil {
			return nil
		}
		if len(env.Data) == 0 || string(env.Data) == "null" {
			return nil
		}
		if err := json.Unmarshal(env.Data, dest); err != nil {
			return &APIError{Status: status, Message: "tiktok returned bad json"}
		}
		return nil
	}
	return tiktokFailure(status, env, parsed, raw)
}

func tiktokFailure(status int, env envelope, parsed bool, raw []byte) *APIError {
	api := &APIError{Status: status}
	if parsed {
		api.Code = env.Code
		api.Message = oneLine(env.Message)
	} else if msg := oneLine(string(raw)); msg != "" && len(msg) < 180 {
		api.Message = msg
	}
	code := api.Code
	api.Quota = code == 40100 || code == 40016 || code == 40133 || status == http.StatusTooManyRequests
	api.Auth = code == 40102 || code == 40103 || code == 40104 || code == 40105 || code == 40107 || code == 40130 || code == 40131 || status == http.StatusUnauthorized
	api.Temporary = !api.Quota && !api.Auth && (status >= 500 || code >= 50000 || status == 0)
	if status >= 200 && status < 300 && parsed && code != 0 && !api.Quota && !api.Auth {
		api.Temporary = code >= 50000
	}
	return api
}

type flexString string

func (s *flexString) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*s = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = flexString(v)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*s = flexString(n.String())
	return nil
}

func (s flexString) String() string { return string(s) }

func parseUnix(raw flexString) time.Time {
	n, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	if n > 1e12 {
		return time.UnixMilli(n).UTC()
	}
	return time.Unix(n, 0).UTC()
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

func snowflakeOK(s string) bool {
	if len(s) < 1 || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func openIDOK(s string) bool {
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

func cursorOK(s string) bool {
	if len(s) < 1 || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
