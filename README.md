# CashCraft — Personal Expense Analytics

CashCraft records personal expenses, enforces category budgets and reports spending over a date range. Google Sheets and other clients call the HTTP Gateway. Gateway calls Auth for registration and login, checks the JWT on each business request and calls Ledger over gRPC. Ledger owns the business rules, PostgreSQL repositories and Redis cache.

## Start locally

Install Docker Compose and GNU Make. On a fresh checkout, copy the example and generate a signing key once. Keep the same key across restarts.

```sh
cp .env.example .env
sed -i "s/^JWT_SECRET=$/JWT_SECRET=$(openssl rand -hex 32)/" .env
make compose-up
curl http://localhost:8080/ping
curl http://localhost:8080/ready
```

Compose starts PostgreSQL and Redis, applies Goose migrations, starts Ledger and Auth, and waits for Gateway. Use `make logs` to follow the services and `make compose-down` to stop them. PostgreSQL keeps its named volume. `make migrate-up` also applies migrations independently. `make migrate-down` rolls back one migration. Rolling back the accounts migration removes account data and requires category names to be unique across users again.

When upgrading existing homework data, old transactions and budgets retain a NULL owner. Assign these rows to the correct account in PostgreSQL after registration if you need them in the API.

## Register and log in

The examples use Bash, curl and Python 3. Replace the sample credentials when deploying. Registration returns 201. Login returns an expiring access token. A missing, invalid or expired token on any `/api/` route returns 401.

```sh
base=http://localhost:8080
credentials='{"username":"student","password":"example-password"}'
curl -sS "$base/auth/register" -H 'Content-Type: application/json' -d "$credentials"
token=$(curl -fsS "$base/auth/login" -H 'Content-Type: application/json' -d "$credentials" |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])')
auth="Authorization: Bearer $token"
```

## Expenses, budgets and reports

```sh
api="$base/api"
curl -sS "$api/budgets" -H "$auth" -H 'Content-Type: application/json' \
  -d '{"Category":"food","Limit":100,"Period":"monthly"}'
curl -sS "$api/budgets" -H "$auth"
curl -sS "$api/transactions" -H "$auth" -H 'Content-Type: application/json' \
  -d '{"Category":"food","Amount":25,"Description":"Lunch","Date":"2026-12-03"}'
curl -sS "$api/transactions" -H "$auth"
report="$api/reports/summary?from=2026-12-01&to=2026-12-31"
curl -sS "$report" -H "$auth"
```

With a fresh account the report is:

```json
{"totals":{"food":25},"total":25,"budget_percent":{"food":25}}
```

Dates are inclusive. The percentage is spending divided by the current category limit, multiplied by 100. For monthly or yearly budgets the denominator includes one full limit per calendar month or year touched by the range. An empty period sets one overall limit. Categories without a budget only appear in the spending totals. The budget check on each transaction uses the period containing the transaction date.

Budget and transaction creation return 201. Invalid input returns 400. Exceeding the budget returns 409 and the expense is not saved. Request deadlines return 504. Unexpected internal errors return 500. Errors use `{"error":"..."}`.

## CSV and bulk import

CSV uses UTF-8, comma separators and this header. Downloading and importing use the same format. Each import creates new transactions.

```sh
curl -fsS "$api/transactions/export.csv" -H "$auth" -o expenses.csv
cat > sample.csv <<'CSV'
amount,category,description,date
10.50,food,"Coffee, cake",2026-12-04
0,food,Invalid amount,2026-12-05
CSV
curl -sS "$api/transactions/import.csv" -H "$auth" -H 'Content-Type: text/csv' --data-binary @sample.csv
curl -sS "$api/transactions/bulk?workers=2" -H "$auth" -H 'Content-Type: application/json' \
  -d '[{"Category":"food","Amount":5,"Date":"2026-12-04"}]'
```

CSV import processes rows in file order. A bad header or broken quoting returns 400 before any inserts. Individual invalid rows appear in the 200 response, for example `{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"amount must be positive with at most two decimal places"}]}`. Indices start at zero after the header. The CSV limit is 2 MiB. JSON bulk uses the existing worker pool (1–32 workers, default 4) and returns the same summary.

## Verify the Redis cache

Call the same report twice within 30 seconds; Ledger logs a miss and then a hit for an uncached range. Budget lists have a 20-second TTL and a successful budget update deletes the cached list. Transactions, budgets, reports and cache keys are scoped to the signed-in user. A previously read report can take up to 30 seconds to reflect a write.

