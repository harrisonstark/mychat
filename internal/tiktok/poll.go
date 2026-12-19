package tiktok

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
	maxVideoPages   = 1
	maxCommentPages = 3
	maxReplyPages   = 3
	maxReplyFetches = 10
	maxCommentLists = 24
)

type Poller struct {
	Client     *Client
	OpenID     string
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
	if p.Interval < 60*time.Second {
		p.Interval = 60 * time.Second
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
	videos, err := p.recentVideos(ctx)
	if err != nil {
		p.logErr("tiktok videos", err)
		p.hold(err, now)
		return
	}
	fetches := 0
	scanned, err := p.scanComments(ctx, videos, cutoff)
	if err != nil {
		p.logErr("tiktok comments", err)
		p.hold(err, now)
		if IsAuth(err) || IsQuota(err) {
			return
		}
	}
	for _, item := range scanned {
		if ctx.Err() != nil {
			return
		}
		video := item.video
		for _, thread := range item.threads {
			if ctx.Err() != nil {
				return
			}
			replies, ready := p.threadReplies(ctx, video.ID, thread, &fetches)
			if !ready {
				continue
			}
			if alreadyInvited(thread, replies, p.LinkURL, p.ReplyText) {
				continue
			}
			match, ok := matchThread(thread, replies, video.ID, p.Keyword, p.InsideWord, p.Fuzzy, p.LinkURL, p.ReplyText, cutoff)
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
				p.Log("tiktok daily reply cap reached")
				return
			}
			err := p.Client.Reply(ctx, p.OpenID, match.VideoID, match.ParentID, p.ReplyText)
			if err == nil {
				p.complete(match)
				p.replied++
				p.Log("tiktok reply sent target=%s", match.ParentID)
				continue
			}
			if p.invitePresent(ctx, match.VideoID, match.ParentID) {
				p.complete(match)
				p.replied++
				p.Log("tiktok reply already present target=%s", match.ParentID)
				continue
			}
			if IsAuth(err) {
				p.release(match)
				p.Log("tiktok auth failed, re-run -tiktok-auth: %s", err.Error())
				return
			}
			if IsQuota(err) {
				p.release(match)
				p.quotaUntil = now.Add(5 * time.Minute)
				p.Log("tiktok rate limited")
				return
			}
			if IsTemporary(err) {
				p.release(match)
				p.Log("tiktok reply failed target=%s err=%s", match.ParentID, err.Error())
				continue
			}
			p.complete(match)
			p.Log("tiktok reply rejected target=%s err=%s", match.ParentID, err.Error())
		}
	}
}

func (p *Poller) threadReplies(ctx context.Context, videoID string, thread Comment, fetches *int) ([]Comment, bool) {
	replies := thread.ReplyList
	if thread.Replies < 3 && thread.Replies <= len(replies) {
		return replies, true
	}
	if alreadyInvited(thread, replies, p.LinkURL, p.ReplyText) {
		return replies, true
	}
	if *fetches >= maxReplyFetches {
		return nil, false
	}
	*fetches++
	full, complete, err := p.allReplies(ctx, videoID, thread.ID)
	if err != nil {
		p.logErr("tiktok replies", err)
		return nil, false
	}
	if !complete {
		return nil, false
	}
	return full, true
}

func (p *Poller) invitePresent(ctx context.Context, videoID, parentID string) bool {
	replies, complete, err := p.allReplies(ctx, videoID, parentID)
	if err != nil || !complete {
		return false
	}
	return alreadyInvited(Comment{}, replies, p.LinkURL, p.ReplyText)
}

type scannedVideo struct {
	video   Video
	threads []Comment
	cursor  string
	more    bool
}

func (p *Poller) scanComments(ctx context.Context, videos []Video, cutoff time.Time) ([]scannedVideo, error) {
	out := make([]scannedVideo, 0, len(videos))
	lists := 0
	var firstErr error
	for _, video := range videos {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if lists >= maxCommentLists {
			break
		}
		threads, cursor, more, err := p.commentPage(ctx, video.ID, "", cutoff)
		lists++
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			if IsAuth(err) || IsQuota(err) {
				return out, err
			}
			p.logErr("tiktok comments", err)
			continue
		}
		out = append(out, scannedVideo{video: video, threads: threads, cursor: cursor, more: more})
	}
	for i := range out {
		for page := 1; page < maxCommentPages && out[i].more && lists < maxCommentLists; page++ {
			threads, cursor, more, err := p.commentPage(ctx, out[i].video.ID, out[i].cursor, cutoff)
			lists++
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				if IsAuth(err) || IsQuota(err) {
					return out, err
				}
				p.logErr("tiktok comments", err)
				break
			}
			out[i].threads = append(out[i].threads, threads...)
			out[i].cursor = cursor
			out[i].more = more
		}
	}
	return out, firstErr
}

