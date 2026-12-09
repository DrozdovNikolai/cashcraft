# Ledger

The gRPC entry point is in `cmd/ledger`. It opens PostgreSQL and Redis, creates
the existing service and registers it on `GRPC_PORT` (default 50051). The gRPC
adapter maps domain errors to status codes. The standard gRPC health check
checks both connections. During shutdown Ledger drains active RPCs before
closing the connections.

Run the migrations and start the services using the [project guide](../README.md).
The [protobuf contract](../proto/ledger/v1/ledger.proto) describes the
business operations. Run `go test ./...` here to test Ledger.
