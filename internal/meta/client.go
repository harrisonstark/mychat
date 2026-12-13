package meta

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
	"sync/atomic"
	"time"
)

type APIError struct {
	Status    int
	Code      int
	Subcode   int
	Message   string
	Temporary bool
	Duplicate bool
}

func (e *APIError) Error() string {
	msg := e.Message
	if len(msg) > 180 {
		msg = msg[:180]
	}
	if e.Subcode != 0 {
		if msg == "" {
			return fmt.Sprintf("graph status=%d code=%d subcode=%d", e.Status, e.Code, e.Subcode)
		}
		return fmt.Sprintf("graph status=%d code=%d subcode=%d %s", e.Status, e.Code, e.Subcode, msg)
	}
	if msg == "" {
		return fmt.Sprintf("graph status=%d code=%d", e.Status, e.Code)
	}
	return fmt.Sprintf("graph status=%d code=%d %s", e.Status, e.Code, msg)
}

func IsTemporary(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Temporary
}

func IsDuplicate(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Duplicate
}

// IsRestricted is true when Instagram refused the DM because this person
// does not accept messages from accounts they do not follow.
func IsRestricted(err error) bool {
	var api *APIError
	if !errors.As(err, &api) || api.Duplicate {
		return false
	}
	switch {
	case api.Code == 10 && api.Subcode == 2534022:
		return true
	case api.Code == 2 && api.Subcode == 1545133:
		return true
	default:
		return false
	}
}

// Fill substitutes {user} and {keyword} in a public-reply template.
func Fill(tmpl, username, keyword string) string {
	name := strings.TrimPrefix(strings.TrimSpace(username), "@")
	mention := ""
	if mentionOK(name) {
		mention = "@" + name
	}
	s := strings.ReplaceAll(tmpl, "@{user}", mention)
	s = strings.ReplaceAll(s, "{user}", mention)
	s = strings.ReplaceAll(s, "{keyword}", keyword)
	s = strings.Join(strings.Fields(s), " ")
	for _, punct := range []string{",", ".", "!", "?"} {
		s = strings.ReplaceAll(s, " "+punct, punct)
	}
	return strings.TrimSpace(s)
}

func mentionOK(s string) bool {
	if len(s) < 1 || len(s) > 30 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '.' && r != '_' {
			return false
		}
	}
	return true
}

type Copy struct {
	Invite    string
	LinkTitle string
	LinkURL   string
}

type Client struct {
	baseURL string
	version string
	copy    Copy
	http    *http.Client
	token   atomic.Value // string
	sleep   func(time.Duration)
}

func New(baseURL, version, token string, copy Copy, httpClient *http.Client) *Client {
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
	c := &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		version: version,
		copy:    copy,
		http:    httpClient,
	}
	c.token.Store(token)
	return c
}

// SendInvite is the one private reply on a comment.
func (c *Client) SendInvite(igUserID, commentID string) error {
	if !digits(commentID) {
		return &APIError{Status: 400, Message: "refusing non-numeric id"}
	}
	body, err := json.Marshal(struct {
		Recipient commentRecipient `json:"recipient"`
		Message   outMessage       `json:"message"`
	}{Recipient: commentRecipient{CommentID: commentID}, Message: c.outbound()})
	if err != nil {
		return err
	}
	return c.withRetry(igUserID+"/messages", body)
}

// SendDirect is the same message, sent because the person DM'd the keyword.
func (c *Client) SendDirect(igUserID, recipientID string) error {
	if !digits(recipientID) {
		return &APIError{Status: 400, Message: "refusing non-numeric id"}
	}
	body, err := json.Marshal(struct {
		Recipient idRecipient `json:"recipient"`
		Message   outMessage  `json:"message"`
	}{Recipient: idRecipient{ID: recipientID}, Message: c.outbound()})
	if err != nil {
		return err
	}
	return c.withRetry(igUserID+"/messages", body)
}

