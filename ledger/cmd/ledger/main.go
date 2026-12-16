package main

import (
	"context"
	"fmt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"ledger"
	"ledger/internal/cache"
	"ledger/internal/domain"
	pb "ledger/ledger/v1"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"
	health "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	port := os.Getenv("GRPC_PORT")
	if port == "" {
		port = "50051"
	}
	timeout, err := durationEnv("SHUTDOWN_TIMEOUT", 5*time.Second)
	if err != nil {
		return err
	}
	startupTimeout, err := durationEnv("STARTUP_TIMEOUT", 5*time.Second)
	if err != nil {
		return err
	}
	startup, cancel := context.WithTimeout(ctx, startupTimeout)
	svc, ready, closeFn, err := ledger.New(startup)
	cancel()
	if err != nil {
		return err
	}
	defer closeFn()
	metrics := startMetrics()
	defer metrics.Close()
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	srv := grpc.NewServer(grpc.UnaryInterceptor(userContext), grpc.MaxRecvMsgSize(math.MaxInt32))
	handler := &server{service: svc, ready: ready}
	pb.RegisterLedgerServiceServer(srv, handler)
	health.RegisterHealthServer(srv, handler)
	log.Printf("Ledger gRPC listening on :%s", port)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		log.Print("Stopping Ledger")
		timer := time.AfterFunc(timeout, srv.Stop)
		defer timer.Stop()
		srv.GracefulStop()
		return <-done
	}
}

func startMetrics() *http.Server {
	addr := os.Getenv("METRICS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:9090"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		cache.WriteMetrics(w)
	})
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Println("Metrics unavailable:", err)
		}
	}()
	return srv
}

func durationEnv(name string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return d, nil
}

// Only Gateway publishes HTTP. Business RPCs receive the verified subject on the private network.
func userContext(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	if strings.HasPrefix(info.FullMethod, "/ledger.v1.LedgerService/") {
		values := metadata.ValueFromIncomingContext(ctx, "user-id")
		if len(values) != 1 {
			return nil, status.Error(codes.Unauthenticated, "missing user")
		}
		id, err := strconv.ParseInt(values[0], 10, 64)
		if err != nil || id <= 0 {
			return nil, status.Error(codes.Unauthenticated, "invalid user")
		}
		ctx = domain.WithUser(ctx, id)
	}
	return next(ctx, req)
}