```sh
curl -sS "$report" -H "$auth"
curl -sS "$report" -H "$auth"
docker compose logs ledger | grep 'cache'
docker compose exec -T redis redis-cli --scan --pattern 'user:*:report:summary:*'
# Replace 1 with the account ID shown in the scanned key (default Redis configuration).
docker compose exec -T redis redis-cli TTL user:1:report:summary:2026-12-01:2026-12-31
```

## Google Sheets

Use a separate workbook per person. The API scopes data by account; editors of the same workbook can read the displayed cells.

1. Import [CashCraft.xlsx](sheets/CashCraft.xlsx) into Google Sheets for a sample budget and transaction, or start with a blank spreadsheet. Under **Extensions → Apps Script**, paste [Code.gs](sheets/Code.gs) into the bound project, save it and reload the spreadsheet.
2. Choose **CashCraft → Set up sheets**. This creates the Transactions, Budgets and Report tabs and their headers.
3. Choose **CashCraft → Connect to Gateway**, enter the public HTTPS origin and paste the access token obtained from that Gateway. Approve the Google permissions when prompted. The script keeps the URL and token in your user properties. Repeat after token expiration.
4. On **Budgets**, enter a category, limit and optional period on row 2. Select that row and choose **Save selected budget**. On **Transactions**, enter amount, category, description and date, then choose **Send selected transaction**. The saved ID appears in column E.
5. On **Report**, enter the start and end dates in A2 and B2. Choose **Refresh report** to fill spending, budget usage and the total starting at row 5.

The Apps Script runs on Google's servers, so its Gateway URL must be reachable over the internet. To publish on a host you control, point a DNS hostname to the host, allow inbound TCP 80/443, set `PUBLIC_HOST` in its `.env` and run:

```sh
docker compose -f docker-compose.yml -f docker-compose.https.yml up -d --build --wait
curl "https://your-host.example/ready"
```

The optional Caddy service obtains the TLS certificate and proxies requests to Gateway. Local Compose binds the HTTP port to loopback. Auth, Ledger, Redis and PostgreSQL use the internal network.

## Configuration and development

| Environment variable | Purpose |
| --- | --- |
| `JWT_SECRET`, `JWT_TTL` | Shared signing key (at least 32 bytes), token lifetime (default 1h) |
| `HTTP_PORT`, `REQUEST_TIMEOUT` | Gateway port (8080) and request deadline (2s) |
| `LEDGER_ADDR`, `GRPC_PORT` | Ledger address in Compose (ledger:50051) and listen port (50051) |
| `AUTH_ADDR`, `AUTH_PORT` | Auth address in Compose (auth:50052) and listen port (50052) |
| `DATABASE_URL` | PostgreSQL DSN for Ledger, Auth and Goose |
| `DB_USER`, `DB_PASS`, `DB_NAME`, `POSTGRES_PORT` | Database initialization and host port (15434); keep credentials in sync with the DSN |
| `REDIS_ADDR`, `REDIS_PORT`, `REDIS_DB`, `REDIS_PASSWORD` | Redis address (redis:6379 in Compose, localhost:6379 standalone), host port (16381), database (0), optional password |
| `STARTUP_TIMEOUT`, `SHUTDOWN_TIMEOUT` | Gateway/Ledger startup and drain time (5s) |
| `COMPOSE_SUBNET`, `PUBLIC_HOST` | Compose network and optional public DNS hostname |

Ledger keeps domain models and validation in `internal/domain`, SQL in `internal/repository/pg`, business rules in `internal/service` and Redis calls in `internal/cache`. The gRPC adapters are generated from [Ledger](proto/ledger/v1/ledger.proto) and [Auth](proto/auth/v1/auth.proto).

With Go 1.27 or later, use `make build`, `make test` and `make cover`. Open the combined coverage report with `go tool cover -html=cover.out`. To regenerate the protobuf code, install protoc and its Go plugins (protoc-gen-go v1.36.12 and protoc-gen-go-grpc v1.6.2) and run `make proto`.

To run the Ledger integration suite, use a **dedicated** migrated database ending in `_test` and a separate Redis database. The suite clears expense and budget tables. Set `TEST_DATABASE_URL`, `REDIS_ADDR` and `REDIS_DB`, then run:

```sh
go -C ledger test -race -tags=integration ./...
go -C gateway test -race ./...
go -C auth test -race ./...
```
