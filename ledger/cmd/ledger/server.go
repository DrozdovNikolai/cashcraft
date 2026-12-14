package main

import (
	"context"
	"errors"
	"ledger"
	pb "ledger/ledger/v1"
	"log"
	"time"

	"google.golang.org/grpc/codes"
	health "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type server struct {
	pb.UnimplementedLedgerServiceServer
	health.UnimplementedHealthServer
	service ledger.Service
	ready   func(context.Context) error
}

func (s *server) Check(ctx context.Context, req *health.HealthCheckRequest) (*health.HealthCheckResponse, error) {
	if req.Service != "" && req.Service != pb.LedgerService_ServiceDesc.ServiceName {
		return nil, status.Error(codes.NotFound, "unknown service")
	}
	state := health.HealthCheckResponse_SERVING
	if err := s.ready(ctx); err != nil {
		state = health.HealthCheckResponse_NOT_SERVING
	}
	return &health.HealthCheckResponse{Status: state}, nil
}

func rpcError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	var invalid *ledger.ValidationError
	switch {
	case errors.As(err, &invalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ledger.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	default:
		log.Printf("Ledger operation failed: %v", err)
		return status.Error(codes.Internal, "internal ledger error")
	}
}

func transaction(t *pb.Transaction) ledger.Transaction {
	return ledger.Transaction{Amount: t.GetAmount(), Category: t.GetCategory(), Description: t.GetDescription(), Date: t.GetDate()}
}

func transactionMessage(t ledger.Transaction) *pb.Transaction {
	return &pb.Transaction{Id: int64(t.ID), Amount: t.Amount, Category: t.Category, Description: t.Description, Date: t.Date}
}

func (s *server) AddTransaction(ctx context.Context, req *pb.CreateTransactionRequest) (*pb.Transaction, error) {
	tx, err := s.service.AddTransaction(ctx, transaction(req.GetTransaction()))
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return transactionMessage(tx), nil
}

func (s *server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*pb.ListTransactionsResponse, error) {
	txs, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	out := &pb.ListTransactionsResponse{}
	for _, tx := range txs {
		out.Transactions = append(out.Transactions, transactionMessage(tx))
	}
	return out, nil
}

func (s *server) SetBudget(ctx context.Context, req *pb.CreateBudgetRequest) (*pb.Budget, error) {
	b := req.GetBudget()
	err := s.service.SetBudget(ctx, ledger.Budget{Category: b.GetCategory(), Limit: b.GetLimit(), Period: b.GetPeriod()})
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return b, nil
}

func (s *server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*pb.ListBudgetsResponse, error) {
	budgets, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	out := &pb.ListBudgetsResponse{}
	for _, b := range budgets {
		out.Budgets = append(out.Budgets, &pb.Budget{Category: b.Category, Limit: b.Limit, Period: b.Period})
	}
	return out, nil
}

func (s *server) GetReportSummary(ctx context.Context, req *pb.ReportSummaryRequest) (*pb.ReportSummaryResponse, error) {
	start, fromErr := time.Parse(time.DateOnly, req.From)
	end, toErr := time.Parse(time.DateOnly, req.To)
	if fromErr != nil || toErr != nil || start.Year() < 1 || end.Year() < 1 {
		return nil, status.Error(codes.InvalidArgument, "from and to must be valid dates in YYYY-MM-DD format")
	}
	if start.After(end) {
		return nil, status.Error(codes.InvalidArgument, "from must be on or before to")
	}
	report, err := s.service.GetReportSummary(ctx, req.From, req.To)
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return &pb.ReportSummaryResponse{
		Totals: report.Totals, Total: report.Total,
		BudgetPercent: report.BudgetPercent, CacheHit: report.CacheHit,
	}, nil
}

func (s *server) ImportTransactions(ctx context.Context, req *pb.ImportTransactionsRequest) (*pb.ImportSummary, error) {
	if req.Workers < 1 || req.Workers > 32 {
		return nil, status.Error(codes.InvalidArgument, "workers must be an integer from 1 to 32")
	}
	txs := make([]ledger.Transaction, len(req.Transactions))
	for i, t := range req.Transactions {
		txs[i] = transaction(t)
	}
	summary, err := s.service.ImportTransactions(ctx, txs, int(req.Workers))
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return importResponse(summary), nil
}

func importResponse(summary ledger.ImportSummary) *pb.ImportSummary {
	out := &pb.ImportSummary{Accepted: summary.Accepted, Rejected: summary.Rejected}
	for _, e := range summary.Errors {
		out.Errors = append(out.Errors, &pb.ImportError{Index: int64(e.Index), Error: e.Error})
	}
	return out
}

func (s *server) ImportCSV(ctx context.Context, req *pb.TransactionsCSV) (*pb.ImportSummary, error) {
	summary, err := s.service.ImportCSV(ctx, req.Data)
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return importResponse(summary), nil
}
func (s *server) ExportCSV(ctx context.Context, _ *emptypb.Empty) (*pb.TransactionsCSV, error) {
	data, err := s.service.ExportCSV(ctx)
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return &pb.TransactionsCSV{Data: data}, nil
}
