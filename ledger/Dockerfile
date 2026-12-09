FROM golang:1.27-alpine AS goose-builder
RUN CGO_ENABLED=0 go install -tags='no_clickhouse no_mssql no_mysql no_sqlite3 no_libsql no_vertica no_ydb' github.com/pressly/goose/v3/cmd/goose@v3.29.0

FROM alpine:3.23 AS migrate
COPY --from=goose-builder /go/bin/goose /usr/local/bin/goose
COPY migrations /migrations
ENTRYPOINT ["goose", "-dir", "/migrations"]
CMD ["up"]

FROM golang:1.27-alpine AS builder
WORKDIR /src/ledger
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/ledger ./cmd/ledger

FROM alpine:3.23 AS runner
WORKDIR /app
COPY --from=builder /out/ledger ./ledger
EXPOSE 50051
CMD ["./ledger"]
