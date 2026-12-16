PROTO := ledger/v1/ledger.proto
GO ?= go

.PHONY: demo build cover test proto migrate-up migrate-down compose-up compose-down logs

build:
	$(GO) -C auth build -o ../bin/auth .
	$(GO) -C ledger build -o ../bin/ledger ./cmd/ledger
	$(GO) -C gateway build -o ../bin/gateway .

demo:
	@python3 scripts/demo.py

test:
	$(GO) -C auth test ./...
	$(GO) -C ledger test ./...
	$(GO) -C gateway test ./...

cover:
	$(GO) -C auth test -coverprofile=cover.out ./...
	$(GO) -C ledger test -coverprofile=cover.out ./...
	$(GO) -C gateway test -coverprofile=cover.out ./...
	{ head -1 auth/cover.out; for module in auth ledger gateway; do sed '1d;s|^|./|' $$module/cover.out; done; } > cover.out

proto:
	protoc -I proto --go_out=auth --go_opt=paths=source_relative --go-grpc_out=auth --go-grpc_opt=paths=source_relative proto/auth/v1/auth.proto
	protoc -I proto --go_out=gateway --go_opt=paths=source_relative --go_opt=Mauth/v1/auth.proto=gateway/auth/v1 --go-grpc_out=gateway --go-grpc_opt=paths=source_relative --go-grpc_opt=Mauth/v1/auth.proto=gateway/auth/v1 proto/auth/v1/auth.proto
	protoc -I proto --go_out=ledger --go_opt=paths=source_relative --go-grpc_out=ledger --go-grpc_opt=paths=source_relative $(PROTO)
	protoc -I proto --go_out=gateway --go_opt=paths=source_relative --go_opt=M$(PROTO)=gateway/ledger/v1 --go-grpc_out=gateway --go-grpc_opt=paths=source_relative --go-grpc_opt=M$(PROTO)=gateway/ledger/v1 $(PROTO)

migrate-up migrate-down:
	docker compose up -d --wait db
	docker compose run --build --rm migrate $(patsubst migrate-%,%,$@)

compose-up:
	docker compose up -d redis || echo "Redis unavailable. Starting with PostgreSQL only."
	docker compose up -d --build --wait gateway

compose-down:
	docker compose down

logs:
	docker compose logs -f gateway ledger auth db
