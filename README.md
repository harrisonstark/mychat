# mychat

A small keyword responder. Instagram is a webhook: when someone comments your keyword, it sends them one private DM. YouTube and TikTok are pollers: the same keyword gets one public reply, because those platforms cannot send the Instagram-style private reply. You choose the word, the message, and which extras are on. Nothing in the default message is a promotion.

Instagram adds its own line, “messaged you about a comment you made on their post,” and the See Post link. This service only sends the message under that.

On Instagram it does not reply in public unless you turn a public reply on. It does not message anyone who has not commented or, if you enable it, DM'd the keyword.

On YouTube and TikTok the public reply is `INVITE_TEXT`, plus `LINK_URL` on its own line when that link is set. Each person gets that reply once per video.

The process listens on **port 53117**. Put nginx with HTTPS in front of it. Meta will not call a bare HTTP address. YouTube and TikTok do not need a public webhook.

## Run

```powershell
copy .env.example .env
# fill Instagram secrets, YouTube secrets, TikTok secrets, or a combination
docker compose up -d --build --force-recreate
docker compose logs -f
```

`--force-recreate` is required after every `.env` edit. A plain `up` leaves the old environment in the existing container.

`http://127.0.0.1:53117/health` returns `ok` once one complete platform is set. Instagram needs the four Meta/IG secrets. YouTube needs the four YT secrets. TikTok needs the four TT secrets. A half-filled platform keeps the process up and unhealthy. A blank `.env` does the same instead of restarting. Do not publish `/health` on the public site.

The container is `restart: unless-stopped`. Docker itself has to start on boot (Docker Desktop “start when you sign in”, or `systemctl enable --now docker` on Linux). Do not `docker compose stop` if you want it back after a reboot.

If you change `PORT`, change the published port in `docker-compose.yml` too. The compose file pins `PORT=53117` so the healthcheck and the published port stay the same.

## Configure

Every behavior is a variable in `.env`. `on` and `off` are the only switch values.

| Variable | Default | What it does |
| --- | --- | --- |
| `KEYWORD` | `INFO` | Letters and digits. Matched in any case. |
| `MATCH_INSIDE_WORD` | `off` | `on` also matches the keyword inside a longer word. |
| `MATCH_FUZZY` | `off` | `on` also matches one insertion, deletion, substitution, or swapped pair (`infp` for `info`, `macth` for `match`). |
| `COMMENTS` | `on` | DM people who comment the keyword. |
| `LIVE_COMMENTS` | `off` | Same DM for live comments, only while the live is on. |
| `DMS` | `off` | Reply when someone DMs the keyword. |
| `INVITE_TEXT` | `Thanks for commenting.` | The DM body. 1–640 bytes. |
| `LINK_URL` | empty | `https` link. Empty sends plain text. |
| `LINK_TITLE` | `Open` | Button label, 1–20 characters. Used only when `LINK_URL` is set. |
| `PUBLIC_ON_SENT` | `off` | After a comment DM is accepted, reply under the comment. |
| `PUBLIC_SENT_TEXT` | `@{user} sent!` | That reply. `{user}` becomes `@username`. |
| `PUBLIC_ON_BLOCKED` | `off` | If Instagram refuses the DM, reply under the comment instead. |
| `PUBLIC_BLOCKED_TEXT` | see `.env.example` | Same placeholders, plus `{keyword}`. |
| `PUBLIC_QUIET_OVER` | `20` | When the comment is longer than this and the hit was only a fuzzy typo, send the DM and skip the public reply. `0` disables that skip. |
| `IG_USERNAME` | empty | Skip comments from this username. |
| `GRAPH_BASE_URL` | `https://graph.facebook.com` | `https://graph.instagram.com` for Instagram Login. |
| `GRAPH_API_VERSION` | `v27.0` | |
| `IG_TOKEN_REFRESH` | `off` | `on` only for an Instagram Login token on `graph.instagram.com`. |
| `PORT` | `53117` | |
| `BIND` | `0.0.0.0` | |
| `YT_REPLY_TEXT` | invite, plus link | Public YouTube reply. |
| `YT_POLL_SECONDS` | `60` | How often to check YouTube comments. |
| `YT_LOOKBACK_HOURS` | `24` | Ignore older YouTube comments. |
| `YT_MAX_REPLIES` | `150` | Daily YouTube reply cap. |
| `TT_REPLY_TEXT` | invite, plus link | Public TikTok reply. |
| `TT_POLL_SECONDS` | `60` | How often to check TikTok comments. Minimum 60. |
| `TT_LOOKBACK_HOURS` | `24` | Ignore older TikTok comments. |
| `TT_MAX_REPLIES` | `150` | Daily TikTok reply cap. |

