# ADR-0004: Web Frontend — React SPA Served by the Gateway

**Status**: Accepted, amended by [ADR-0006](0006-admin-web-pages.md) (admin pages in the same SPA)
**Date**: 2026-12-04

## Context

Requirements name the web browser as the only client, and the student flow needs real UI: course catalog, lesson pages, a progress bar, and HLS video playback. Neither the architecture nor the plan had a frontend. Admins keep working through the API (requirements: "Admin authenticates via API"), so the UI is student-facing.

The UI also decides how the browser stores auth tokens, which shapes the refresh-token API (task 005).

## Options Considered

### Frontend stack

#### Option A: React + TypeScript + Vite SPA
- Pros: mature ecosystem (routing, data fetching, hls.js integration), typed API client, fast dev server with an API proxy, builds to static files
- Cons: Node toolchain in the repo, client-side state and token handling to get right

#### Option B: Server-rendered HTML + htmx
- Pros: almost no JS tooling, no client state
- Cons: needs a rendering service (no service owns HTML today), awkward for the video player and silent token refresh

### Token storage

#### Option 1: Access token in memory, refresh token in an httpOnly cookie
- Pros: JS (and therefore an XSS payload) cannot read the long-lived refresh token; the short access token disappears on tab close
- Cons: refresh API must set and read a cookie; a page reload needs one `/auth/refresh` call to restore the session

#### Option 2: Both tokens in localStorage
- Pros: simplest; JSON-only API
- Cons: any XSS steals a 7-day refresh token

## Decision

**Option A + Option 1.**

- **Code**: `web/` — React + TypeScript + Vite, hls.js for video. A plain Node toolchain (`npm`), no monorepo tooling.
- **Serving**: the gateway image is built in two stages: Node builds `web/` into static files, then the Nginx stage copies them in with `gateway/nginx.conf`. Nginx serves the SPA at `/` (unknown paths fall back to `index.html`) and keeps proxying `/api/v1/*`. The UI and the API share one origin, so production needs no CORS.
- **Caching**: hashed assets (`/assets/*`) get `Cache-Control: public, max-age=31536000, immutable`; `index.html` gets `no-cache`.
- **Local development**: `npm run dev` (Vite) proxies `/api` to the gateway on `localhost:8080`, so the browser still sees one origin.
- **Tokens**:
  - `POST /auth/login` returns the access token in the JSON body and sets the refresh token as a cookie: `HttpOnly; Secure; SameSite=Strict; Path=/api/v1/auth`. Browsers accept `Secure` cookies on `http://localhost`.
  - The SPA keeps the access token in memory only and sends it as `Authorization: Bearer`. hls.js adds it to playlist and segment requests via `xhrSetup`.
  - On page load, and when an access token expires, the SPA calls `POST /auth/refresh`. The cookie is sent automatically; the response carries a new access token and rotates the cookie.
  - `POST /auth/logout` revokes the refresh token in Redis and clears the cookie.
  - CSRF: `SameSite=Strict` stops cross-site requests from carrying the cookie, and a cross-site page could not read the refresh response anyway.

## Consequences

- Task 005 changes: the refresh token moves from the JSON body to the cookie, and a logout endpoint is added.
- The gateway stops being a stock `nginx` image with a mounted config; it gets its own Dockerfile (task 025). The catch-all `location / { return 404; }` becomes SPA serving.
- The dev CORS headers in the gateway are only needed for tools on other origins; they can be removed or restricted once the UI exists.
- CI (task 024) must also build and lint `web/` (`npm ci`, `npm run build`, `npm run lint`).
- UI tasks are added to the plan after the API they depend on: 025 after 006 (auth), 026 after 011 + 014 (catalog, enrollment, lesson content), 027 after 016 (progress), 028 after 020 (video).
