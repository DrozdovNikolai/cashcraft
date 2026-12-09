package api

import pb "gateway/ledger/v1"

type CreateTransactionRequest struct {
	Amount      float64
	Category    string
	Description string
	Date        string
}

type TransactionResponse struct {
	ID          int
	Amount      float64
	Category    string
	Description string
	Date        string
}

type CreateBudgetRequest struct {
	Category string
	Limit    float64
	Period   string
}

type BudgetResponse struct {
	Category string
	Limit    float64
	Period   string
}

func TransactionToResponse(t *pb.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:          int(t.Id),
		Amount:      t.Amount,
		Category:    t.Category,
		Description: t.Description,
		Date:        t.Date,
	}
}

func TransactionFromRequest(r *CreateTransactionRequest) *pb.Transaction {
	return &pb.Transaction{
		Amount:      r.Amount,
		Category:    r.Category,
		Description: r.Description,
		Date:        r.Date,
	}
}

func BudgetFromRequest(r *CreateBudgetRequest) *pb.Budget {
	return &pb.Budget{
		Category: r.Category,
		Limit:    r.Limit,
		Period:   r.Period,
	}
}

func BudgetToResponse(b *pb.Budget) BudgetResponse {
	return BudgetResponse{
		Category: b.Category,
		Limit:    b.Limit,
		Period:   b.Period,
	}
}

type ImportError struct {
	Index int64  `json:"index"`
	Error string `json:"error"`
}
type ImportSummary struct {
	Accepted int64         `json:"accepted"`
	Rejected int64         `json:"rejected"`
	Errors   []ImportError `json:"errors"`
}
