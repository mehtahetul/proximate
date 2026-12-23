# Proximate — Feature Status

Live at `https://proximate-hetul.duckdns.org`

Proximate is a proximity-based professional discovery app built around core backend and system-design concepts. Stack: Go, Gin, GORM,
PostgreSQL + PostGIS, Redis (`go-redis/v9`), JWT (`golang-jwt`), `godotenv`,
`golang-migrate`, `coder/websocket`. The frontend is plain HTML, CSS and JavaScript, served by
the Go binary. Deployed on one AWS Lightsail server running Docker
Compose, behind Caddy (HTTPS).

---

## Features

### 1. Project Scaffold & Environment
- Go module + Gin server bootstrapped; PostgreSQL and Redis via Homebrew.
- `GET /health` liveness check. Source hosted on GitHub.

### 2. Core Schema, PostGIS & Auth Endpoints
- PostGIS enabled; `users` table with UUID primary keys (`gen_random_uuid()`); GORM as ORM.
- `POST /auth/register`, `POST /auth/login`, passwords hashed with **bcrypt**.
- Login returns the same `"invalid credentials"` error for unknown email and wrong
  password, so it doesn't leak which one failed.

### 3. JWT Middleware, Location & Nearby Search, Refresh Tokens
- **`RequireAuth`** validates `Authorization: Bearer <token>`, enforces HMAC signing
  (blocks the **`alg:none` attack**), and puts `user_id` on the Gin context.
- Public (`/auth/*`) vs protected route groups.
- `PUT /location`, `GET /nearby` via PostGIS `ST_DWithin` + `ST_Distance`.
- Access token: 15-min HS256 JWT. Refresh token: random 64-char hex (not a JWT),
  stored server-side with 7-day expiry, revocable. `POST /auth/refresh`, `POST /auth/logout`.
  (It now lives in a cookie and lasts 1 or 30 days.)

### 4. Redis Caching & Rate Limiting
- Cache-aside on `/nearby`: key `nearby:<userID>:<lat>:<lng>:<radius>` (lat/lng rounded
  to 4 dp), 30 s TTL, `X-Cache: HIT/MISS` header.
- Fixed Window rate limiting via Redis `INCR` + `EXPIRE` (later made atomic), keyed by user ID or client IP.
  `/auth/*` 10/min (later split per route), `/location` and `/nearby` 30/min. **Fail-open** if Redis is down.

### 5. User Profile API
- Separate `profiles` table, one-to-one with `users` (UNIQUE FK, `ON DELETE CASCADE`):
  auth data and identity data change for different reasons.
- Strict REST: `POST /profile` create-only (409 if exists), `PUT /profile` partial update
  via pointer fields, `GET /profile/me`, `GET /profile/:id`.
- `/nearby` uses `INNER JOIN profiles`: no profile → not discoverable.
- Note: GORM infers `LinkedInURL` → `linked_in_url`; hand-written SQL uses
  `linkedin_url`. Always add explicit `gorm:"column:..."` tags. (The same issue recurred in the connections work.)

### 6. Cursor-Based Pagination on `/nearby`
- Opaque base64 cursor of `(distance_metres, user_id)`; `user_id` breaks distance ties.
  (Now encrypted: base64 can be read by anyone, so this leaked exact distances.)
- Cache stores the **full unpaginated list**; pages are sliced in Go so every page in a
  30 s window comes from one consistent snapshot.
- Response: `{ users, count, next_cursor, has_more }`; limit default 20, max 50.
- Nil-vs-empty handling: `GetNearby` returns `(value, found)` so "zero results" isn't
  mistaken for a cache miss.

### 7. Location Fuzzing / Privacy Layer
- Five-tier distance buckets to defeat **trilateration**. Labels: Within 100 m /
  100 to 250 m / 250 to 500 m / 500 m to 1 km / Over 1 km. Buckets alone were not enough; see section 14.
- Two structs: `models.NearbyUser` (exact distance, used for cache/sort/cursor) and
  `NearbyUserResponse` (bucket only). Bucketing happens only at the response boundary.

### 8. Schema Cleanup & Versioned Migrations
- **golang-migrate** with numbered up/down files (`000001`–`000003`), embedded into the
  binary via `embed.FS` and applied automatically at startup.
