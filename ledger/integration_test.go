//go:build integration

package ledger

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"ledger/internal/cache"
	"ledger/internal/domain"
	"os"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T) (Service, context.Context) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set TEST_DATABASE_URL to a migrated database with a name ending in _test")
	}
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var name string
	if err := conn.QueryRowContext(t.Context(), "SELECT current_database()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(name, "_test") {
		t.Fatal("integration tests only clear databases with names ending in _test")
	}

	if _, err := conn.ExecContext(t.Context(), "TRUNCATE expenses, budgets RESTART IDENTITY"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", dsn)
	svc, _, closeFn, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	return svc, testUser(t, conn)
}

func TestBudgetListCache(t *testing.T) {
	svc, ctx := setup(t)
	c := cache.Open(ctx)
	t.Cleanup(func() { c.Close() })

	for i, limit := range []float64{100, 150} {
		version := int64(i + 1)
		budget := Budget{Category: "food", Limit: limit}
		if err := svc.SetBudget(ctx, budget); err != nil {
			t.Fatal(err)
		}
		if _, found, err := c.GetBudgets(ctx, version); err != nil || found {
			t.Fatalf("expected a cache miss after SetBudget: found=%v err=%v", found, err)
		}
		// A slow request for the previous version may still fill its own key.
		if err := c.SetBudgets(ctx, version-1, []Budget{{Category: "food", Limit: 1}}); err != nil {
			t.Fatal(err)
		}
		list, err := svc.ListBudgets(ctx)
		if err != nil || len(list) != 1 || list[0] != budget {
			t.Fatalf("unexpected budget list: %v, %v", list, err)
		}
		cached, found, err := c.GetBudgets(ctx, version)
		if err != nil || !found || len(cached) != 1 || cached[0] != budget {
			t.Fatalf("unexpected cached budgets: %v, found=%v err=%v", cached, found, err)
		}
	}
}

func TestAddTransaction(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		svc, ctx := setup(t)

		if err := svc.SetBudget(ctx, Budget{Limit: 200, Category: "Food"}); err != nil {
			t.Fatalf("cannot set budget: %v", err)
		}

		tx := Transaction{Amount: 150, Category: "Food", Date: "2026-11-02"}
		if _, err := svc.AddTransaction(ctx, tx); err != nil {
			t.Fatalf("unexpected error when adding transaction within budget: %v", err)
		}
	})

	t.Run("exceeded", func(t *testing.T) {
		svc, ctx := setup(t)

		if err := svc.SetBudget(ctx, Budget{Limit: 100, Category: "Food"}); err != nil {
			t.Fatalf("cannot set budget: %v", err)
		}

		before, err := svc.ListTransactions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		tx := Transaction{Amount: 150, Category: "Food", Date: "2026-11-02"}
		_, err = svc.AddTransaction(ctx, tx)

		if !errors.Is(err, ErrBudgetExceeded) {
			t.Errorf("want error %v, got %v", ErrBudgetExceeded, err)
		}
		after, err := svc.ListTransactions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before) {
			t.Errorf("want %d transactions after rejection, got %d", len(before), len(after))
		}
	})
}

func TestBulkBudget(t *testing.T) {
	svc, ctx := setup(t)
	if err := svc.SetBudget(ctx, Budget{Category: "food", Limit: 50}); err != nil {
		t.Fatal(err)
	}
	txs := make([]Transaction, 8)
	for i := range txs {
		txs[i] = Transaction{Category: "food", Amount: 25, Date: "2026-11-25"}
	}
	summary, err := svc.ImportTransactions(ctx, txs, 4)
	if err != nil || summary.Accepted != 2 || summary.Rejected != 6 || len(summary.Errors) != 6 {
		t.Fatalf("unexpected summary: %+v, %v", summary, err)
	}
	seen := make(map[int]bool)
	for _, failure := range summary.Errors {
		if failure.Index < 0 || failure.Index >= len(txs) || seen[failure.Index] || failure.Error != ErrBudgetExceeded.Error() {
			t.Fatalf("unexpected error entry: %+v", failure)
		}
		seen[failure.Index] = true
	}
	saved, err := svc.ListTransactions(ctx)
	if err != nil || len(saved) != 2 {
		t.Fatalf("expected two saved transactions, got %v, %v", saved, err)
	}
}