// SendCommentReply posts one public reply under the comment.
func (c *Client) SendCommentReply(commentID, text string) error {
	if !digits(commentID) || text == "" || len(text) > 2200 {
		return &APIError{Status: 400, Message: "refusing comment reply"}
	}
	body, err := json.Marshal(struct {
		Message string `json:"message"`
	}{Message: text})
	if err != nil {
		return err
	}
	return c.withRetry(commentID+"/replies", body)
}

func (c *Client) outbound() outMessage {
	if c.copy.LinkURL == "" {
		return outMessage{Text: c.copy.Invite}
	}
	return outMessage{Attachment: &templateAttachment{
		Type: "template",
		Payload: buttonPayload{
			TemplateType: "button",
			Text:         c.copy.Invite,
			Buttons: []linkButton{{
				Type:  "web_url",
				Title: c.copy.LinkTitle,
				URL:   c.copy.LinkURL,
			}},
		},
	}}
}

func (c *Client) withRetry(path string, body []byte) error {
	id, rest, ok := strings.Cut(path, "/")
	if !ok || !digits(id) || (rest != "messages" && rest != "replies") {
		return &APIError{Status: 400, Message: "refusing non-numeric id"}
	}
	pause := c.sleep
	if pause == nil {
		pause = time.Sleep
	}
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err = c.post(ctx, path, body)
		cancel()
		if err == nil || IsDuplicate(err) || !IsTemporary(err) {
			return err
		}
		if attempt < 3 {
			pause(time.Duration(attempt*attempt) * 200 * time.Millisecond)
		}
	}
	return err
}

func (c *Client) post(ctx context.Context, path string, body []byte) error {
	token, _ := c.token.Load().(string)
	endpoint := c.baseURL + "/" + c.version + "/" + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return &APIError{Temporary: true, Message: "could not build request"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.http.Do(req)
	if err != nil {
		return &APIError{Temporary: true, Message: "graph unreachable"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return graphFailure(resp.StatusCode, raw)
}

type commentRecipient struct {
	CommentID string `json:"comment_id"`
}

type idRecipient struct {
	ID string `json:"id"`
}

type linkButton struct {
	Type  string `json:"type"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type buttonPayload struct {
	TemplateType string       `json:"template_type"`
	Text         string       `json:"text"`
	Buttons      []linkButton `json:"buttons"`
}

type templateAttachment struct {
	Type    string        `json:"type"`
	Payload buttonPayload `json:"payload"`
}

type outMessage struct {
	Text       string              `json:"text,omitempty"`
	Attachment *templateAttachment `json:"attachment,omitempty"`
}

// Refresh exchanges an Instagram Login long-lived token for a new one.
// A failed refresh leaves the current token in place.
func (c *Client) Refresh(ctx context.Context) error {
	token, _ := c.token.Load().(string)
	u, err := url.Parse(c.baseURL + "/refresh_access_token")
	if err != nil {
		return errors.New("token refresh could not start")
	}
	q := url.Values{}
	q.Set("grant_type", "ig_refresh_token")
	q.Set("access_token", token)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return errors.New("token refresh could not start")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("token refresh unreachable")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token refresh status=%d", resp.StatusCode)
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.AccessToken == "" {
		return errors.New("token refresh returned no token")
	}
	c.token.Store(parsed.AccessToken)
	return nil
}

func graphFailure(status int, raw []byte) *APIError {
	api := &APIError{Status: status}
	var parsed struct {
		Error struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
			Subcode int    `json:"error_subcode"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		api.Code = parsed.Error.Code
		api.Subcode = parsed.Error.Subcode
		api.Message = oneLine(parsed.Error.Message)
	}
	api.Duplicate = looksDuplicate(api.Message)
	api.Temporary = !api.Duplicate && (status == http.StatusTooManyRequests || status >= 500 ||
		api.Code == 4 || api.Code == 17 || api.Code == 32 || api.Code == 613)
	return api
}

func looksDuplicate(msg string) bool {
	m := strings.ToLower(msg)
	for _, needle := range []string{
		"already has a reply",
		"already replied",
		"only one message",
		"private reply has already",
		"already sent a private",
	} {
		if strings.Contains(m, needle) {
			return true
		}
	}
	return false
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

func digits(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
