package pg

import (
	"context"
	"database/sql"
	"ledger/internal/domain"
	"time"
)

type BudgetRepository struct {
	db *sql.DB
}

func NewBudgetRepository(db *sql.DB) *BudgetRepository {
	return &BudgetRepository{db: db}
}

func (r *BudgetRepository) SetBudget(ctx context.Context, budget domain.Budget) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO budgets(category, limit_amount, period, user_id) VALUES($1,$2,$3,$4)
		ON CONFLICT(user_id, category) DO UPDATE SET limit_amount=EXCLUDED.limit_amount, period=EXCLUDED.period`,
		budget.Category, budget.Limit, budget.Period, domain.UserID(ctx))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE users SET budget_version=budget_version+1,
		report_version=report_version+1 WHERE id=$1`, domain.UserID(ctx))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *BudgetRepository) BudgetVersion(ctx context.Context) (int64, error) {
	var version int64
	err := r.db.QueryRowContext(ctx, "SELECT budget_version FROM users WHERE id=$1", domain.UserID(ctx)).Scan(&version)
	return version, err
}

func (r *BudgetRepository) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT category, limit_amount, period FROM budgets WHERE user_id=$1 ORDER BY category", domain.UserID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	budgets := make([]domain.Budget, 0)
	for rows.Next() {
		var budget domain.Budget
		if err := rows.Scan(&budget.Category, &budget.Limit, &budget.Period); err != nil {
			return nil, err
		}
		budgets = append(budgets, budget)
	}
	return budgets, rows.Err()
}

type TransactionRepository struct {
	db *sql.DB
}

func NewTransactionRepository(db *sql.DB) *TransactionRepository {
	return &TransactionRepository{db: db}
}

func (r *TransactionRepository) ReportVersion(ctx context.Context) (int64, error) {
	var version int64
	err := r.db.QueryRowContext(ctx, "SELECT report_version FROM users WHERE id=$1", domain.UserID(ctx)).Scan(&version)
	return version, err
}

func (r *TransactionRepository) AddTransaction(ctx context.Context, expense domain.Transaction) (domain.Transaction, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return domain.Transaction{}, err
	}
	defer tx.Rollback()
	userID := domain.UserID(ctx)

	// Lock this user's budget until commit. A separate SUM sees the previous writer's commit.
	var budget domain.Budget
	err = tx.QueryRowContext(ctx, `SELECT limit_amount, period FROM budgets
		WHERE category=$1 AND user_id=$2 FOR UPDATE`, expense.Category, userID).Scan(&budget.Limit, &budget.Period)
	if err != nil && err != sql.ErrNoRows {
		return domain.Transaction{}, err
	}
	if err == nil {
		spent, err := sumByCategory(ctx, tx, expense.Category, budget.Period, expense.Date)
		if err != nil {
			return domain.Transaction{}, err
		}
		if err := budget.CheckExpense(spent, expense.Amount); err != nil {
			return domain.Transaction{}, err
		}
	}

	err = tx.QueryRowContext(ctx, `INSERT INTO expenses(amount, category, description, date, user_id)
		VALUES($1,$2,$3,$4,$5) RETURNING id`, expense.Amount, expense.Category, expense.Description, expense.Date, userID).Scan(&expense.ID)
	if err != nil {
		return domain.Transaction{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE users SET report_version=report_version+1 WHERE id=$1", userID); err != nil {
		return domain.Transaction{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Transaction{}, err
	}
	return expense, nil
}

func (r *TransactionRepository) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, amount, category, COALESCE(description,''), date
		FROM expenses WHERE user_id=$1 ORDER BY date DESC, id DESC`, domain.UserID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	transactions := make([]domain.Transaction, 0)
	for rows.Next() {
		var tx domain.Transaction
		var date time.Time
		if err := rows.Scan(&tx.ID, &tx.Amount, &tx.Category, &tx.Description, &date); err != nil {
			return nil, err
		}
		tx.Date = date.Format("2006-01-02")
		transactions = append(transactions, tx)
	}
	return transactions, rows.Err()
}

func sumByCategory(ctx context.Context, tx *sql.Tx, category, period, date string) (float64, error) {
	query := "SELECT COALESCE(SUM(amount),0) FROM expenses WHERE category=$1 AND user_id=$2"
	args := []any{category, domain.UserID(ctx)}
	// Keep the monthly and yearly rules from homework 06.
	if period == "monthly" {
		query += " AND date_trunc('month', date) = date_trunc('month', $3::date)"
		args = append(args, date)
	} else if period == "yearly" {
		query += " AND date_trunc('year', date) = date_trunc('year', $3::date)"
		args = append(args, date)
	} else if period != "" {
		query += " AND FALSE"
	}
	var spent float64
	err := tx.QueryRowContext(ctx, query, args...).Scan(&spent)
	return spent, err
}

func (r *TransactionRepository) ListReportCategories(ctx context.Context, from, to string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT category FROM expenses WHERE user_id=$3 AND date BETWEEN $1 AND $2`, from, to, domain.UserID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var categories []string
	for rows.Next() {
		var category string
		if err := rows.Scan(&category); err != nil {
			return nil, err
		}
		categories = append(categories, category)
	}
	return categories, rows.Err()
}

func (r *TransactionRepository) SumForPeriod(ctx context.Context, category, from, to string) (float64, error) {
	var total float64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE category = $1 AND user_id=$4 AND date BETWEEN $2 AND $3`, category, from, to, domain.UserID(ctx)).Scan(&total)
	return total, err
}
