package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"ledger/internal/domain"
	"os"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type Cache struct {
	client *redis.Client
}

func Open(ctx context.Context) (*Cache, error) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	dbNumber := 0
	if value := os.Getenv("REDIS_DB"); value != "" {
		var err error
		dbNumber, err = strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("invalid REDIS_DB: %w", err)
		}
	}
	client := redis.NewClient(&redis.Options{
		Addr: addr, DB: dbNumber, Password: os.Getenv("REDIS_PASSWORD"),
		ContextTimeoutEnabled: true,
	})
	if err := client.Ping(ctx).Err(); err != nil {
		client.Close()
		return nil, fmt.Errorf("connect to Redis: %w", err)
	}
	return &Cache{client: client}, nil
}

func (c *Cache) Ping(ctx context.Context) error {
	return c.client.Ping(ctx).Err()
}

func (c *Cache) Close() error {
	return c.client.Close()
}

func (c *Cache) getJSON(ctx context.Context, key string, dest any) (bool, error) {
	data, err := c.client.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Cache) setJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.client.Set(ctx, key, data, ttl).Err()
}

func (c *Cache) GetReportSummary(ctx context.Context, from, to string) (*domain.Report, bool, error) {
	var report *domain.Report
	found, err := c.getJSON(ctx, userKey(ctx, "report:summary:"+from+":"+to), &report)
	return report, found, err
}

func (c *Cache) SetReportSummary(ctx context.Context, from, to string, report *domain.Report) error {
	return c.setJSON(ctx, userKey(ctx, "report:summary:"+from+":"+to), report, 30*time.Second)
}

func userKey(ctx context.Context, key string) string {
	return "user:" + strconv.FormatInt(domain.UserID(ctx), 10) + ":" + key
}

func (c *Cache) GetBudgets(ctx context.Context) ([]domain.Budget, bool, error) {
	var budgets []domain.Budget
	found, err := c.getJSON(ctx, userKey(ctx, "budgets:all"), &budgets)
	return budgets, found, err
}

func (c *Cache) SetBudgets(ctx context.Context, budgets []domain.Budget) error {
	return c.setJSON(ctx, userKey(ctx, "budgets:all"), budgets, 20*time.Second)
}

func (c *Cache) DeleteBudgets(ctx context.Context) error {
	return c.client.Del(ctx, userKey(ctx, "budgets:all")).Err()
}
