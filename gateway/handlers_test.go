package main

import (
	"context"
	pb "gateway/ledger/v1"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"
)

type stubService struct {
	pb.LedgerServiceClient
	report             *pb.ReportSummaryResponse
	budget             *pb.Budget
	transactions       []*pb.Transaction
	setBudgetErr       error
	addTransactionErr  error
	importTransactions func(context.Context, []*pb.Transaction, int32) (*pb.ImportSummary, error)
}

func setup(t *testing.T) (*handlers, *stubService) {
	t.Helper()
	svc := &stubService{}
	return newHandlers(svc), svc
}
func (s *stubService) SetBudget(ctx context.Context, req *pb.CreateBudgetRequest, _ ...grpc.CallOption) (*pb.Budget, error) {
	if s.setBudgetErr != nil {
		return nil, s.setBudgetErr
	}
	s.budget = req.Budget
	return s.budget, nil
}
func (s *stubService) ListBudgets(context.Context, *emptypb.Empty, ...grpc.CallOption) (*pb.ListBudgetsResponse, error) {
	out := &pb.ListBudgetsResponse{}
	if s.budget != nil {
		out.Budgets = []*pb.Budget{s.budget}
	}
	return out, nil
}
func (s *stubService) AddTransaction(ctx context.Context, req *pb.CreateTransactionRequest, _ ...grpc.CallOption) (*pb.Transaction, error) {
	if s.addTransactionErr != nil {
		return nil, s.addTransactionErr
	}
	tx := req.Transaction
	tx.Id = int64(len(s.transactions) + 1)
	s.transactions = append(s.transactions, tx)
	return tx, nil
}
func (s *stubService) ListTransactions(context.Context, *emptypb.Empty, ...grpc.CallOption) (*pb.ListTransactionsResponse, error) {
	return &pb.ListTransactionsResponse{Transactions: s.transactions}, nil
}
func (s *stubService) ImportTransactions(ctx context.Context, req *pb.ImportTransactionsRequest, _ ...grpc.CallOption) (*pb.ImportSummary, error) {
	return s.importTransactions(ctx, req.Transactions, req.Workers)
}

func (s *stubService) GetReportSummary(context.Context, *pb.ReportSummaryRequest, ...grpc.CallOption) (*pb.ReportSummaryResponse, error) {
	return s.report, nil
}