- Replaced separate latitude/longitude columns with one **GIST-indexed
  `location GEOGRAPHY(POINT, 4326)`** column, fixing the schema/code mismatch.
- `(distance, id)` tiebreak moved into the SQL `ORDER BY`; skills scan fix.
- `SetTrustedProxies(nil)` so `ClientIP()` can't be spoofed via `X-Forwarded-For`
  (matters for IP-based rate limiting). Later made configurable.
- `scripts/seed.sql`: 9 test users covering edge cases (identical location for tiebreak,
  no profile, invisible, far away, no location). Password for all: `password123`.
  (Later extended to 13 users, so the Nearby page has people at every distance.)

### 9. Connection State Machine
- **Table `connections`** (migration `000004`): one row per *pair*, IDs stored
  smallest-first (`user_low_id < user_high_id` CHECK + UNIQUE pair), so A→B and B→A are
  the same row. Columns: `status`, `actor_id` (who made the last move),
  `declined_by`/`declined_at`, `version`.
- **States:** `PENDING`, `ACCEPTED`, `DECLINED`, `CANCELLED`, `REMOVED`, `BLOCKED`.
- **Rules live in a pure package** (`internal/connection`, `Next(state, actor, action, now)`)
  with no DB/HTTP code, covered by **table-driven unit tests** (the first tests in the project).
