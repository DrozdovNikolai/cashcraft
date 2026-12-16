package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"ledger/internal/domain"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
)

type Cache struct {
	client  *redis.Client
	timeout time.Duration
}

func Open(ctx context.Context) *Cache {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	dbNumber := 0
	if value := os.Getenv("REDIS_DB"); value != "" {
		var err error
		dbNumber, err = strconv.Atoi(value)
		if err != nil || dbNumber < 0 {
			log.Println("Invalid REDIS_DB, caching disabled")
			return &Cache{}
		}
	}
	timeout := 100 * time.Millisecond
	if value := os.Getenv("REDIS_TIMEOUT"); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			log.Println("Invalid REDIS_TIMEOUT, using 100ms")
		} else {
			timeout = d
		}
	}
	client := redis.NewClient(&redis.Options{
		Addr:                  addr,
		DB:                    dbNumber,
		Password:              os.Getenv("REDIS_PASSWORD"),
		DialTimeout:           timeout,
		ReadTimeout:           timeout,
		WriteTimeout:          timeout,
		PoolTimeout:           timeout,
		MaxRetries:            -1,
		DialerRetries:         1,
		ContextTimeoutEnabled: true,
		// Avoid a separate DNS lookup for cluster notifications during startup.
		MaintNotificationsConfig: &maintnotifications.Config{Mode: maintnotifications.ModeDisabled},
	})
	// Keep the client so later requests can reconnect without restarting Ledger.
	ping, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := client.Ping(ping).Err(); err != nil {
		log.Println("Redis unavailable, continuing with PostgreSQL:", err)
	} else {
		log.Println("Ledger connected to Redis")
	}
	return &Cache{client: client, timeout: timeout}
}

func (c *Cache) Close() error {
	if c.client == nil {
		return nil
	}
	return c.client.Close()
}

func (c *Cache) commandContext(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := c.timeout
	if deadline, ok := ctx.Deadline(); ok {
		// Leave time for the PostgreSQL fallback even for short requests.
		timeout = min(timeout, time.Until(deadline)/4)
	}
	return context.WithTimeout(ctx, timeout)
}

func (c *Cache) getJSON(ctx context.Context, key string, dest any, stats *counters) (bool, error) {
	if c.client == nil {
		return false, errors.New("Redis is disabled")
	}
	ctx, cancel := c.commandContext(ctx)
	defer cancel()
	data, err := c.client.Get(ctx, key).Bytes()
	if err == redis.Nil {
		stats.misses.Add(1)
		return false, nil
	}
	if err == nil {
		err = json.Unmarshal(data, dest)
	}
	if err != nil {
		stats.readErrors.Add(1)
		return false, err
	}
	stats.hits.Add(1)
	return true, nil
}

func (c *Cache) setJSON(ctx context.Context, key string, value any, ttl time.Duration, stats *counters) error {
	if c.client == nil {
		return errors.New("Redis is disabled")
	}
	data, err := json.Marshal(value)
	if err == nil {
		ctx, cancel := c.commandContext(ctx)
		defer cancel()
		err = c.client.Set(ctx, key, data, ttl).Err()
	}
	if err != nil {
		stats.writeErrors.Add(1)
	} else {
		stats.writes.Add(1)
	}
	return err
}

func reportKey(ctx context.Context, from, to string, version int64) string {
	return fmt.Sprintf("user:%d:report:summary:v%d:%s:%s", domain.UserID(ctx), version, from, to)
}

func (c *Cache) GetReportSummary(ctx context.Context, from, to string, version int64) (*domain.Report, error) {
	var report domain.Report
	found, err := c.getJSON(ctx, reportKey(ctx, from, to, version), &report, &reportStats)
	if !found {
		return nil, err
	}
	return &report, nil
}

func (c *Cache) SetReportSummary(ctx context.Context, from, to string, version int64, report *domain.Report) error {
	return c.setJSON(ctx, reportKey(ctx, from, to, version), report, 30*time.Second, &reportStats)
}

func budgetKey(ctx context.Context, version int64) string {
	return fmt.Sprintf("user:%d:budgets:all:v%d", domain.UserID(ctx), version)
}

func (c *Cache) GetBudgets(ctx context.Context, version int64) ([]domain.Budget, bool, error) {
	var budgets []domain.Budget
	found, err := c.getJSON(ctx, budgetKey(ctx, version), &budgets, &budgetStats)
	return budgets, found, err
}

func (c *Cache) SetBudgets(ctx context.Context, version int64, budgets []domain.Budget) error {
	return c.setJSON(ctx, budgetKey(ctx, version), budgets, 20*time.Second, &budgetStats)
}
