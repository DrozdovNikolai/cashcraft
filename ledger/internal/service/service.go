package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"ledger/internal/domain"
	"log"
	"math"
	"sync"
	"time"
)

type Service interface {
	ImportCSV(ctx context.Context, data []byte) (ImportSummary, error)
	ExportCSV(ctx context.Context) ([]byte, error)
	SetBudget(ctx context.Context, b domain.Budget) error
	ListBudgets(ctx context.Context) ([]domain.Budget, error)
	AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error)
	ImportTransactions(ctx context.Context, txs []domain.Transaction, workers int) (ImportSummary, error)
	ListTransactions(ctx context.Context) ([]domain.Transaction, error)
	GetReportSummary(ctx context.Context, from, to string) (*domain.Report, error)
	LoadBudgets(ctx context.Context, r io.Reader) error
}

// ValidationError lets Gateway preserve its existing 400 responses.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

type ledgerService struct {
	budgets          domain.BudgetRepository
	transactions     domain.TransactionRepository
	cache            domain.Cache
	budgetListMu     sync.Mutex // Keep a cache miss from refilling an old list after invalidation.
	activeCategories sync.Map   // category -> channel closed when its writer finishes
}

func New(budgets domain.BudgetRepository, transactions domain.TransactionRepository, cache domain.Cache) Service {
	return &ledgerService{budgets: budgets, transactions: transactions, cache: cache}
}

// Hold the category across the budget check and insert, including single POSTs.
func (s *ledgerService) lockCategory(ctx context.Context, category string) (func(), error) {
	done := make(chan struct{})
	for ctx.Err() == nil {
		current, busy := s.activeCategories.LoadOrStore(category, done)
		if !busy {
			return func() {
				s.activeCategories.Delete(category)
				close(done)
			}, nil
		}
		select {
		case <-current.(chan struct{}):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return nil, ctx.Err()
}

func (s *ledgerService) SetBudget(ctx context.Context, budget domain.Budget) error {
	if err := budget.Validate(); err != nil {
		return &ValidationError{Message: err.Error()}
	}
	unlock, err := s.lockCategory(ctx, budget.Category)
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.budgets.SetBudget(ctx, budget); err != nil {
		return err
	}
	s.budgetListMu.Lock()
	defer s.budgetListMu.Unlock()
	if err := s.cache.DeleteBudgets(ctx); err != nil {
		log.Println("Could not invalidate budget cache:", err)
	}
	s.invalidateReports(ctx)
	return nil
}

func (s *ledgerService) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	budgets, found, err := s.cache.GetBudgets(ctx)
	if err != nil {
		log.Println("Could not read budget cache:", err)
	}
	if found {
		log.Println("Budget cache hit")
		return budgets, nil
	}
	log.Println("Budget cache miss")
	s.budgetListMu.Lock()
	defer s.budgetListMu.Unlock()
	budgets, err = s.budgets.ListBudgets(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.cache.SetBudgets(ctx, budgets); err != nil {
		log.Println("Could not cache budgets:", err)
	}
	return budgets, nil
}

func (s *ledgerService) AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	if err := tx.Validate(); err != nil {
		return domain.Transaction{}, &ValidationError{Message: err.Error()}
	}
	unlock, err := s.lockCategory(ctx, tx.Category)
	if err != nil {
		return domain.Transaction{}, err
	}
	defer unlock()
	budget, exists, err := s.budgets.GetBudget(ctx, tx.Category)
	if err != nil {
		return domain.Transaction{}, err
	}
	if exists {
		spent, err := s.transactions.SumByCategory(ctx, tx.Category, budget.Period, tx.Date)
		if err != nil {
			return domain.Transaction{}, err
		}
		if math.Round(spent*100)+math.Round(tx.Amount*100) > math.Round(budget.Limit*100) {
			return domain.Transaction{}, domain.ErrBudgetExceeded
		}
	}
	saved, err := s.transactions.AddTransaction(ctx, tx)
	if err == nil {
		s.invalidateReports(ctx)
	}
	return saved, err
}

func (s *ledgerService) invalidateReports(ctx context.Context) {
	if err := s.cache.InvalidateReports(ctx); err != nil {
		log.Println("Could not invalidate report cache:", err)
	}
}

func (s *ledgerService) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	return s.transactions.ListTransactions(ctx)
}

func (s *ledgerService) GetReportSummary(ctx context.Context, from, to string) (*domain.Report, error) {
	report, version, err := s.cache.GetReportSummary(ctx, from, to)
	if err != nil {
		return nil, err
	}
	if report != nil {
		report.CacheHit = true
		log.Println("Report cache hit:", from, to)
		return report, nil
	}
	log.Println("Report cache miss:", from, to)
	totals, err := s.calculateReport(ctx, from, to)
	if err != nil {
		return nil, err
	}
	budgets, err := s.ListBudgets(ctx)
	if err != nil {
		return nil, err
	}
	report = &domain.Report{Totals: totals, BudgetPercent: make(map[string]float64)}
	var cents int64
	for _, amount := range totals {
		cents += int64(math.Round(amount * 100))
	}
	report.Total = float64(cents) / 100
	start, _ := time.Parse(time.DateOnly, from)
	end, _ := time.Parse(time.DateOnly, to)
	for _, b := range budgets {
		periods := 1
		switch b.Period {
		case "monthly":
			periods = (end.Year()-start.Year())*12 + int(end.Month()-start.Month()) + 1
		case "yearly":
			periods = end.Year() - start.Year() + 1
		}
		report.BudgetPercent[b.Category] = math.Round(totals[b.Category]/(b.Limit*float64(periods))*10000) / 100
	}
	if err := s.cache.SetReportSummary(ctx, from, to, version, report); err != nil {
		return nil, err
	}
	return report, nil
}

func (s *ledgerService) calculateReport(ctx context.Context, from, to string) (map[string]float64, error) {
	heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(400 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				log.Println("Calculating report")
			}
		}
	}()
	defer func() {
		stopHeartbeat()
		<-stopped
		if err := ctx.Err(); err != nil {
			log.Println("Report canceled; heartbeat stopped:", err)
		} else {
			log.Println("Report heartbeat stopped")
		}
	}()

	categories, err := s.transactions.ListReportCategories(ctx, from, to)
	if err != nil {
		return nil, err
	}
	type result struct {
		total float64
		err   error
	}
	results := make([]result, len(categories))
	var workers sync.WaitGroup
	for i, category := range categories {
		if ctx.Err() != nil {
			break
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			results[i].total, results[i].err = s.transactions.SumForPeriod(ctx, category, from, to)
		}()
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	report := make(map[string]float64, len(categories))
	for i, category := range categories {
		if results[i].err != nil {
			return nil, results[i].err
		}
		report[category] = results[i].total
	}
	return report, nil
}

func (s *ledgerService) LoadBudgets(ctx context.Context, r io.Reader) error {
	fmt.Println("Loading budgets from JSON file")
	var b []domain.Budget
	err := json.NewDecoder(r).Decode(&b)
	if err != nil {
		return fmt.Errorf("failed to decode budgets JSON: %w", err)
	}
	for _, budget := range b {
		if err := budget.Validate(); err != nil {
			return fmt.Errorf("invalid budget: %w", err)
		}
		if err := s.SetBudget(ctx, budget); err != nil {
			return fmt.Errorf("failed to set budget: %w", err)
		}
	}
	return nil
}
