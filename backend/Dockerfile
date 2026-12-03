# Lyceum Connect API — production image.
# Build:  docker build -t lyceum-api ./backend
# Run:    docker run --env-file backend/.env.production -p 8091:8090 lyceum-api
# Migrate (when a release adds db/migrations): docker run --rm --env-file … lyceum-api /app/migrate
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

# Static binary on a minimal base: CA certificates included, no shell, runs as
# a non-root user. Time-zone data is compiled in (REF_TIMEZONE).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /out/migrate /app/
ENV PORT=8090
EXPOSE 8090
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
