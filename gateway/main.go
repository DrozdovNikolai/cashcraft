package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	authpb "gateway/auth/v1"
	"gateway/internal/api"
	pb "gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	health "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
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

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	timeout, err := durationEnv("REQUEST_TIMEOUT", 2*time.Second)
	if err != nil {
		return err
	}
	startupTimeout, err := durationEnv("STARTUP_TIMEOUT", 5*time.Second)
	if err != nil {
		return err
	}
	shutdownTimeout, err := durationEnv("SHUTDOWN_TIMEOUT", 5*time.Second)
	if err != nil {
		return err
	}
	port := os.Getenv("HTTP_PORT")
	if port == "" {
		port = "8080"
	}
	addr := os.Getenv("LEDGER_ADDR")
	if addr == "" {
		addr = "localhost:50051"
	}
	conn, err := grpc.NewClient("passthrough:///"+addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(math.MaxInt32)))
	if err != nil {
		return err
	}
	defer conn.Close()
	authAddr := os.Getenv("AUTH_ADDR")
	if authAddr == "" {
		authAddr = "localhost:50052"
	}
	secret := []byte(os.Getenv("JWT_SECRET"))
	if len(secret) < 32 {
		return fmt.Errorf("JWT_SECRET must contain at least 32 bytes")
	}
	authConn, err := grpc.NewClient("passthrough:///"+authAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer authConn.Close()
	authClient := authpb.NewAuthServiceClient(authConn)
	http.HandleFunc("POST /auth/register", credentialsHandler(authClient, true))
	http.HandleFunc("POST /auth/login", credentialsHandler(authClient, false))
	h := newHandlers(pb.NewLedgerServiceClient(conn))
	healthClient := health.NewHealthClient(conn)
	authHealth := health.NewHealthClient(authConn)
	startup, cancel := context.WithTimeout(ctx, startupTimeout)
	_, err = healthClient.Check(startup, &health.HealthCheckRequest{}, grpc.WaitForReady(true))
	cancel()
	if err != nil {
		log.Printf("Ledger at %s is unavailable: %v", addr, err)
	} else {
		log.Printf("Connected to Ledger at %s", addr)
	}

	http.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		reply, err := healthClient.Check(r.Context(), &health.HealthCheckRequest{})
		if err != nil || reply.Status != health.HealthCheckResponse_SERVING {
			writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "ledger is not ready"})
			return
		}
		authReply, err := authHealth.Check(r.Context(), &health.HealthCheckRequest{})
		if err != nil || authReply.Status != health.HealthCheckResponse_SERVING {
			writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "auth is not ready"})
			return
		}
		writeJSON(w, r, http.StatusOK, map[string]string{"status": "ready"})
	})
	http.HandleFunc("/ping", pingHandler)

	apiMux := http.NewServeMux()
	http.Handle("/api/", requireToken(secret, apiMux))
	apiMux.HandleFunc("POST /api/transactions", h.createTransactionHandler)
	apiMux.HandleFunc("POST /api/transactions/bulk", h.importTransactionsHandler)
	apiMux.HandleFunc("GET /api/transactions", h.listTransactionsHandler)

	apiMux.HandleFunc("POST /api/budgets", h.createBudgetHandler)
	apiMux.HandleFunc("GET /api/budgets", h.listBudgetsHandler)

	apiMux.HandleFunc("GET /api/transactions/export.csv", h.exportCSV)
	apiMux.HandleFunc("POST /api/transactions/import.csv", h.importCSV)
	apiMux.HandleFunc("/", notFoundHandler)
	apiMux.HandleFunc("GET /api/reports/summary", h.reportSummaryHandler)

	http.HandleFunc("/", notFoundHandler)

	srv := &http.Server{Addr: ":" + port, Handler: loggingMiddleware(timeoutMiddleware(http.DefaultServeMux, timeout)), ReadHeaderTimeout: timeout}
	log.Printf("Gateway listening on :%s", port)
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		log.Print("Stopping Gateway")
		drain, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(drain); err != nil {
			srv.Close()
			return err
		}
		return nil
	}
}

type handlers struct{ client pb.LedgerServiceClient }

func newHandlers(client pb.LedgerServiceClient) *handlers { return &handlers{client: client} }

func writeRPCError(w http.ResponseWriter, r *http.Request, err error) {
	code := http.StatusInternalServerError
	message := status.Convert(err).Message()
	switch status.Code(err) {
	case codes.InvalidArgument:
		code = http.StatusBadRequest
	case codes.Unauthenticated:
		code = http.StatusUnauthorized
	case codes.FailedPrecondition, codes.Aborted, codes.AlreadyExists:
		code = http.StatusConflict
	case codes.DeadlineExceeded, codes.Canceled:
		code = http.StatusGatewayTimeout
		message = "request timed out or canceled"
	default:
		message = "internal ledger error"
	}
	writeJSON(w, r, code, map[string]string{"error": message})
}

func notFoundHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusNotFound, map[string]interface{}{"error": "not found"})
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timeStart := time.Now()

		next.ServeHTTP(w, r)

		log.Printf("Processed %s request for %s in %v\n", r.Method, r.URL.Path, time.Since(timeStart))
	})
}

func timeoutMiddleware(next http.Handler, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		// A POST may still be reading JSON when its deadline expires.
		if r.Body != nil && r.Body != http.NoBody {
			deadline, _ := ctx.Deadline()
			controller := http.NewResponseController(w)
			if err := controller.SetReadDeadline(deadline); err == nil {
				defer controller.SetReadDeadline(time.Time{})
			}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, value any) {
	ctx := r.Context()
	deadline, hasDeadline := ctx.Deadline()
	if status != http.StatusServiceUnavailable && (ctx.Err() != nil || (hasDeadline && !time.Now().Before(deadline))) {
		status = http.StatusGatewayTimeout
		value = map[string]string{"error": "request timed out or canceled"}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

func (h *handlers) listTransactionsHandler(w http.ResponseWriter, r *http.Request) {

	if r.Method != http.MethodGet {
		writeJSON(w, r, http.StatusMethodNotAllowed, map[string]interface{}{"error": "method not allowed"})
		return
	}

	transactions, err := h.client.ListTransactions(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, r, err)
		return
	}

	transactionResponses := make([]api.TransactionResponse, len(transactions.Transactions))
	for i, t := range transactions.Transactions {
		transactionResponses[i] = api.TransactionToResponse(t)
	}

	writeJSON(w, r, http.StatusOK, transactionResponses)
}

func (h *handlers) createTransactionHandler(w http.ResponseWriter, r *http.Request) {

	if r.Method != http.MethodPost {
		writeJSON(w, r, http.StatusMethodNotAllowed, map[string]interface{}{"error": "method not allowed"})
		return
	}

	jsonDecoder := json.NewDecoder(r.Body)
	var req api.CreateTransactionRequest
	err := jsonDecoder.Decode(&req)
	if err != nil {
		writeJSON(w, r, http.StatusBadRequest, map[string]interface{}{"error": "invalid request body"})
		return
	}

	transaction, err := h.client.AddTransaction(r.Context(), &pb.CreateTransactionRequest{Transaction: api.TransactionFromRequest(&req)})
	if err != nil {
		writeRPCError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, api.TransactionToResponse(transaction))

}

func (h *handlers) listBudgetsHandler(w http.ResponseWriter, r *http.Request) {

	if r.Method != http.MethodGet {
		writeJSON(w, r, http.StatusMethodNotAllowed, map[string]interface{}{"error": "method not allowed"})
		return
	}

	budgets, err := h.client.ListBudgets(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, r, err)
		return
	}
	budgetResponses := make([]api.BudgetResponse, len(budgets.Budgets))
	for i, b := range budgets.Budgets {
		budgetResponses[i] = api.BudgetToResponse(b)
	}

	writeJSON(w, r, http.StatusOK, budgetResponses)
}

func (h *handlers) createBudgetHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, r, http.StatusMethodNotAllowed, map[string]interface{}{"error": "method not allowed"})
		return
	}

	jsonDecoder := json.NewDecoder(r.Body)
	var req api.CreateBudgetRequest
	err := jsonDecoder.Decode(&req)
	if err != nil {
		writeJSON(w, r, http.StatusBadRequest, map[string]interface{}{"error": "invalid request body"})
		return
	}

	budget, err := h.client.SetBudget(r.Context(), &pb.CreateBudgetRequest{Budget: api.BudgetFromRequest(&req)})
	if err != nil {
		writeRPCError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, api.BudgetToResponse(budget))

}

func pingHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, r, http.StatusMethodNotAllowed, map[string]interface{}{"error": "method not allowed"})
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]interface{}{"message": "pong"})
}

func (h *handlers) reportSummaryHandler(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	report, err := h.client.GetReportSummary(r.Context(), &pb.ReportSummaryRequest{From: from, To: to})
	if err != nil {
		writeRPCError(w, r, err)
		return
	}
	if report.CacheHit {
		w.Header().Set("X-Cache", "HIT")
	} else {
		w.Header().Set("X-Cache", "MISS")
	}
	if report.Totals == nil {
		report.Totals = map[string]float64{}
	}
	if report.BudgetPercent == nil {
		report.BudgetPercent = map[string]float64{}
	}
	writeJSON(w, r, http.StatusOK, struct {
		Totals        map[string]float64 `json:"totals"`
		Total         float64            `json:"total"`
		BudgetPercent map[string]float64 `json:"budget_percent"`
	}{report.Totals, report.Total, report.BudgetPercent})
}
