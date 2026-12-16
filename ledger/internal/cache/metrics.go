package cache

import (
	"fmt"
	"io"
	"sync/atomic"
)

type counters struct {
	hits, misses, writes    atomic.Uint64
	readErrors, writeErrors atomic.Uint64
}

var reportStats, budgetStats counters

// WriteMetrics exposes per-process counters without querying Redis.
func WriteMetrics(w io.Writer) {
	write := func(name string, reports, budgets uint64) {
		fmt.Fprintf(w, "# TYPE %s counter\n", name)
		fmt.Fprintf(w, "%s{cache=\"report\"} %d\n", name, reports)
		fmt.Fprintf(w, "%s{cache=\"budgets\"} %d\n", name, budgets)
	}
	write("redis_cache_hits_total", reportStats.hits.Load(), budgetStats.hits.Load())
	write("redis_cache_misses_total", reportStats.misses.Load(), budgetStats.misses.Load())
	write("redis_cache_writes_total", reportStats.writes.Load(), budgetStats.writes.Load())
	write("redis_cache_read_errors_total", reportStats.readErrors.Load(), budgetStats.readErrors.Load())
	write("redis_cache_write_errors_total", reportStats.writeErrors.Load(), budgetStats.writeErrors.Load())
}
