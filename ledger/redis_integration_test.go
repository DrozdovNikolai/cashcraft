//go:build integration

package ledger

import (
	"bytes"
	"context"
	"ledger/internal/cache"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// CLIENT PAUSE affects every database on a Redis server. Use a disposable
// container, never the Redis instance configured by the developer.
func TestRedisFailures(t *testing.T) {
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), "docker", args...).Output()
		if err != nil {
			t.Fatalf("docker %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	id := docker("run", "-d", "--rm", "-p", "127.0.0.1::6379", "redis:7-alpine")
	t.Cleanup(func() {
		if id != "" {
			exec.Command("docker", "stop", "-t", "1", id).Run()
		}
	})
	t.Setenv("REDIS_ADDR", docker("port", id, "6379/tcp"))
	t.Setenv("REDIS_DB", "0")
	t.Setenv("REDIS_PASSWORD", "")
	t.Setenv("REDIS_TIMEOUT", "100ms")

	svc, ctx := setup(t)
	restart := func() {
		t.Helper()
		startup, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		restarted, ready, closeFn, err := New(startup)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(closeFn)
		if err := ready(startup); err != nil {
			t.Fatal(err)
		}
		svc = restarted
	}
	budget := Budget{Category: "food", Limit: 100}
	tx := Transaction{Category: "food", Amount: 25, Date: "2026-12-10"}
	if err := svc.SetBudget(ctx, budget); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddTransaction(ctx, tx); err != nil {
		t.Fatal(err)
	}
	check := func(total, percent float64, hit bool) {
		t.Helper()
		request, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		budgets, err := svc.ListBudgets(request)
		if err != nil || len(budgets) != 1 || budgets[0] != budget {
			t.Fatalf("budgets: %v, %v", budgets, err)
		}
		report, err := svc.GetReportSummary(request, "2026-12-01", "2026-12-31")
		if err != nil || request.Err() != nil || report.Total != total || report.BudgetPercent["food"] != percent || report.CacheHit != hit {
			t.Fatalf("report: %+v, %v, deadline: %v", report, err, request.Err())
		}
	}
	redis := func(args ...string) {
		t.Helper()
		if result := docker(append([]string{"exec", id, "redis-cli", "CLIENT"}, args...)...); result != "OK" {
			t.Fatalf("CLIENT %v: %s", args, result)
		}
	}

	check(25, 25, false)
	check(25, 25, true)
	redis("PAUSE", "5000", "ALL")
	check(25, 25, false)
	restart()
	budget.Limit = 200
	if err := svc.SetBudget(ctx, budget); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddTransaction(ctx, tx); err != nil {
		t.Fatal(err)
	}
	check(50, 25, false)
	redis("UNPAUSE")
	check(50, 25, false)
	check(50, 25, true)

	// A failed SET must not discard the result already read from PostgreSQL.
	redis("PAUSE", "5000", "WRITE")
	budget.Limit = 100
	if err := svc.SetBudget(ctx, budget); err != nil {
		t.Fatal(err)
	}
	check(50, 50, false)
	redis("UNPAUSE")

	var metrics bytes.Buffer
	cache.WriteMetrics(&metrics)
	for _, name := range []string{"hits", "misses", "writes", "read_errors", "write_errors"} {
		for _, kind := range []string{"report", "budgets"} {
			key := "redis_cache_" + name + "_total{cache=\"" + kind + "\"} "
			if !strings.Contains(metrics.String(), key) || strings.Contains(metrics.String(), key+"0\n") {
				t.Fatalf("missing counter %s in %s", key, metrics.String())
			}
		}
	}

	docker("stop", "-t", "1", id)
	id = ""
	check(50, 50, false)
	restart()
	check(50, 50, false)
}
