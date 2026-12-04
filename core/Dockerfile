# Build context is the repo root (see docker-compose.yml): the service needs pkg/.
FROM golang:1.27.4 AS build
WORKDIR /src/core
COPY pkg/go.mod pkg/go.sum /src/pkg/
COPY core/go.mod core/go.sum ./
RUN go mod download
COPY pkg/ /src/pkg/
COPY core/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
EXPOSE 8081
ENTRYPOINT ["/api"]
