package service

import (
	"context"
	"errors"
	"ledger/internal/domain"
	"sync"
	"sync/atomic"
)

type ImportError struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type ImportSummary struct {
	Accepted int64         `json:"accepted"`
	Rejected int64         `json:"rejected"`
	Errors   []ImportError `json:"errors"`
}

func (s *ledgerService) ImportTransactions(ctx context.Context, txs []domain.Transaction, workers int) (ImportSummary, error) {
	summary := ImportSummary{Errors: []ImportError{}}
	if workers < 1 {
		return summary, errors.New("workers must be positive")
	}

	type job struct {
		index int
		tx    domain.Transaction
	}
	type result struct {
		index int
		err   error
	}
	jobs := make(chan job)
	results := make(chan result)
	collected := make(chan struct{})

	go func() {
		defer close(collected)
		for r := range results {
			if r.err == nil {
				atomic.AddInt64(&summary.Accepted, 1)
			} else {
				atomic.AddInt64(&summary.Rejected, 1)
				summary.Errors = append(summary.Errors, ImportError{Index: r.index, Error: r.err.Error()})
			}
		}
	}()

	var wg sync.WaitGroup
	for range min(workers, len(txs)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				select {
				case <-ctx.Done():
					return
				default:
				}
				_, err := s.AddTransaction(ctx, j.tx)
				if err != nil && errors.Is(err, ctx.Err()) {
					return
				}
				// Deliver completed writes even if the caller has just canceled.
				results <- result{index: j.index, err: err}
			}
		}()
	}

sendJobs:
	for i, tx := range txs {
		select {
		case <-ctx.Done():
			break sendJobs
		case jobs <- job{index: i, tx: tx}:
		}
	}
	close(jobs)
	wg.Wait()
	close(results)
	<-collected
	return summary, ctx.Err()
}
