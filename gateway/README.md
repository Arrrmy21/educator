# Gateway

Nginx API gateway and web server, published on host port 8080. `Dockerfile` builds `web/` with Node and copies the result plus `nginx.conf` into an Nginx image; the build context is the repo root, and `Dockerfile.dockerignore` limits it to `web/`, `nginx.conf` and `loadtest-key.sh`.

- Routes `/api/v1/*` to the services, stripping the `/api/v1` prefix (e.g. `/api/v1/health` → `core:8081/health`).
- Caches positive access-check answers (token valid; allowed to see this video or image) in `auth_cache`, a tmpfs in compose because the keys contain tokens, for the time Core sends in `X-Accel-Expires` (at most 60 s, never past the token's expiry). Denials are not cached. Gzips JSON responses except `/api/v1/auth/*`.
- Rate limits `/api/v1/auth/*` per client IP (5 r/s, burst 10, 429 when exceeded). For load tests only, `LOADTEST_KEY` (32–100 characters of `A-Za-z0-9_-`) lets requests with that exact `X-Loadtest-Key` skip the limit; `loadtest-key.sh` (in `/docker-entrypoint.d/`) writes `/etc/nginx/loadtest-key.conf` at startup, refuses an invalid key, and exempts nothing when the variable is empty. The header is not forwarded to services. Never set it in production.
- Serves the web UI at `/`: unknown paths get `index.html` (client-side routes), `/assets/*` is cached for a year (`immutable`), everything else is `no-cache` and carries a strict Content-Security-Policy. Unknown `/api/*` paths get a JSON 404.
- Adds dev CORS headers (any origin) on API responses and answers `OPTIONS` preflight with 204.
- Clears `X-User-ID`, `X-User-Role` and `X-Enrollment-Verified` from client requests; only the gateway may set them.
- Protected routes (currently `/api/v1/users/*`) are checked with `auth_request` against Core's `/auth/validate`; on success the token's identity is forwarded as `X-User-ID` / `X-User-Role`, otherwise the gateway answers 401 JSON itself. Public: `/api/v1/health`, `/api/v1/ready`, `/api/v1/auth/*` (except `validate`, which is internal).
- Routes `/api/v1/content/*` to the Content Service. Only `/api/v1/content/health` and `/api/v1/content/ready` are public; every other Content route requires a valid token.

Planned: enrollment checks (task 014), media response caching (task 021).
