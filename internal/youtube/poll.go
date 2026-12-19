package youtube

import (
	"context"
	"log"
	"net/url"
	"strings"
	"time"

	"mychat/internal/dedup"
	"mychat/internal/keyword"
)

const (
	maxThreadPages  = 5
	maxReplyPages   = 5
	maxReplyFetches = 40
)

type Poller struct {
	Client     *Client
	ChannelID  string
	Keyword    string
	InsideWord bool
	Fuzzy      bool
	ReplyText  string
	LinkURL    string
	Lookback   time.Duration
	Interval   time.Duration
	MaxReplies int
	Seen       *dedup.Set
	Now        func() time.Time
	Log        func(string, ...any)

	day        string
	replied    int
	quotaUntil time.Time
}

type job struct {
	CommentID string
	ParentID  string
	VideoID   string
	AuthorID  string
}

func (p *Poller) Run(ctx context.Context) {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Log == nil {
		p.Log = log.Printf
	}
	if p.Interval < 15*time.Second {
		p.Interval = 15 * time.Second
	}
	p.poll(ctx)
	timer := time.NewTimer(p.Interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			p.poll(ctx)
			timer.Reset(p.Interval)
		}
	}
}

func (p *Poller) poll(ctx context.Context) {
	now := p.Now()
	if !p.quotaUntil.IsZero() && now.Before(p.quotaUntil) {
		return
	}
	p.resetDay(now)
	cutoff := now.Add(-p.Lookback)
	threads, err := p.recentThreads(ctx, cutoff)
	if err != nil {
		p.logErr("youtube list", err)
		if IsQuota(err) {
			p.quotaUntil = nextPacificMidnight(now)
		}
		return
	}
	fetches := 0
	for _, thread := range threads {
		if ctx.Err() != nil {
			return
		}
		if !thread.CanReply {
			continue
		}
		replies, ready := p.threadReplies(ctx, thread, &fetches)
		if !ready {
			continue
		}
		if alreadyInvited(replies, p.ChannelID, p.LinkURL, p.ReplyText) {
			continue
		}
		match, ok := matchThread(thread, replies, p.ChannelID, p.Keyword, p.InsideWord, p.Fuzzy, cutoff)
		if !ok {
			continue
		}
		if p.Seen != nil && !p.Seen.Claim(videoKey(match)) {
			continue
		}
		if p.Seen != nil && !p.Seen.Claim(commentKey(match)) {
			p.Seen.Release(videoKey(match))
			continue
		}
		if p.MaxReplies > 0 && p.replied >= p.MaxReplies {
			p.release(match)
			p.Log("youtube daily reply cap reached")
			return
		}
		err := p.Client.Reply(ctx, match.ParentID, p.ReplyText)
		if err == nil {
			p.complete(match)
			p.replied++
			p.Log("youtube reply sent target=%s", match.ParentID)
			continue
		}
		if p.invitePresent(ctx, match.ParentID) {
			p.complete(match)
			p.replied++
			p.Log("youtube reply already present target=%s", match.ParentID)
			continue
		}
		if IsAuth(err) {
			p.release(match)
			p.Log("youtube auth failed, re-run -youtube-auth: %s", err.Error())
			return
		}
		if IsQuota(err) {
			p.release(match)
			p.quotaUntil = nextPacificMidnight(now)
			p.Log("youtube quota exceeded")
			return
		}
		if IsTemporary(err) {
			p.release(match)
			p.Log("youtube reply failed target=%s err=%s", match.ParentID, err.Error())
			continue
		}
		p.complete(match)
		p.Log("youtube reply rejected target=%s err=%s", match.ParentID, err.Error())
	}
}

func (p *Poller) threadReplies(ctx context.Context, thread Thread, fetches *int) ([]Comment, bool) {
	replies := thread.Replies
	if thread.TotalReplies == len(replies) {
		return replies, true
	}
	if alreadyInvited(replies, p.ChannelID, p.LinkURL, p.ReplyText) {
		return replies, true
	}
	if *fetches >= maxReplyFetches {
		return nil, false
	}
	*fetches++
	full, complete, err := p.allReplies(ctx, thread.Top.ID)
	if err != nil {
		p.logErr("youtube replies", err)
		return nil, false
	}
	if !complete {
		return nil, false
	}
	return full, true
}