func testUser(t *testing.T, conn *sql.DB) context.Context {
	t.Helper()
	var id int64
	if err := conn.QueryRowContext(t.Context(), "INSERT INTO users(username,password_hash) VALUES ($1,'unused') RETURNING id", rand.Text()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return domain.WithUser(t.Context(), id)
}

func TestReportForEachUser(t *testing.T) {
	svc, alice := setup(t)
	conn, err := sql.Open("pgx", os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	bob := testUser(t, conn)
	for _, tc := range []struct {
		ctx    context.Context
		amount float64
	}{{alice, 25}, {bob, 5}} {
		if err := svc.SetBudget(tc.ctx, Budget{Category: "food", Limit: 100}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AddTransaction(tc.ctx, Transaction{Category: "food", Amount: tc.amount, Date: "2026-12-10"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		ctx  context.Context
		want float64
	}{{alice, 25}, {bob, 5}, {alice, 25}} {
		report, err := svc.GetReportSummary(tc.ctx, "2026-12-01", "2026-12-31")
		if err != nil || report.Total != tc.want || report.Totals["food"] != tc.want || report.BudgetPercent["food"] != tc.want {
			t.Fatalf("want own expenses %v, got %+v, %v", tc.want, report, err)
		}
	}
}

func TestReportCacheAfterWrites(t *testing.T) {
	svc, ctx := setup(t)
	const from, to = "2026-12-01", "2026-12-31"
	check := func(total, percent float64, hit bool) {
		t.Helper()
		report, err := svc.GetReportSummary(ctx, from, to)
		if err != nil {
			t.Fatal(err)
		}
		if report.CacheHit != hit || report.Total != total || report.BudgetPercent["food"] != percent {
			t.Fatalf("want total=%v percent=%v hit=%v, got %+v", total, percent, hit, report)
		}
	}
	check(0, 0, false)
	check(0, 0, true)
	tx := Transaction{Category: "food", Amount: 25, Date: from}
	if _, err := svc.AddTransaction(ctx, tx); err != nil {
		t.Fatal(err)
	}
	check(25, 0, false)
	if err := svc.SetBudget(ctx, Budget{Category: "food", Limit: 50}); err != nil {
		t.Fatal(err)
	}
	check(25, 50, false)
	check(25, 50, true)
	if _, err := svc.AddTransaction(ctx, Transaction{Category: "food", Amount: 30, Date: to}); !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("want budget rejection, got %v", err)
	}
	check(25, 50, true)
	if _, err := svc.ImportTransactions(ctx, []Transaction{tx, tx}, 2); err != nil {
		t.Fatal(err)
	}
	check(50, 100, false)
	if err := svc.SetBudget(ctx, Budget{Category: "food", Limit: 100}); err != nil {
		t.Fatal(err)
	}
	check(50, 50, false)
	if _, err := svc.ImportCSV(ctx, []byte("amount,category,description,date\n10,food,tea,2026-12-02\n")); err != nil {
		t.Fatal(err)
	}
	check(60, 60, false)
	check(60, 60, true)
}

func TestBudgetAcrossTwoLedgers(t *testing.T) {
	first, ctx := setup(t)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	second, _, closeSecond, err := New(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeSecond()

	if err := first.SetBudget(ctx, Budget{Category: "food", Limit: 100, Period: "monthly"}); err != nil {
		t.Fatal(err)
	}
	tx := Transaction{Category: "food", Amount: 80, Date: "2026-12-01"}
	if _, err := first.AddTransaction(ctx, tx); err != nil {
		t.Fatal(err)
	}
	tx.Amount = 15
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, svc := range []Service{first, second} {
		go func() {
			<-start
			_, err := svc.AddTransaction(ctx, tx)
			results <- err
		}()
	}
	close(start)
	accepted := 0
	for range 2 {
		err := <-results
		if err == nil {
			accepted++
		} else if !errors.Is(err, ErrBudgetExceeded) {
			t.Fatal(err)
		}
	}
	report, err := second.GetReportSummary(ctx, "2026-12-01", "2026-12-31")
	if err != nil || accepted != 1 || report.Total != 95 {
		t.Fatalf("want one successful insert and total 95, got %d, %+v, %v", accepted, report, err)
	}

	// A late write for a previous version cannot replace the current report.
	c := cache.Open(ctx)
	defer c.Close()
	if err := c.SetReportSummary(ctx, "2026-12-01", "2026-12-31", 2, &domain.Report{Total: 80}); err != nil {
		t.Fatal(err)
	}
	report, err = first.GetReportSummary(ctx, "2026-12-01", "2026-12-31")
	if err != nil || !report.CacheHit || report.Total != 95 {
		t.Fatalf("unexpected report after late cache write: %+v, %v", report, err)
	}
	tx.Date = "2027-01-01"
	if _, err := second.AddTransaction(ctx, tx); err != nil {
		t.Fatalf("expected a fresh monthly budget: %v", err)
	}
}