- **Product decisions:**
  - **Silent decline:** the sender keeps seeing `pending_outgoing`; the decliner sees nothing.
  - **3-day cooldown** after a decline. It survives cancel + re-send: inside the cooldown a
    new request is recorded as declined immediately and never reaches the receiver.
  - **Mutual requests auto-accept** (B requests A while A's request to B is pending).
  - **Blocking** from any state, by either person; hides both people from each other in
    `/nearby`, `/profile/:id` and connection actions, always as a plain **404** so the
    blocked person can't tell. Only the blocker can unblock (→ `REMOVED`).
  - **LinkedIn URL visible only to connections** (in `/nearby` and `/profile/:id`).
- **Viewer-relative statuses** returned to clients: `none`, `pending_outgoing`,
  `pending_incoming`, `connected`, `blocked` (blocker only). Raw DB statuses never leak.
- **Concurrency:** optimistic locking. `UPDATE ... WHERE id = ? AND version = ?` bumps the
  version; zero rows updated → 409 "changed at the same moment". First insert uses
  `ON CONFLICT DO NOTHING` on the pair. Verified: two simultaneous accepts → one 200, one 409.
- **Cache invalidation:** every transition deletes both users' `/nearby` cache entries using
  Redis `SCAN` (not `KEYS`, which blocks Redis).
- `/nearby` query now uses named parameters, `LEFT JOIN connections` with `LEAST/GREATEST`,
  excludes blocked pairs, and returns `is_connected` (later replaced by `connection_status`).
- **Bug found and fixed:** `NearbyUser.LinkedInURL` was missing its
  `gorm:"column:linkedin_url"` tag since the profile API was added, so `/nearby` never actually returned LinkedIn URLs.
- **Gotcha:** GORM named params end only at space/comma/bracket/newline, so `@me::uuid`
  breaks — use `CAST(@me AS uuid)`.

### 10. Real-Time 1:1 Chat over WebSockets
- **Table `messages`** (migration `000005`), linked to the pair's existing `connections`
  row, so there is no separate conversations table. `id` is an increasing `BIGINT`:
  display order now, later the pagination cursor.
- **Socket auth:** `GET /ws`, then the access token as the **first message** within 10 s.
  Browsers can't set headers on a WebSocket, and a token in the URL would land in logs.
  Token checks live in `internal/auth`, shared with `RequireAuth`.
- **Client sends:** `{type:"auth", token}`, `{type:"send", to, client_id, body}`.
  **Server sends:** `ready`, `sent`, `message`, `error`.
- **Close codes:** `4001` bad or missing token, `4002` token expired (refresh and
  reconnect), `4003` device too slow (reconnect and reload history).
- **Hub** (`internal/chat`): in-memory map of user → open sockets, guarded by a mutex.
  Delivers to all of the recipient's devices and the sender's other devices.
- **Slow devices:** delivery never waits. A device that falls 64 events behind is disconnected.
- **Send flow:** check connected → save → deliver. "Sent" means stored in Postgres.
- **Idempotent sends:** UNIQUE `(sender_id, client_id)`. A retry returns the original
  message and isn't delivered again.
- **Concurrency:** saving a message takes `SELECT ... FOR UPDATE` on the pair's
  connection row, so a block or removal happens fully before or fully after it, and IDs
  within a chat commit in order.
- **Product decisions:**
  - Text only, 2,000 characters max. Connections only.
  - Sender sees "sent" only, no "delivered".
  - Removing a connection keeps the history but stops new messages.
  - **Blocking permanently deletes the chat**, in the same transaction as the block. The
    blocked person gets no live signal; their next send returns "user not found".
- The who-may-message rule is a pure function (`connection.CanMessage`) with table-driven
  tests; the hub is tested with `-race`.
- `go run ./scripts/chat hetul123 bob123`: terminal chat client for testing seeded users.
- **Limitation:** the hub is per process, so this works on one server only. Several servers
  would need Redis pub/sub (outside the current scope).

### 11. Chat History, Read Receipts, Chat List & Message Limits
- **History:** `GET /chats/:userId/messages?cursor=`, newest first, 30 per page. The cursor
  is just the message ID: IDs are unique and increasing, so there is no tiebreak and new
  messages can't shift older pages. One extra row is fetched to work out `has_more`.
  Returns `connected` and `their_read_up_to` too.
- **Read markers** (migration `000006`): `low_read_id` and `high_read_id` on the pair's
  `connections` row, one number per person.
  - Client sends `{type:"read", with, up_to}`. The other person's devices and the
    reader's own other devices get `{type:"read", with, user_id, up_to}` live.
  - One conditional `UPDATE`: the marker only moves forward, and can't pass the newest
    real message.
  - Markers freeze when a connection is removed. A read that changes nothing gets no
    reply, so it can't reveal a block or removal.
- **Chat list:** `GET /chats`, most recent first, with last message and unread count
  (stops at 100, shown as "99+"). Includes removed people with `connected: false` and
  0 unread. Uses `LATERAL` joins to get each chat's last message from the index.
- **Message limits:** 60 sends/min and 120 read updates/min per user, across all devices.
  Counting lives in `internal/ratelimit`, shared by the HTTP middleware and the socket.
- **Bug found and fixed:** the original limiter ran `INCR` and `EXPIRE` separately. A
  crash between them would leave a counter that never reset, locking that person out.
  Both now run in one Redis transaction, with `EXPIRE NX`.
- **Product decisions:** read receipts are visible and live, with no off switch. Removed
  people stay in the chat list.
- Test client gained `/read`, `/chats`, `/history` and `/history <cursor>`.

### 12. Cleanup Worker, Structured Logs, Visibility & Graceful Shutdown
- **24-hour location rule** (migration `000007`): new `users.location_updated_at`. `/nearby`
  ignores anyone whose last `PUT /location` is over 24 hours old. A CHECK constraint keeps
  `location` and its time both set or both empty, so no location can escape expiry.
- **Cleanup worker** (`internal/worker`): a goroutine that runs at startup and every
  10 minutes. Deletes expired refresh tokens and **erases** locations over 24 hours old.
  The query enforces the cutoff exactly; the worker only removes the data.
- **Structured JSON logs** (`slog`): one line per request with request ID, method, route
  pattern, status, duration and user ID. The ID is also returned as `X-Request-ID`.
  IP addresses are logged for `/auth/*` only. Successful `/health` calls are not logged.
- **Real causes for every 500:** `serverError(c, message, err)` sends the client a safe
  message and puts the real error on the request's log line.
- **Privacy leaks found and fixed:** Gin's default logger printed `/nearby?lat=..&lng=..`
  (exact positions), and GORM's printed failed queries with emails and refresh tokens
  filled in. Both are replaced. A test checks that coordinates never reach the logs.
- **Bug found and fixed:** login, refresh, register and profile lookups treated *any*
  database error as "invalid credentials", "invalid refresh token", "already registered"
  or "not found". An outage now returns 500. Logout reports a failed delete.
- **Visibility:** `GET/PUT /visibility`. Hidden people don't appear in `/nearby` and can't
  use it (403), so nobody can watch unseen. Connections, chats and profile links still work.
  Checked before the cache, so it applies to the hidden person at once; others may see
  them for up to 30 s.
- **Graceful shutdown** on Ctrl+C or SIGTERM: finish running requests, close chat sockets
  with code `1001`, stop the worker, all within 10 seconds.
- **Testing note:** seeded locations also expire, so re-run `scripts/seed.sql` before testing
  `/nearby` on a later day.

### 13. Docker, HTTPS & Cloud Deployment
- **Checked settings** (`internal/config`): `.env` is now optional, since containers get their
  settings from the environment. All missing settings are reported at once. New optional
  settings: `PORT`, `TRUSTED_PROXIES`, `DB_SSLMODE`.
- **Security hole closed:** nothing checked `JWT_SECRET`, so an empty one would have let anyone
  sign a token for any user. The server now refuses to start with fewer than 32 characters.
- **Login limits:** the shared 10/min per IP on `/auth/*` could lock out a whole campus on one
  address. Login is now 10/min per **email + IP** (hashed, so no emails in Redis) plus 100/min
  per IP. Limiting by email alone would let a stranger lock someone out. Trade-off: an
  attacker with many IPs gets more guesses at one account.
- **Docker Compose**, four containers: Caddy, the app, Postgres 17 + PostGIS, Redis. Only Caddy
  is reachable from outside.
  - The app image is built in two stages: compile with Go, then copy the binary into a small
    Alpine image that runs as a non-root user.
  - The PostGIS image is our own, so one file works on both ARM and Intel.
  - The database health check uses TCP, because first-time setup answers on the local socket
    before Postgres is really ready.
  - The app gets 15 s to stop. Docker's default of 10 s equals our own shutdown limit and
    could kill it mid-shutdown.
- **Caddy** gets and renews the HTTPS certificate and redirects HTTP to HTTPS. Request details
  are removed from its logs, because it logs failed requests with the full URL and
  `/nearby` has coordinates in its URL.
- **Real client IPs:** the app believes `X-Forwarded-For` only from the Compose network
  (`172.30.0.0/24`), and Caddy overwrites any value a client sends.
- **Hosting:** AWS Lightsail, 2 GB RAM, Ubuntu 24.04, static IP, 2 GB swap, free DuckDNS name.
  Region is Sydney, because AWS assigns it to new Indian accounts.
- **Checked live:** HTTPS works, only ports 80 and 443 answer (plus 22 for SSH), a forged
  `X-Forwarded-For` is ignored, and the app comes back by itself after a reboot.
- **Run locally:** `docker compose up -d --build`, then `http://localhost:8080`. Docker has its
  own database, separate from Homebrew's.
- **Deploy a new version** (on the server): `cd ~/proximate && git pull && docker compose up -d --build`
- **Never on the server:** `scripts/seed.sql` (deletes every user and adds public passwords) or
  `docker compose down -v` (deletes the database).

### 14. Frontend, Cookie Login & Exact-Distance Leaks Closed
- **Frontend** (`internal/web/static`): log in, sign up, edit profile, the visibility switch,
  Nearby with a distance radar, and connect / cancel / accept / decline. Light and dark themes.
  - Plain HTML, CSS and one JavaScript file. No framework, no build step.
  - The files are embedded in the Go binary, so deploying is still one command, and the page
    and the API share one address (no CORS setup).
  - Strict Content-Security-Policy: no inline scripts or styles, nothing from other sites. User
    text is always added as text, never as HTML, so a name can't run code.
  - Files are sent with an ETag and `no-cache`, so a new version shows up on the next load.
- **Exact-distance leaks found and fixed.** The distance buckets could be bypassed in two ways:
  - The paging cursor was plain base64, so anyone could decode it and read a distance to the
    centimetre. It is now encrypted (AES-256-GCM) and only works for the search it came from.
  - Any radius was accepted, so trying 61 m and then 62 m gave a person's distance to the metre.
    Only 500 m, 1 km and 5 km are allowed now.
  - **Locations are rounded to a grid of about 110 m before saving.** Someone can still fake their
    own position and compare buckets, but the best they can find is a grid point.
- **Login cookie:** the refresh token moved from the JSON body to a cookie that JavaScript can't
  read (`HttpOnly`), is never sent from other sites (`SameSite=Strict`), and only goes to
  `/auth/*`. It is marked `Secure` when the request came over HTTPS. The access token is kept in
  memory only, so nothing in browser storage can be stolen.
  - "Remember me" ticked: 30 days. Not ticked: 1 day. Both count from login.
  - `/auth/*` refuses requests sent by other websites (403), using Go's built-in
    `http.CrossOriginProtection`.
- **`connection_status` in `/nearby`** replaces `is_connected`. It uses the same viewer rules as the connection state machine, so a declined request still looks pending to the sender.
- **Profile rules** live in a pure package (`internal/profile`) with table-driven tests: name
  (100 characters), headline (150) and company or college (150) are required; bio up to 500
  characters; up to 10 skills of 30 characters; LinkedIn only as an `https://` linkedin.com link.
- **Bugs found and fixed** (all pre-existing): a name over 100 characters returned a 500, an
  edit could blank the name, and a `javascript:` address could be saved as a LinkedIn link.
- **Product decisions:** location is read only when someone taps Nearby or "Look around". Coloured
  initials instead of photos. White base, with colours that mean distance.
- **iPhone note:** location needs two settings: Settings → Privacy & Security → Location
  Services → Safari Websites, and Safari's own setting for the site.
- **Testing locally:** the seeded users are in central Bangalore. In Chrome DevTools → Sensors, set
  the location to 12.9716, 77.5946.

### 15. Frontend: People, Chat, Blocking & Live Connection Events
- **Live connection events** over `/ws`: `{type:"connection", with, status}`. A person's devices are
  told only when *their own* view of the relationship changes, and never when someone blocks or
  unblocks them. The rule is a pure function, `connection.Notice`, with 12 table-driven tests.
  Comparing views keeps every privacy rule with no special cases: a silent decline leaves the
  sender's view at "pending", and a request inside the cooldown leaves the decliner's view at "none".
- `GET /profile/:id` now returns `connection_status` (same viewer rules as `/nearby`), so a profile
  opens with one request.
- **People tab:** requests to you (Accept / Decline), connections (Message), requests you sent
  (Cancel). Empty sections are hidden. The tab's badge counts incoming requests and updates live.
- **Profile sheet:** tapping anyone (a Nearby card, a People row, a chat's header) opens their full
  profile with the right buttons, plus *Remove connection* and *Block*. Both ask first in a dialog;
  Block says the chat is deleted for both people, forever. Slides up from the bottom on phones.
- **Blocked list** under You, with Unblock. The light/dark switch moved to You. Phones get a
  four-tab bottom bar: Nearby · Chats · People · You.
- **Chats tab:** chat list with last message, time and unread count; total unread also shows on the
  tab and in the page title, e.g. "(2) Proximate". Side by side on computers; full screen with a back
  arrow on phones. Day separators; older messages load when you scroll up.
- **Sending:** a message shows "Sending…" at once and "Sent" when the server confirms it. A failed send
  stays in the chat with "Tap to try again", and the retry reuses its `client_id`, so it can never
  arrive twice. If it can never be delivered (removed, or blocked → "user not found"), it says why.
- **Read receipts:** "Sent" or "Read" under your newest message only, if nothing came after it.
  Messages count as read only while the chat is on screen and the browser tab is visible.
- **Socket lifecycle:** opens at login with a freshly refreshed token. Reconnects at once after `4002`
  (token expired, every 15 minutes) and `4003` (too slow); waits 1 s, 2 s, 4 s … up to 30 s after
  anything else. Every `ready` catches up: the chat list, the request count and the open chat. Only
  new messages are merged into the open chat, so someone reading older messages isn't moved.
  Messages still "Sending…" are re-sent with the same `client_id`.
- **One place for every change:** `statusChanged` applies a connection change to every screen,
  whether it came from a button or the socket. A record of known statuses skips the echo of your own
  actions.
- Enter sends on computers (Shift+Enter for a new line); on phones Enter adds a line. Enter is ignored
  while a Hindi or Japanese keyboard is still building a word. A counter appears near the 2,000 limit,
  counting characters like the server does, not bytes.
- **By design:** a blocked person's open chat doesn't change until they send or refresh, so the block
  stays secret.
- **Known, not fixed:** a toast shown while the profile sheet is open sits behind its dimmed backdrop.
- **Testing:** two windows (normal + Incognito) give two logged-in users; the terminal client
  (`go run ./scripts/chat <me> <other>`) prints every live event it receives.

### 16. Google Sign-In & Privacy Page
- **OAuth 2.0 authorization code flow** with a `state` check and **PKCE**. Scopes are only
  `openid` and `email`. The flow cookie is one-use, `HttpOnly`, `SameSite=Lax` (a `Strict`
  cookie would not come back from Google's redirect), and lasts 10 minutes.
- The ID token comes straight from Google over HTTPS; issuer, audience, expiry and
  `email_verified` are checked.
- **Account rules** live in a pure package (`internal/google`) with table-driven tests: a known
  Google ID logs in; a new email creates an account; an existing password account is linked only
  for Gmail or Workspace addresses, removing the old password and its sessions; otherwise the
  person is told to use their password, or that the email belongs to another Google account.
- Migration `000008`: emails are stored in lowercase (CHECK constraint) and `users.google_sub`
  is unique.
- Google logins follow the "Keep me logged in for 30 days" box. Email and password login stays.
- With no Google settings, the button is not shown. A privacy page was added.

### 17. Documentation
- README with live link, screenshots, a Mermaid architecture diagram, design decisions and
  trade-offs, local setup and known limitations.

---

## API Reference

| Method | Path | Auth | Rate Limit | Notes |
|---|---|---|---|---|
| GET | `/` and its files | No | — | The frontend |
| GET | `/health` | No | — | Liveness check |
| POST | `/auth/register` | No | 30/min (IP) | `email`, `password`, `remember`. Returns access token and user; sets the login cookie |
| POST | `/auth/login` | No | 10/min (email + IP) and 100/min (IP) | Same as register |
| POST | `/auth/refresh` | Login cookie | 300/min (IP, shared with logout) | New access token |
| POST | `/auth/logout` | Login cookie | 300/min (IP, shared with refresh) | Ends the session and clears the cookie |
| GET | `/auth/providers` | No | — | Says whether Google sign-in is on |
| GET | `/auth/google` | No | 100/min (IP, shared with callback) | Redirects to Google |
| GET | `/auth/google/callback` | Flow cookie | 100/min (IP, shared with start) | Signs in and redirects to the app |
| PUT | `/location` | Yes | 30/min | Updates location, rounded to about 110 m |
| GET | `/nearby` | Yes | 30/min | `radius` is 500, 1000 (default) or 5000. Paginated, cached, bucketed; hides blocked and locations over 24 h old; 403 if you are hidden; `connection_status`; LinkedIn for connections only |
| GET | `/visibility` | Yes | — | `{visible}` |
| PUT | `/visibility` | Yes | — | `{visible: true/false}` |
| POST | `/profile` | Yes | — | Create-only, 409 if exists |
| PUT | `/profile` | Yes | — | Partial update |
| GET | `/profile/me` | Yes | — | Own profile |
| GET | `/profile/:id` | Yes | — | 404 if blocked either way; LinkedIn for connections only; `connection_status` |
| GET | `/connections?status=` | Yes | — | `connected` (default), `incoming`, `outgoing`, `blocked`; max 100 |
| GET | `/connections/:userId` | Yes | — | Viewer-relative status |
| POST | `/connections/:userId` | Yes | 20/min | Send request (auto-accepts if they already asked you) |
| POST | `/connections/:userId/accept` | Yes | — | Receiver only |
| POST | `/connections/:userId/decline` | Yes | — | Receiver only, silent |
| POST | `/connections/:userId/cancel` | Yes | — | Sender only |
| DELETE | `/connections/:userId` | Yes | — | Remove a connection |
| POST | `/connections/:userId/block` | Yes | — | Block; permanently deletes the chat |
| DELETE | `/connections/:userId/block` | Yes | — | Unblock (blocker only) |
| GET | `/chats` | Yes | — | Chat list with last message and unread count; max 100 |
| GET | `/chats/:userId/messages?cursor=` | Yes | — | History, 30 per page; 404 if they blocked you |
| GET | `/ws` | Token as first message | 60 sends/min, 120 reads/min | WebSocket chat, read receipts and live connection changes |

---

## Concept Coverage

- Geospatial systems · JWT auth · Redis caching · Rate limiting
- Normalized DB design · Cursor-based pagination · Privacy by design
- **Connection state machine** (plus optimistic locking and cache invalidation)
- **WebSocket real-time** (plus idempotent sends and row locking; live connection events and a reconnecting browser client)
- **Async background jobs** · **Observability basics**
- **Containerized cloud deployment** (plus HTTPS and trusted proxies)

---

## Delivery Milestones

| # | Work | Status |
|---|---|---|
| 1 | Connection state machine + blocking + LinkedIn gating | Done |
| 2 | WebSocket hub, authenticated socket, saving and sending 1:1 messages (connections only, text only) | Done |
| 3 | Chat history pagination, live read receipts, chat list with unread counts, message rate limit | Done |
| 4 | Cleanup worker, 24-hour location rule, structured logs, request IDs, visibility switch, graceful shutdown | Done |
| 5 | Docker Compose, checked settings, new login limits, AWS Lightsail, domain and HTTPS | Done |
| 6 | Frontend: login, sign-up, profile, Nearby; cookie login; exact-distance leaks closed | Done |
| 7 | Frontend: People, chat, blocking; live connection events | Done |
| 8 | Google OAuth | Done |
| 9 | README and architecture diagram | Done |

**Out of scope:** email verification, S3 photo uploads, Prometheus/Grafana, typing
indicators, online/offline presence, group chat, multi-server chat via Redis pub/sub
(the scaling path, not built).

**Hosting decision:** AWS Lightsail on the AWS free plan. $12/month,
about $72 of the $100 credit over six months. Lightsail over EC2 for its flat price on a
single server. Everything runs in Docker Compose, so it can move to another host.

**Deadline:** the AWS free plan ends around **18 June 2027**. AWS then closes the account and
the app goes offline. By 1 June, upgrade to the paid plan or move to another host.

**Not done yet:** there are no database backups. Add them before real users join.

**Known, not fixed:** login answers faster for an unknown email than for a wrong password
(no bcrypt check), so timing can reveal whether an email is registered.

---

## Key Engineering Principles

1. **Struct separation over field tags** when cached/internal data and API data diverge.
2. **Cache the full result set, paginate in application code** for live ordered lists.
3. **`INNER JOIN` as an implicit business rule** (must have a profile to be discoverable).
4. **Explicit GORM column tags** for every compound field name on any struct that scans
   hand-written SQL, including read-only DTOs like `NearbyUser`.
5. **No hot-reload in Go** — restart after every change.
6. **Fail-open on Redis downtime** (stricter production choice: fail closed on auth limits).
7. **Privacy decisions at the response boundary only** (distance buckets, LinkedIn gating). One
   exception: locations are rounded before they are saved.
8. **Keep business rules pure** (no DB/HTTP) so they can be unit-tested in isolation.
9. **Optimistic locking with a version column** for state transitions that can race.
10. **Uniform 404s for blocked and non-existent users**, so privacy features can't be probed.
11. **`SCAN`, never `KEYS`,** for pattern-based Redis deletes.
12. **Save first, then deliver.** Never tell a client something happened before it is stored.
13. **Optimistic locking when a clash should fail; row locks when a clash should wait.**
14. **One slow client must never hold up the others.**
15. **Pick the simplest cursor the ordering allows.** A unique, increasing ID needs no tiebreak.
16. **Put "only move forward" rules inside the `UPDATE` itself,** not in a read followed by a write.
17. **Redis commands that must both happen go in one transaction.**
18. **Enforce time rules in the query; use the worker only to remove data.** A late worker must never change behaviour.
19. **Logs are a place data leaks.** Log route patterns, never URLs, and never query values.
20. **Only "not found" means not found.** Any other database error is a 500, logged with its cause.
21. **Refuse to start with unsafe settings.** A missing secret should stop the server, not weaken it quietly.
22. **Trust forwarded IPs only from your own proxy.** Trust everyone and limits can be dodged; trust no one and all users share one.
23. **Expose one container.** Everything else stays on the private network.
24. **Encoded is not encrypted.** Anything sent to the client can be read by the client.
25. **Hiding a value also means limiting the questions.** Free inputs let people work out what the answer hides.
26. **Store only the precision you need.** A rounded location can't leak an exact one.
27. **Keep long-lived tokens where JavaScript can't reach them.**
28. **Tell people about a change only when their own view of it changes.** Comparing views keeps every privacy rule without special cases.
29. **After a reconnect, merge; don't reload.** Reconnects are routine (every 15 minutes), so they must be invisible.
30. **One place applies every change.** Buttons and live events go through the same function, so screens can't disagree.