func (p *Poller) invitePresent(ctx context.Context, parentID string) bool {
	replies, complete, err := p.allReplies(ctx, parentID)
	if err != nil || !complete {
		return false
	}
	return alreadyInvited(replies, p.ChannelID, p.LinkURL, p.ReplyText)
}

func (p *Poller) recentThreads(ctx context.Context, cutoff time.Time) ([]Thread, error) {
	var out []Thread
	page := ""
	for i := 0; i < maxThreadPages; i++ {
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		threads, next, err := p.Client.ListThreads(reqCtx, p.ChannelID, page)
		cancel()
		if err != nil {
			return nil, err
		}
		older := false
		for _, thread := range threads {
			if !thread.Top.PublishedAt.IsZero() && thread.Top.PublishedAt.Before(cutoff) {
				older = true
				continue
			}
			out = append(out, thread)
		}
		if next == "" || older {
			break
		}
		page = next
	}
	return out, nil
}

func (p *Poller) allReplies(ctx context.Context, parentID string) ([]Comment, bool, error) {
	var out []Comment
	page := ""
	for i := 0; i < maxReplyPages; i++ {
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		replies, next, err := p.Client.ListReplies(reqCtx, parentID, page)
		cancel()
		if err != nil {
			return nil, false, err
		}
		out = append(out, replies...)
		if next == "" {
			return out, true, nil
		}
		page = next
	}
	return out, false, nil
}

func matchThread(thread Thread, replies []Comment, channelID, word string, inside, fuzzy bool, cutoff time.Time) (job, bool) {
	candidates := append([]Comment{thread.Top}, replies...)
	for _, comment := range candidates {
		if comment.AuthorChannelID == "" || comment.AuthorChannelID == channelID {
			continue
		}
		if !comment.PublishedAt.IsZero() && comment.PublishedAt.Before(cutoff) {
			continue
		}
		if ok, _ := keyword.Hit(comment.Text, word, inside, fuzzy); !ok {
			continue
		}
		parent := thread.Top.ID
		if parent == "" {
			parent = thread.ID
		}
		return job{
			CommentID: comment.ID,
			ParentID:  parent,
			VideoID:   thread.VideoID,
			AuthorID:  comment.AuthorChannelID,
		}, true
	}
	return job{}, false
}

func alreadyInvited(replies []Comment, channelID, linkURL, replyText string) bool {
	marks := inviteMarks(linkURL, replyText)
	for _, reply := range replies {
		if reply.AuthorChannelID != channelID {
			continue
		}
		for _, mark := range marks {
			if mark != "" && strings.Contains(reply.Text, mark) {
				return true
			}
		}
	}
	return false
}

func inviteMarks(linkURL, replyText string) []string {
	var marks []string
	if replyText != "" {
		marks = append(marks, replyText)
	}
	if linkURL != "" {
		marks = append(marks, linkURL)
		if u, err := url.Parse(linkURL); err == nil {
			u.Fragment = ""
			if trimmed := u.String(); trimmed != "" && trimmed != linkURL {
				marks = append(marks, trimmed)
			}
		}
	}
	return marks
}

func commentKey(j job) string { return "youtube:comment:" + j.CommentID }

func videoKey(j job) string {
	video := j.VideoID
	if video == "" {
		video = j.ParentID
	}
	return "youtube:video:" + video + ":" + j.AuthorID
}

func (p *Poller) complete(j job) {
	if p.Seen == nil {
		return
	}
	p.Seen.Complete(commentKey(j))
	p.Seen.Complete(videoKey(j))
}

func (p *Poller) release(j job) {
	if p.Seen == nil {
		return
	}
	p.Seen.Release(commentKey(j))
	p.Seen.Release(videoKey(j))
}

func (p *Poller) resetDay(now time.Time) {
	day := now.In(pacific()).Format("2006-01-02")
	if day != p.day {
		p.day = day
		p.replied = 0
	}
}

func nextPacificMidnight(now time.Time) time.Time {
	loc := pacific()
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, loc)
}

func pacific() *time.Location {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return time.FixedZone("PT", -8*3600)
	}
	return loc
}

func (p *Poller) logErr(label string, err error) {
	if IsAuth(err) {
		p.Log("%s auth failed, re-run -youtube-auth: %s", label, err.Error())
		return
	}
	if IsQuota(err) {
		p.Log("%s quota exceeded", label)
		return
	}
	p.Log("%s failed: %s", label, err.Error())
}
