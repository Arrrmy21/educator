# Gateway

Nginx API gateway (`nginx.conf`, mounted into the `gateway` container, published on host port 8080).

- Routes `/api/v1/*` to the services, stripping the `/api/v1` prefix (e.g. `/api/v1/health` → `core:8081/health`).
- Rate limits `/api/v1/auth/*` per client IP (5 r/s, burst 10, 429 when exceeded).
- Adds dev CORS headers (any origin) and answers `OPTIONS` preflight with 204.
- Clears `X-User-ID`, `X-User-Role` and `X-Enrollment-Verified` from client requests; only the gateway may set them.

Planned: JWT validation via `auth_request` (task 006), enrollment checks (task 014), media response caching (task 021).
