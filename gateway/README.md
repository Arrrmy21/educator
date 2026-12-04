# Gateway

Nginx API gateway: routes `/api/v1/*` to the services, validates JWTs via `auth_request` to Core, checks enrollment via Content, applies rate limiting and CORS, and caches media responses.

The configuration is added in task 002 (walking skeleton).
