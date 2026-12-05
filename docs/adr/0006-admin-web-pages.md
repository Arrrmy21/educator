# ADR-0006: Admin Pages in the Web UI

**Status**: Accepted
**Date**: 2026-12-05
**Amends**: [ADR-0004](0004-web-frontend.md) ("the UI is student-facing")

## Context

ADR-0004 kept admins on the API: the requirements say "Admin authenticates via API", so the web UI was built for students only. Creating a course that way means hand-written HTTP requests for every course, lesson and file, which is now the slowest part of trying the platform end to end. The admin API exists (tasks 008, 009, 018), so admin pages are mostly UI work, but four gaps block them:

1. **No admin read API.** Content's read endpoints (`GET /courses`, `GET /courses/{id}`, `/content`) show only published courses and lessons, and lesson bodies only to enrolled users. An editor cannot list drafts or load a draft lesson's text.
2. **No way to say which lesson a file belongs to.** Task 019b planned "Content consumes `media.processed` (creates lesson_media link)", but nothing carries the lesson: Media knows nothing about lessons, and the upload request has no lesson field.
3. **Upload progress.** `fetch` reports no upload progress, and uploads can be up to 2 GB.
4. **Images need a token.** Lesson text embeds images as `![alt](/path)`, which the browser loads with a plain `<img>` request. The access token lives in page memory (ADR-0004), so `<img>` cannot send it, and `GET /media/{id}/thumbnail` (task 020) requires one.

## Options Considered

### Where the admin UI lives

#### Option A: Admin routes in the existing SPA
- Pros: one build, one login, same API client and token handling, same CSP and origin; admins can preview lessons with the student renderer
- Cons: student bundle grows unless admin code is split out

#### Option B: A separate admin app
- Pros: clean separation, students never download admin code
- Cons: a second build, second gateway location, duplicated auth and API client for a handful of pages

### Linking files to lessons

#### Option 1: Media carries the lesson ID
The upload takes a `lesson_id`, Media stores it and echoes it in `media.processed`, and Content creates the link when the event arrives (the 019b wording).
- Pros: one request from the browser
- Cons: Media stores another service's ID it cannot validate (a typo or deleted lesson surfaces only as a failed or dead-lettered event); one file can never be reused or moved; the link appears only after transcoding, so the editor cannot show "video being processed" on the lesson

#### Option 2: Content links explicitly
The browser uploads to Media (gets the media ID), then calls Content `POST /lessons/{id}/media` with that ID. Content owns `lesson_media` (as architecture.md already says) and learns each item's type and status from Media's events.
- Pros: Content validates the lesson and the admin's intent at once; Media stays lesson-agnostic; links can be reordered, removed or reused; the editor shows the item immediately with its status
- Cons: two requests; Content needs a small cache of media status fed by events

### Images in lesson text

#### Option i: Authenticated fetch, shown through blob URLs
The renderer fetches each media image with the access token and shows it via `URL.createObjectURL`; CSP gains `img-src blob:`.
- Pros: every media route keeps requiring a token; no new kind of URL
- Cons: images bypass lazy `<img>` loading and need code to revoke blob URLs; browser HTTP caching still works for `fetch`, but per page view the bytes go through JS

#### Option ii: Public, unguessable image URLs
`GET /media/{id}/image` needs no token; IDs are random enough (UUIDv7, 74 random bits) not to be guessed.
- Pros: plain `<img>`, CDN-friendly, no client code
- Cons: anyone holding a link can view the image, including people who were never enrolled, and links cannot be revoked; a second access model beside the gateway's token checks

## Decision

**Option A, Option 2, Option i.**

- **Routes**: admin pages live under `/admin` in the same SPA, loaded with `React.lazy`, so the student bundle does not include them. An admin-only route guard and a nav link shown only to admins use the role from `GET /users/me`, which the auth context exposes. This is convenience only: every admin endpoint already enforces the role server-side (`identity.RequireAdmin`).
- **Admin read API (Content)**: `GET /admin/courses` (all non-deleted courses, any status, cursor-paged) and `GET /admin/courses/{id}` (the course with all non-deleted lessons, including drafts and lesson bodies). Admin paths are separate from the student ones, so student visibility rules stay simple. Public routes: `/api/v1/content/admin/*`, admin-only.
- **Lesson media (Content)**: a `lesson_media` table (`lesson_id`, `media_id`, `sort_order`) and `POST /lessons/{id}/media` (`{"media_id"}`), `DELETE /lessons/{id}/media/{mediaId}`, and reordering. Content keeps `media_cache` (`media_id`, `type`, `status`) filled from Media's events; a link to an item with no event yet reads as `processing`. Lesson responses (admin and enrolled student) list their media with type and status.
- **Media events (Media)**: Media emits `media.processed` for every item once its status is final: images right after upload, videos after transcoding (`ready`) or on failure (`failed`). Payload: media ID, type, status. Key: media ID. Through the outbox (ADR-0005). Media never learns about lessons.
- **Upload from the browser**: `web/src/api/media.ts` uploads with `XMLHttpRequest` for progress and cancel, using the in-memory token from `client.ts`. On a 401 it refreshes once and sends the file again (a `File` can be re-read). The gateway checks the token only when the request starts, so a long upload outlives the 15-minute token. The page checks type and size before sending, but the server stays authoritative.
- **Images**: the lesson renderer loads media images (`/api/v1/media/{id}/...`) by authenticated fetch and shows them as blob URLs; other same-origin paths stay plain `<img>`. The gateway CSP becomes `img-src 'self' data: blob:`. The editor inserts `![alt](/api/v1/media/{id}/thumbnail)` for an attached image.

## Consequences

- Requirements and ADR-0004 change: admins also get UI (the API stays the source of truth and remains usable directly).
- Task 019b changes: Media emits `media.processed` for all items and owns no lesson link; `lesson_media` and the attach endpoints move to a new Content task. Task 028 shows lesson media from the lesson response.
- New tasks: Content admin read API; lesson media links; web admin course and lesson editor; web admin media upload; authenticated images in the lesson renderer (also needed by students once media appears in lessons).
- architecture.md gains the new Content endpoints, the `lesson_media` and `media_cache` tables in content_db, and the changed `media.processed` contract.
- The gateway needs no new locations: `/api/v1/content/admin/*` falls under the existing protected `/api/v1/content/` block, and uploads already stream (task 018). Only the CSP changes.
- Deleting a course or lesson does not delete its files; orphaned media items stay in MinIO until a cleanup task exists.
