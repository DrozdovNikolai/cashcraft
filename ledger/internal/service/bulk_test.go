package service

import (
	"context"
	"errors"
	"ledger/internal/domain"
	"testing"
	"time"
)

type noBulkBudgets struct{ domain.BudgetRepository }

func (noBulkBudgets) GetBudget(context.Context, string) (domain.Budget, bool, error) {
	return domain.Budget{}, false, nil
}

type bulkCache struct{ domain.Cache }

func (bulkCache) InvalidateReports(context.Context) error { return nil }

type slowInserts struct {
	domain.TransactionRepository
	started chan string
}

func (r *slowInserts) AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	if tx.Category == "saved" {
		return tx, nil
	}
	r.started <- tx.Category
	<-ctx.Done()
	return domain.Transaction{}, ctx.Err()
}

func TestBulkCancellationReturnsCompletedItems(t *testing.T) {
	repo := &slowInserts{started: make(chan string, 2)}
	svc := New(noBulkBudgets{}, repo, bulkCache{})
	txs := []domain.Transaction{
		{Category: "saved", Amount: 10, Date: "2026-11-25"},
		{},
		{Category: "food", Amount: 10, Date: "2026-11-25"},
		{Category: "travel", Amount: 10, Date: "2026-11-25"},
		{Category: "pending", Amount: 10, Date: "2026-11-25"},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	var summary ImportSummary
	var err error
	go func() {
		defer close(done)
		summary, err = svc.ImportTransactions(ctx, txs, 2)
	}()

	for range 2 {
		select {
		case <-repo.started:
		case <-ctx.Done():
			t.Fatal("two workers did not start their inserts")
		}
	}
	cancel()
	select {
	case <-done:
		if !errors.Is(err, context.Canceled) || summary.Accepted != 1 || summary.Rejected != 1 ||
			len(summary.Errors) != 1 || summary.Errors[0].Index != 1 {
			t.Fatalf("unexpected partial result: %+v, %v", summary, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("import did not finish after cancellation")
	}
}