func (p *Poller) commentPage(ctx context.Context, videoID, cursor string, cutoff time.Time) ([]Comment, string, bool, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	comments, next, more, err := p.Client.ListComments(reqCtx, p.OpenID, videoID, cursor)
	cancel()
	if err != nil {
		return nil, "", false, err
	}
	var out []Comment
	older := false
	for _, comment := range comments {
		if comment.ParentID != "" {
			continue
		}
		if !comment.CreatedAt.IsZero() && comment.CreatedAt.Before(cutoff) && comment.Replies == 0 {
			older = true
			continue
		}
		out = append(out, comment)
	}
	if older {
		return out, "", false, nil
	}
	return out, next, more, nil
}

func (p *Poller) recentVideos(ctx context.Context) ([]Video, error) {
	var out []Video
	cursor := ""
	for i := 0; i < maxVideoPages; i++ {
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		videos, next, more, err := p.Client.ListVideos(reqCtx, p.OpenID, cursor)
		cancel()
		if err != nil {
			return nil, err
		}
		out = append(out, videos...)
		if !more || next == "" {
			break
		}
		cursor = next
	}
	return out, nil
}

func (p *Poller) allReplies(ctx context.Context, videoID, parentID string) ([]Comment, bool, error) {
	var out []Comment
	cursor := ""
	for i := 0; i < maxReplyPages; i++ {
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		replies, next, more, err := p.Client.ListReplies(reqCtx, p.OpenID, videoID, parentID, cursor)
		cancel()
		if err != nil {
			return nil, false, err
		}
		out = append(out, replies...)
		if !more || next == "" {
			return out, true, nil
		}
		cursor = next
	}
	return out, false, nil
}

func matchThread(thread Comment, replies []Comment, videoID, word string, inside, fuzzy bool, linkURL, replyText string, cutoff time.Time) (job, bool) {
	owners := ownerIDs(thread, replies)
	marks := inviteMarks(linkURL, replyText)
	candidates := append([]Comment{thread}, replies...)
	for _, comment := range candidates {
		if comment.Owner || comment.Hidden || comment.AuthorID == "" || owners[comment.AuthorID] {
			continue
		}
		if !comment.CreatedAt.IsZero() && comment.CreatedAt.Before(cutoff) {
			continue
		}
		if containsInvite(comment.Text, marks) {
			continue
		}
		if ok, _ := keyword.Hit(comment.Text, word, inside, fuzzy); !ok {
			continue
		}
		parent := thread.ID
		if comment.ParentID != "" {
			parent = comment.ParentID
		}
		return job{
			CommentID: comment.ID,
			ParentID:  parent,
			VideoID:   videoID,
			AuthorID:  comment.AuthorID,
		}, true
	}
	return job{}, false
}

func alreadyInvited(thread Comment, replies []Comment, linkURL, replyText string) bool {
	marks := inviteMarks(linkURL, replyText)
	if containsInvite(thread.Text, marks) {
		return true
	}
	for _, reply := range replies {
		if containsInvite(reply.Text, marks) {
			return true
		}
	}
	return false
}

func ownerIDs(thread Comment, replies []Comment) map[string]bool {
	out := map[string]bool{}
	if thread.Owner && thread.AuthorID != "" {
		out[thread.AuthorID] = true
	}
	for _, reply := range replies {
		if reply.Owner && reply.AuthorID != "" {
			out[reply.AuthorID] = true
		}
	}
	return out
}

func containsInvite(text string, marks []string) bool {
	for _, mark := range marks {
		if mark != "" && strings.Contains(text, mark) {
			return true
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

func commentKey(j job) string { return "tiktok:comment:" + j.CommentID }

func videoKey(j job) string {
	video := j.VideoID
	if video == "" {
		video = j.ParentID
	}
	return "tiktok:video:" + video + ":" + j.AuthorID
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
	day := now.UTC().Format("2006-01-02")
	if day != p.day {
		p.day = day
		p.replied = 0
	}
}

func (p *Poller) hold(err error, now time.Time) {
	if IsQuota(err) {
		p.quotaUntil = now.Add(5 * time.Minute)
	}
}

func (p *Poller) logErr(label string, err error) {
	if IsAuth(err) {
		p.Log("%s auth failed, re-run -tiktok-auth: %s", label, err.Error())
		return
	}
	if IsQuota(err) {
		p.Log("%s rate limited", label)
		return
	}
	p.Log("%s failed: %s", label, err.Error())
}
