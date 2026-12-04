# Gateway

Nginx API gateway (`nginx.conf`, mounted into the `gateway` container, published on host port 8080).

- Routes `/api/v1/*` to the services, stripping the `/api/v1` prefix (e.g. `/api/v1/health` → `core:8081/health`).
- Rate limits `/api/v1/auth/*` per client IP (5 r/s, burst 10, 429 when exceeded).
- Adds dev CORS headers (any origin) and answers `OPTIONS` preflight with 204.
- Clears `X-User-ID`, `X-User-Role` and `X-Enrollment-Verified` from client requests; only the gateway may set them.
- Protected routes (currently `/api/v1/users/*`) are checked with `auth_request` against Core's `/auth/validate`; on success the token's identity is forwarded as `X-User-ID` / `X-User-Role`, otherwise the gateway answers 401 JSON itself. Public: `/api/v1/health`, `/api/v1/ready`, `/api/v1/auth/*` (except `validate`, which is internal).

Planned: enrollment checks (task 014), serving the web UI (task 025), media response caching (task 021).
