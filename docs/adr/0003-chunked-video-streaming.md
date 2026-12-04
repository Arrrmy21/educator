# ADR-0003: HLS Video Streaming with Caching

**Status**: Accepted
**Date**: 2026-12-04

## Context

The platform serves video lessons. Videos are the heaviest resource — they dominate bandwidth, latency, and storage costs. The system must handle many concurrent viewers efficiently.

## Options Considered

### Option A: Direct proxy from MinIO
- Pros: simplest implementation
- Cons: every request hits MinIO, no caching, MinIO becomes the bottleneck

### Option B: Chunked streaming with multi-layer caching
- Pros: supports HTTP range requests, chunks are independently cacheable, Redis/Nginx can cache hot chunks, CDN-ready
- Cons: more complex — need chunking on upload, range request handling, cache invalidation

### Option C: External video platform (YouTube/Vimeo embed)
- Pros: zero streaming infrastructure
- Cons: no control over delivery, no caching/CDN learning, external dependency

## Decision

Option B — HLS streaming with multi-layer caching:

1. **Upload**: Media Service receives the video file, transcodes it into HLS format (`.m3u8` playlist + `.ts` segments) using ffmpeg, stores segments in MinIO.
2. **Streaming**: Client requests the HLS playlist, then fetches segments on demand. Native browser support via `<video>` + hls.js.
3. **Caching layers**:
   - **Redis**: playlist and segment metadata
   - **Nginx (gateway-level)**: reverse proxy cache for segment responses (segments are immutable)
   - **Future CDN**: HLS segments are static files, ideal for CDN caching

## Consequences

- Upload is async: client uploads the file, Kafka event triggers transcoding, `media.processed` event fires when complete
- HLS segment duration is a tunable parameter (start with 6s segments, benchmark later)
- Cache-Control headers on segment responses enable every layer to cache independently (segments are immutable once created)
- HLS chosen over raw byte-range chunks: native browser support, adaptive bitrate ready, CDN-friendly, industry standard
- Adds ffmpeg as an infrastructure dependency (runs inside the Media Service container)
