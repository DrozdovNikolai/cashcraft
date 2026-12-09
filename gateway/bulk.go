package main

import (
	"encoding/json"
	"gateway/internal/api"
	pb "gateway/ledger/v1"
	"io"
	"net/http"
	"strconv"
)

func (h *handlers) importTransactionsHandler(w http.ResponseWriter, r *http.Request) {
	workers := 4
	if r.URL.Query().Has("workers") {
		n, err := strconv.Atoi(r.URL.Query().Get("workers"))
		if err != nil || n < 1 || n > 32 {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "workers must be an integer from 1 to 32"})
			return
		}
		workers = n
	}

	var requests []api.CreateTransactionRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&requests); err != nil || requests == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "expected a JSON array of transactions"})
		return
	}
	txs := make([]*pb.Transaction, len(requests))
	for i := range requests {
		txs[i] = api.TransactionFromRequest(&requests[i])
	}

	summary, err := h.client.ImportTransactions(r.Context(), &pb.ImportTransactionsRequest{Transactions: txs, Workers: int32(workers)})
	if err != nil {
		writeRPCError(w, r, err)
		return
	}
	writeImportSummary(w, r, summary)
}

func writeImportSummary(w http.ResponseWriter, r *http.Request, summary *pb.ImportSummary) {
	out := api.ImportSummary{Accepted: summary.Accepted, Rejected: summary.Rejected, Errors: make([]api.ImportError, len(summary.Errors))}
	for i, e := range summary.Errors {
		out.Errors[i] = api.ImportError{Index: e.Index, Error: e.Error}
	}
	writeJSON(w, r, http.StatusOK, out)
}
