package ledger

import (
	"context"
	"ledger/internal/cache"
	"ledger/internal/db"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
	"log"
)

// Public types used by the gRPC adapter.
type Transaction = domain.Transaction
type Budget = domain.Budget
type Service = service.Service
type ImportSummary = service.ImportSummary
type ImportError = service.ImportError
type ValidationError = service.ValidationError

var ErrBudgetExceeded = domain.ErrBudgetExceeded

func New(ctx context.Context) (Service, func(context.Context) error, func(), error) {
	conn, err := db.Open(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	redisCache, err := cache.Open(ctx)
	if err != nil {
		conn.Close()
		return nil, nil, nil, err
	}

	budgets := pg.NewBudgetRepository(conn)
	transactions := pg.NewTransactionRepository(conn)
	svc := service.New(budgets, transactions, redisCache)
	closeFn := func() {
		redisCache.Close()
		conn.Close()
	}
	log.Println("Ledger connected to PostgreSQL")
	log.Println("Ledger connected to Redis")
	ready := func(ctx context.Context) error {
		if err := conn.PingContext(ctx); err != nil {
			return err
		}
		return redisCache.Ping(ctx)
	}
	return svc, ready, closeFn, nil
}
