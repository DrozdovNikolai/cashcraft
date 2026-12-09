package service

import (
	"context"
	"errors"
	"ledger/internal/domain"
	"testing"
	"time"
)

type blockedReportRepository struct {
	domain.TransactionRepository
	started  chan string
	finished chan string
}

func (r *blockedReportRepository) ListReportCategories(context.Context, string, string) ([]string, error) {
	return []string{"food", "travel"}, nil
}

func (r *blockedReportRepository) SumForPeriod(ctx context.Context, category, from, to string) (float64, error) {
	r.started <- category
	<-ctx.Done()
	r.finished <- category
	return 0, ctx.Err()
}

func TestReportWorkersStopOnCancel(t *testing.T) {
	repo := &blockedReportRepository{started: make(chan string, 2), finished: make(chan string, 2)}
	svc := ledgerService{transactions: repo}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := svc.calculateReport(ctx, "2026-11-01", "2026-11-30")
		done <- err
	}()

	// Both queries must be in progress before either one can finish.
	for range 2 {
		select {
		case <-repo.started:
		case <-ctx.Done():
			t.Fatal("category queries did not start concurrently")
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || len(repo.finished) != 2 {
			t.Fatalf("report returned with %d workers finished and error %v", len(repo.finished), err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("report did not return after cancellation")
	}
}
