# Proximate

Proximity-based professional discovery: see which professionals are around you, connect, and chat, without anyone's exact location being shown.

**Live demo:** https://proximate-hetul.duckdns.org (a learning project on a single small server, so please don't rely on it for anything important)

| Nearby | Profile | Chat |
|---|---|---|
| ![Nearby](docs/screenshots/nearby.png) | ![Profile](docs/screenshots/profile.png) | ![Chat](docs/screenshots/chat.png) |

## Features

- Nearby search within 500 m, 1 km or 5 km, shown as distance ranges
- Connection requests, silent decline, a cooldown before re-requesting, and blocking
- Real-time 1:1 text chat with history, unread counts and read receipts
- Email and password or Google sign-in
- A visibility switch: while hidden, you can't browse others either

**Stack:** Go, Gin, GORM, PostgreSQL 17 + PostGIS, Redis, WebSockets, plain HTML/CSS/JavaScript, Docker Compose, Caddy, AWS Lightsail

## Architecture

```mermaid
flowchart LR
    B[Browser] -->|HTTPS and WebSocket| C[Caddy]
    subgraph S[AWS Lightsail: Docker Compose]
        C --> A[Go app<br/>frontend, REST API,<br/>chat hub, cleanup worker]
        A --> P[(PostgreSQL<br/>+ PostGIS)]
        A --> R[(Redis<br/>cache and rate limits)]
    end
    B <-->|sign-in redirect| G[Google]
    A -->|code exchange| G
```

Only Caddy is reachable from the internet (SSH aside). The frontend is embedded in the Go binary, and database migrations run at startup.

## Design decisions

### Location privacy
- Locations are rounded to a grid of about 110 m **before** they are saved.
- The API returns distance ranges, never numbers or coordinates.
- Only three search radii are accepted. A free radius would let someone narrow down a distance by trial and error.
- Pagination cursors are encrypted, because a base64 cursor exposed exact distances.
- Locations expire after 24 hours and are then erased.

*Trade-off:* results are less precise. Someone faking their own position can still compare ranges, but can at best find a grid point.

### Nearby search
- A GiST-indexed `GEOGRAPHY` column queried with `ST_DWithin`.
- The full result list is cached in Redis for 30 seconds and paginated in Go, so pages come from one snapshot.
- The cursor is `(distance, user_id)`; the ID breaks ties.

*Trade-off:* results can be up to 30 seconds old, and caching the full list costs more memory in dense areas.

### Connections
- One row per pair of users, so A→B and B→A can't disagree.
- The state machine is pure Go with no database or HTTP code, so it is unit tested on its own.
- Optimistic locking: if two changes race, one gets a 409.
- Blocked users get the same 404 as users who don't exist.

### Chat
- Messages are saved before they are delivered.
- A client-generated ID makes retries safe from duplicates.
- A slow device is disconnected rather than allowed to delay others.

*Limitation:* the chat hub lives in one process's memory. Running several servers would need something like Redis pub/sub.

### Authentication
- 15-minute JWT access tokens kept in memory.
- Revocable refresh tokens in an `HttpOnly`, `SameSite=Strict` cookie.
- Google sign-in uses the authorization code flow with PKCE. An existing password account is linked only when Google controls the mailbox (Gmail or Workspace).

### Failure behaviour
- If Redis goes down while the app is running, caching and rate limiting fail open. This favours availability; failing closed on login would be stricter.
- Logs record route patterns, not URLs, so coordinates don't end up in them.

## Run it locally

You need Docker. Create `.env` in the project root:

```bash
POSTGRES_PASSWORD=choose-a-password
JWT_SECRET=paste-at-least-32-random-characters   # openssl rand -hex 32
SITE_ADDRESS=:80
HTTP_PORT=8080
```

Then:

```bash
docker compose up -d --build
```

Open http://localhost:8080. Google sign-in stays off unless `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` and `PUBLIC_URL` are set.

## Tests

```bash
go test ./...
```

## Known limitations

- No database backups
- Single server only (see Chat)
- No email verification
- Login response time can reveal whether an email is registered

A full feature and API reference is in [PROXIMATE_FEATURES.md](PROXIMATE_FEATURES.md).