FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download
COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o server ./cmd

# A separate image target runs database migrations before the API container.
FROM golang:1.26-alpine AS migrator
RUN go install github.com/pressly/goose/v3/cmd/goose@v3.28.0
WORKDIR /app
COPY migrations ./migrations
ENTRYPOINT ["goose", "-dir", "/app/migrations"]

FROM alpine:3.21 AS runtime

WORKDIR /app

COPY --from=builder /app/server .

RUN apk add --no-cache ca-certificates

EXPOSE 5050

CMD ["./server"]
