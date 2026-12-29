# Built from go/ as the context. Replaces the Node image at the switch: docs/go-switch-runbook.md
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-w -s" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-w -s" -o /out/migrate ./cmd/migrate \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-w -s" -o /out/archive-job ./cmd/archive-job

# The process stays in UTC like the Node image; Thai time is handled in code.
FROM --platform=linux/amd64 alpine:3.23
RUN apk add --no-cache ca-certificates tzdata curl && adduser -D -u 10001 app
COPY --from=builder /out/server /out/migrate /out/archive-job /usr/local/bin/
USER app
ENV NODE_ENV=production
EXPOSE 3000
CMD ["server"]
