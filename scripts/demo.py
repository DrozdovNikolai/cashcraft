"""Run the CashCraft demo against the local Gateway. Uses only Python's standard library."""
import csv
import json
import os
import secrets
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen


port = os.getenv("HTTP_PORT")
if not port and Path(".env").exists():
    for line in Path(".env").read_text().splitlines():
        if line.startswith("HTTP_PORT="):
            port = line.split("=", 1)[1].strip()
base = f"http://127.0.0.1:{int(port or 8080)}"
token = ""


def request(path, data=None, expected=200, cache=None):
    req = Request(base + path)
    if token:
        req.add_header("Authorization", "Bearer " + token)
    if isinstance(data, str):
        req.add_header("Content-Type", "text/csv")
        req.data = data.encode()
    elif data is not None:
        req.add_header("Content-Type", "application/json")
        req.data = json.dumps(data).encode()
    try:
        response = urlopen(req, timeout=10)
    except HTTPError as error:
        response = error
    except URLError as error:
        raise SystemExit(f"Проверьте запуск Gateway по адресу {base}. {error.reason}")

    with response:
        body = response.read().decode()
        status = response.headers.get("X-Cache")
        print(req.get_method(), path, response.code, "X-Cache " + status if status else "")
        if response.code != expected:
            raise SystemExit(f"Ожидался HTTP {expected}, получен {response.code}")
        if cache and status != cache:
            raise SystemExit(f"Ожидался X-Cache {cache}, получен {status}")
        if response.headers.get_content_type() == "text/csv":
            return list(csv.DictReader(body.splitlines()))
        return json.loads(body)


def report(amount, cache):
    data = request("/api/reports/summary?from=2026-12-01&to=2026-12-31", cache=cache)
    print("  Расходы за декабрь", data["total"], "из 100")
    if data != {"totals": {"food": amount}, "total": amount, "budget_percent": {"food": amount}}:
        raise SystemExit(f"Неверная сводка за декабрь {data}")


request("/ping")
request("/ready")
request("/api/transactions", expected=401)
credentials = {"username": "demo_" + secrets.token_hex(6), "password": secrets.token_hex(16)}
request("/auth/register", credentials, 201)
token = request("/auth/login", credentials)["access_token"]

request("/api/budgets", {"Category": "food", "Period": "monthly", "Limit": 100}, 201)
request("/api/budgets")
tx = {"Category": "food", "Amount": 25, "Description": "Lunch", "Date": "2026-12-10"}
request("/api/transactions", tx, 201)
request("/api/transactions", dict(tx, Amount=0), 400)
request("/api/transactions", dict(tx, Amount=80), 409)
if len(request("/api/transactions")) != 1:
    raise SystemExit("Ожидалась одна сохранённая транзакция")
report(25, "MISS")
report(25, "HIT")

request("/api/transactions", dict(tx, Amount=10), 201)
report(35, "MISS")
report(35, "HIT")

sample = "amount,category,description,date\n5,food,Tea,2026-12-11\n0,food,Invalid,2026-12-12\n"
summary = request("/api/transactions/import.csv", sample)
if summary["accepted"] != 1 or summary["rejected"] != 1 or summary["errors"][0]["index"] != 1:
    raise SystemExit(f"Неожиданный результат импорта CSV {summary}")
report(40, "MISS")
batch = [dict(tx, Amount=10), dict(tx, Amount=0)]
summary = request("/api/transactions/bulk?workers=2", batch)
if summary["accepted"] != 1 or summary["rejected"] != 1 or summary["errors"][0]["index"] != 1:
    raise SystemExit(f"Неожиданный результат пакетной загрузки {summary}")
report(50, "MISS")
report(50, "HIT")
rows = request("/api/transactions/export.csv")
if len(rows) != 4 or sum(float(row["amount"]) for row in rows) != 50:
    raise SystemExit("Проверьте сумму и число строк в CSV")
print("Проверки пройдены. В CSV четыре расхода на сумму 50.")
