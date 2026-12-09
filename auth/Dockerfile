FROM golang:1.27-alpine AS builder
WORKDIR /src/auth
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/auth .

FROM alpine:3.23 AS runner
WORKDIR /app
COPY --from=builder /out/auth ./auth
EXPOSE 50052
CMD ["./auth"]
