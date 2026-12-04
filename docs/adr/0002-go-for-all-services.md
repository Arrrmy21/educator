# ADR-0002: Go for All Services

**Status**: Accepted
**Date**: 2026-12-04

## Context

Each service needs a language choice. The team (solo + AI) needs a consistent stack to move fast.

## Options Considered

### Option A: Go for all services
- Pros: single toolchain, low memory footprint per service, strong concurrency primitives, fast compilation, good fit for I/O-heavy network services
- Cons: less ecosystem for ORM-heavy patterns, verbose error handling

### Option B: Mix Go and Java
- Pros: use each language's strengths (Java for complex domain logic, Go for I/O-bound services)
- Cons: two toolchains, two build pipelines, context-switching overhead for a solo developer

## Decision

Go for all services. Single language, single toolchain, single CI pipeline.

## Consequences

- All services share the same build, test, and lint commands
- Dependency management is unified (Go modules)
- Can revisit if a specific service needs JVM ecosystem capabilities
