package webhook

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"mychat/internal/keyword"
)

type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexID(s)
		return nil
	}
	for _, c := range b {
		if c < '0' || c > '9' {
			return nil
		}
	}
	*f = flexID(b)
	return nil
}

func (f flexID) String() string { return string(f) }

type Kind string

const (
	KindInvite Kind = "invite"
	KindDirect Kind = "direct"
)

type Job struct {
	Kind   Kind
	Key    string
	Target string
	User   string
	Quiet  bool
}

type Options struct {
	Keyword      string
	InsideWord   bool
	Fuzzy        bool
	Comments     bool
	LiveComments bool
	DMs          bool
	QuietOver    int
}

type commentValue struct {
	ID   flexID `json:"id"`
	Text string `json:"text"`
	From struct {
		ID             flexID `json:"id"`
		Username       string `json:"username"`
		SelfIGScopedID string `json:"self_ig_scoped_id"`
	} `json:"from"`
}

type messagingEvent struct {
	Sender struct {
		ID flexID `json:"id"`
	} `json:"sender"`
	Recipient struct {
		ID flexID `json:"id"`
	} `json:"recipient"`
	Timestamp int64 `json:"timestamp"`
	Message   *struct {
		MID           string `json:"mid"`
		Text          string `json:"text"`
		IsEcho        bool   `json:"is_echo"`
		IsDeleted     bool   `json:"is_deleted"`
		IsUnsupported bool   `json:"is_unsupported"`
	} `json:"message"`
}

type notification struct {
	Object string `json:"object"`
	Entry  []struct {
		ID        flexID           `json:"id"`
		Messaging []messagingEvent `json:"messaging"`
		Changes   []struct {
			Field string          `json:"field"`
			Value json.RawMessage `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// Jobs returns private replies for keyword comments and, when enabled, DMs.
func Jobs(body []byte, igUserID, ownUsername string, opt Options) ([]Job, error) {
	var note notification
	if err := json.Unmarshal(body, &note); err != nil {
		return nil, err
	}
	if note.Object != "instagram" {
		return nil, nil
	}
	var jobs []Job
	seen := map[string]struct{}{}
	add := func(job Job, ok bool) {
		if !ok {
			return
		}
		if _, exists := seen[job.Key]; exists {
			return
		}
		seen[job.Key] = struct{}{}
		jobs = append(jobs, job)
	}
	for _, entry := range note.Entry {
		if entry.ID.String() != igUserID {
			continue
		}
		if opt.DMs {
			for _, ev := range entry.Messaging {
				add(directJob(ev, igUserID, opt))
			}
		}
		for _, change := range entry.Changes {
			field := strings.ToLower(change.Field)
			switch field {
			case "comments", "live_comments":
				if field == "comments" && !opt.Comments {
					continue
				}
				if field == "live_comments" && !opt.LiveComments {
					continue
				}
				var value commentValue
				if json.Unmarshal(change.Value, &value) != nil {
					continue
				}
				add(inviteJob(value, igUserID, ownUsername, opt))
			case "messages":
				if !opt.DMs {
					continue
				}
				var ev messagingEvent
				if json.Unmarshal(change.Value, &ev) != nil {
					continue
				}
				add(directJob(ev, igUserID, opt))
			}
		}
	}
	return jobs, nil
}

func inviteJob(value commentValue, igUserID, ownUsername string, opt Options) (Job, bool) {
	id := value.ID.String()
	if !digits(id) || value.From.SelfIGScopedID != "" || value.From.ID.String() == igUserID {
		return Job{}, false
	}
	if ownUsername != "" && strings.EqualFold(value.From.Username, ownUsername) {
		return Job{}, false
	}
	ok, loose := keyword.Hit(value.Text, opt.Keyword, opt.InsideWord, opt.Fuzzy)
	if !ok {
		return Job{}, false
	}
	quiet := loose && opt.QuietOver > 0 && utf8.RuneCountInString(value.Text) > opt.QuietOver
	return Job{Kind: KindInvite, Key: "invite:" + id, Target: id, User: value.From.Username, Quiet: quiet}, true
}

func directJob(ev messagingEvent, igUserID string, opt Options) (Job, bool) {
	if ev.Message == nil || ev.Message.IsEcho || ev.Message.IsDeleted || ev.Message.IsUnsupported {
		return Job{}, false
	}
	sender := ev.Sender.ID.String()
	if !digits(sender) || sender == igUserID {
		return Job{}, false
	}
	if recip := ev.Recipient.ID.String(); recip != "" && recip != igUserID {
		return Job{}, false
	}
	ok, _ := keyword.Hit(ev.Message.Text, opt.Keyword, opt.InsideWord, opt.Fuzzy)
	if !ok {
		return Job{}, false
	}
	key := ev.Message.MID
	if !safeKey(key) {
		key = sender + ":" + strconv.FormatInt(ev.Timestamp, 10)
	}
	return Job{Kind: KindDirect, Key: "direct:" + key, Target: sender}, true
}

func safeKey(s string) bool {
	if len(s) < 1 || len(s) > 200 {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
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
