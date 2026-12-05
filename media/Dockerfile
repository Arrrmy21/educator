# Build context is the repo root (see docker-compose.yml): the service needs pkg/.
FROM golang:1.27.4 AS build
WORKDIR /src/media
COPY pkg/go.mod pkg/go.sum /src/pkg/
COPY media/go.mod media/go.sum ./
RUN go mod download
COPY pkg/ /src/pkg/
COPY media/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
EXPOSE 8083
ENTRYPOINT ["/api"]
