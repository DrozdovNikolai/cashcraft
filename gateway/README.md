# Gateway

Gateway accepts registration and login requests for Auth and checks a JWT on each business endpoint. It connects to Ledger at `LEDGER_ADDR`. The
handlers convert HTTP DTOs to protobuf messages and forward the request context.
The HTTP response keeps the original JSON field names. `/ping` checks Gateway;
`/ready` checks Auth, Ledger and its dependencies over gRPC.

See the [project guide](../README.md) for startup, configuration and cURL
examples. Run `go test ./...` here to test the handlers.