At least one of `COMMENTS`, `LIVE_COMMENTS`, or `DMS` must be `on` when Instagram is enabled. Leave a platform's secrets blank to skip that platform.

Secret minimums, reported by length if they fail: `META_APP_SECRET` 32, `META_VERIFY_TOKEN` 24, `IG_ACCESS_TOKEN` 40, `IG_USER_ID` 5–32 digits.

Put a code or link on its own line inside `INVITE_TEXT` if you want it easy to copy. A second DM after a comment is not available. See below.

## Meta app

Use a professional Instagram account (business or creator), set to public. A new Meta app uses **Unified Login**. You do not need a Facebook Page, and you do not need a registered company. You do need a business portfolio, which is a folder in Meta Business Suite.

A Facebook login is only needed to open [developers.facebook.com](https://developers.facebook.com/).

1. App Dashboard → create an app and add the Instagram product.
2. App secret → `META_APP_SECRET`.
3. `openssl rand -hex 24` → `META_VERIFY_TOKEN`. Paste the same value into the webhook form.
4. Generate a Business Integration System User token → `IG_ACCESS_TOKEN`. Permissions are `instagram_basic`, `instagram_manage_comments`, and `instagram_manage_messages`. Those are the `instagram_*` family, not `instagram_business_*`.
5. Do not call `ig_exchange_token`. `/me` on this token is the system user, not the Instagram account.
6. The Instagram id:

```text
GET https://graph.facebook.com/v27.0/me/assigned_instagram_accounts?fields=id,username&access_token=TOKEN
```

Use `data[].id` next to your username. That value is `IG_USER_ID`.

7. Set `GRAPH_BASE_URL=https://graph.facebook.com` and `GRAPH_API_VERSION=v27.0`. A Unified Login token sent to `graph.instagram.com` returns Invalid OAuth.
8. Leave `IG_TOKEN_REFRESH` off. The 60-day Instagram Login refresh does not apply.
9. A redirect URL is not required for a token you generate in the dashboard. If a form blocks save, `https://YOUR_DOMAIN/` is a dummy. The webhook callback is separate.
10. Webhook callback: `https://YOUR_DOMAIN/webhook`. The path has to be exact. `GET /` and any other path are 404 and are not comments.
11. Subscribe the account with POST, not by pasting the URL into a browser:

```text
curl.exe -X POST "https://graph.facebook.com/v27.0/IG_USER_ID/subscribed_apps" -d "subscribed_fields=comments" -d "access_token=TOKEN"
```

Add `messages` when `DMS=on`. Add `live_comments` when `LIVE_COMMENTS=on`. Success is `{"success":true}`. Include every field you still want. A later subscribe call replaces the list.

12. While the app is unpublished, only people with a role on the app fire webhooks: admin, developer, or Instagram tester. Invite a tester from the app, then on Instagram (web) open Settings → Website permissions → Apps and websites → Tester invites. Comments from the professional account itself are ignored. Test from a different account that has a role.
13. Random followers do nothing until the app is Live and the permissions have Advanced Access. You do not need that to test your own accounts.

### If DMs say you are not the thread owner

A private reply to a comment is allowed through. A reply inside an existing DM thread is not, until your app owns that thread.

In [Meta Business Suite](https://business.facebook.com/), select the portfolio that contains the Instagram account. Open Settings → Integrations → Conversation routing. Select the Instagram profile, choose Set up, and pick this app as the default. If you see Take control of conversations, turn it on.

There does not have to be a Facebook Page. If a Page is linked, the same choice is under the Page’s Advanced messaging / Instagram conversation routing. Remove old DM tools under Instagram → Settings → Website permissions → Apps and websites, or they can keep the thread.

### Instagram Login

Older apps use Instagram Login instead of Unified Login.

- Host is `https://graph.instagram.com`.
- Permissions are `instagram_business_basic`, `instagram_business_manage_comments`, `instagram_business_manage_messages`.
- The token is a long-lived user token, about 60 days. Set `IG_TOKEN_REFRESH=on` or replace `IG_ACCESS_TOKEN` and recreate the container.
- The numeric id comes from the Instagram Login user id, not from `assigned_instagram_accounts`.

## YouTube

YouTube has no comment webhooks and no DMs. This process polls the official YouTube Data API and posts one public reply on your own channel.

1. Create a Google Cloud project, enable **YouTube Data API v3**, and create an OAuth client of type Desktop or Web.
2. Add this authorized redirect URI: `http://127.0.0.1:53682/youtube/callback`
3. Put the client id and secret in `YT_CLIENT_ID` and `YT_CLIENT_SECRET`.
4. On a computer with a browser, not inside the container, run:

```powershell
$env:YT_CLIENT_ID="..."
$env:YT_CLIENT_SECRET="..."
go run ./cmd/server -youtube-auth
```

5. Sign in as the channel owner and allow access. Copy `YT_REFRESH_TOKEN` into `.env`.
6. Put the channel id (`UC…`) in `YT_CHANNEL_ID`.
7. Publish the OAuth consent screen to Production before relying on the token. An External app left in Testing issues refresh tokens that die after 7 days. Tokens minted while Testing stay short-lived, so run `-youtube-auth` again after publishing.

The poller checks new comments about once a minute. It answers comments from the last 24 hours, skips comments from your own channel, and skips a thread that already has your reply text or link. Shorts comments use the same path. Live chat and community posts are out of scope.

Default daily cap is 150 replies. Each reply costs 50 units, and listing comments costs extra, so the cap stays inside YouTube's default 10,000-unit quota for a quiet channel. After a quota error the poller waits until midnight Pacific.

## TikTok

TikTok comment-to-DM is only available for some Business accounts in a few countries. The reliable official path is the Accounts API: list comments on your own videos and post a public reply.

1. Create a TikTok API for Business app and complete the Accounts API Access Application Form.
2. Enable Account Media and Account Comment, including comment manage.
3. Add a TikTok account holder redirect URL. It must be HTTPS, end with `/`, and have no port. Example: `https://example.com/tiktok/callback/`
4. Put the App ID in `TT_CLIENT_KEY` and the secret in `TT_CLIENT_SECRET`.
5. On a computer with a browser, not inside the container, run:

```powershell
$env:TT_CLIENT_KEY="..."
$env:TT_CLIENT_SECRET="..."
$env:TT_REDIRECT_URI="https://example.com/tiktok/callback/"
go run ./cmd/server -tiktok-auth
```

6. Sign in as the TikTok account owner and allow `video.list`, `comment.list`, and `comment.list.manage`. After the redirect, paste the `code` or the full redirect URL.
7. Copy `TT_REFRESH_TOKEN` and `TT_OPEN_ID` into `.env`.

The poller checks the latest 20 videos about once a minute. It answers comments from the last 24 hours, skips comments from your own account, and skips a thread that already has your reply text or link. Access tokens last about a day and are refreshed in memory. Refresh tokens last about a year. The container cannot save a rotated refresh token, so if polling fails with an auth error after a recreate, run `-tiktok-auth` again.

Default daily cap is 150 replies. After a rate-limit error the poller waits five minutes.

## nginx

TLS stays on the public host. Proxy to the computer running the container over HTTP. The container does not speak TLS. Forward `X-Hub-Signature-256` unchanged.

```nginx
server {
    listen 80;
    server_name YOUR_DOMAIN;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    server_name YOUR_DOMAIN;
    # ssl_certificate and ssl_certificate_key here

    location = /webhook {
        proxy_pass http://SECOND_COMPUTER:53117/webhook;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        client_max_body_size 1m;
        proxy_read_timeout 20s;
    }
}
```

Prefer a private path for that hop. If port 53117 has to cross a network, firewall it so only the nginx host can connect. Unsigned requests are rejected either way.

Meta’s verify button sends `GET /webhook?hub.mode=subscribe&hub.verify_token=...&hub.challenge=...`. The process answers with the challenge only when the token matches. A missing or wrong token is 403. The token is not written to the log.

## Behavior

- Default matching is a whole word, any case. `info`, `Info!`, and `please INFO` count. `information` does not.
- `MATCH_INSIDE_WORD=on` makes `information` count.
- `MATCH_FUZZY=on` makes a one-letter misspelling count, including a swapped pair. Words that are merely one letter away, such as `watch` for `match`, count too. That is why it is off by default.
- Zero-width characters are ignored, so they cannot hide the word.
- A comment gets one private reply. That is the only DM Meta allows for that comment. A second message after it is a normal DM. Instagram rejects it until the person replies, and it can also fail with “not the thread owner” when the inbox owns the thread. This service does not send that second message.
- `LINK_URL` turns the DM into one button under the text. The button opens that URL.
- `PUBLIC_ON_SENT=on` adds one public reply under the comment after the DM is accepted. The default text is `@username sent!`.
- `PUBLIC_ON_BLOCKED=on` adds one public reply when Instagram refuses the DM because the account does not accept messages from people they do not follow (Graph code 10, subcode 2534022), or because a button or media cannot be sent to a non-follower (code 2, subcode 1545133). Other errors stay in the log and do not get a public reply.
- `PUBLIC_QUIET_OVER` skips those public replies when the comment is long and the only reason it matched was a fuzzy typo. The DM still goes out. An exact keyword, including one inside a longer word, still gets the public reply.
- A DM of the keyword, when `DMS=on`, gets the same message back in that chat. It does not get a public comment. That send can still fail with “not the thread owner” until conversation routing names this app.
- Meta retries are ignored after a successful send.
- The send happens in the background. The webhook answers as soon as the event is queued.
- Logs include the comment id or user id and Graph’s status code. They do not include the token, the app secret, or the comment text.
- YouTube and TikTok use the same `KEYWORD`, `MATCH_INSIDE_WORD`, and `MATCH_FUZZY` rules. A nested match is answered on that parent thread. One reply per person per video.

## Security

- The webhook body is checked with HMAC-SHA256 (`X-Hub-Signature-256`). The verify token is compared as a hash so its length does not leak.
- The access token is sent as a bearer header. It is not put in the URL or the log.
- Graph calls do not follow redirects and do not use an environment proxy. Only `graph.facebook.com` and `graph.instagram.com` are allowed.
- YouTube calls are limited to `youtube.googleapis.com` and `www.googleapis.com`. TikTok calls are limited to `business-api.tiktok.com`. Access tokens stay in headers, not URLs or logs.
- The image is a static binary on scratch, user 65532, read-only, all capabilities dropped, no new privileges, 64 MB memory, 64 processes.

## When something looks wrong

- `config: META_APP_SECRET is N characters` means the value is too short. An empty value and a short placeholder fail the same check. The log prints the length, not the secret.
- After editing `.env`, recreate the container. `docker compose up -d` alone keeps the old environment.
- A subscribe URL opened in the browser is a GET and does not subscribe the account.
- Invalid OAuth from `graph.instagram.com` with a new app means the token is Unified Login. Point `GRAPH_BASE_URL` at `graph.facebook.com`.
- One 404 on `GET /` is the wrong path. A comment is `POST /webhook`.
- “The action is invalid since it's not the thread owner” is conversation routing, not a bad token. Set the default app as described above. The first comment DM can still succeed while a later DM fails.
- A phone number that Instagram shows in Accounts Center can still be “not associated” on the developer phone form. That form checks the Facebook account you are logged into, not a number that only exists on Instagram.
