package domain

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type Transaction struct {
	ID          int
	Amount      float64
	Category    string
	Description string
	Date        string
}

type Budget struct {
	Category string
	Limit    float64
	Period   string
}

type Validatable interface {
	Validate() error
}

var ErrBudgetExceeded = errors.New("budget exceeded")

func (t Transaction) Validate() error {
	if !validMoney(t.Amount) {
		return errors.New("amount must be positive with at most two decimal places")
	}
	if strings.TrimSpace(t.Category) == "" {
		return errors.New("transaction category cannot be empty")
	}
	if d, err := time.Parse(time.DateOnly, t.Date); err != nil || d.Year() < 1 {
		return errors.New("transaction date must be YYYY-MM-DD")
	}
	return nil
}

func (b Budget) Validate() error {
	if strings.TrimSpace(b.Category) == "" {
		return errors.New("budget category cannot be empty")
	}
	if !validMoney(b.Limit) {
		return errors.New("budget limit must be positive with at most two decimal places")
	}

	if b.Period != "" && b.Period != "monthly" && b.Period != "yearly" {
		return errors.New("period must be empty, monthly or yearly")
	}
	return nil
}

func (b Budget) CheckExpense(spent, amount float64) error {
	if math.Round(spent*100)+math.Round(amount*100) > math.Round(b.Limit*100) {
		return ErrBudgetExceeded
	}
	return nil
}

func validMoney(value float64) bool {
	return value > 0 && value < 1e12 && value == math.Round(value*100)/100
}

func CheckValid(v Validatable) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("validation error: %w", err)
	}
	return nil
}

type BudgetRepository interface {
	SetBudget(ctx context.Context, b Budget) error
	BudgetVersion(ctx context.Context) (int64, error)
	ListBudgets(ctx context.Context) ([]Budget, error)
}

type TransactionRepository interface {
	AddTransaction(ctx context.Context, tx Transaction) (Transaction, error)
	ListTransactions(ctx context.Context) ([]Transaction, error)
	ReportVersion(ctx context.Context) (int64, error)
	ListReportCategories(ctx context.Context, from, to string) ([]string, error)
	SumForPeriod(ctx context.Context, category, from, to string) (float64, error)
}

type Report struct {
	CacheHit      bool               `json:"-"`
	Totals        map[string]float64 `json:"totals"`
	Total         float64            `json:"total"`
	BudgetPercent map[string]float64 `json:"budget_percent"`
}

type Cache interface {
	GetReportSummary(ctx context.Context, from, to string, version int64) (*Report, error)
	SetReportSummary(ctx context.Context, from, to string, version int64, report *Report) error
	GetBudgets(ctx context.Context, version int64) ([]Budget, bool, error)
	SetBudgets(ctx context.Context, version int64, budgets []Budget) error
}
