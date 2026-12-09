package main

import (
	"context"
	pb "gateway/ledger/v1"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBulkHTTP(t *testing.T) {
	for _, tc := range []struct {
		query   string
		workers int32
	}{
		{"", 4},
		{"?workers=2", 2},
	} {
		h, svc := setup(t)
		svc.importTransactions = func(ctx context.Context, txs []*pb.Transaction, workers int32) (*pb.ImportSummary, error) {
			if workers != tc.workers || len(txs) != 2 || txs[0].Description != "Lunch" || txs[0].Amount != 10 {
				t.Fatalf("unexpected service arguments: %d, %+v", workers, txs)
			}
			return &pb.ImportSummary{Accepted: 1, Rejected: 1, Errors: []*pb.ImportError{{Index: 1, Error: "budget exceeded"}}}, nil
		}
		r := httptest.NewRequest(http.MethodPost, "/api/transactions/bulk"+tc.query, strings.NewReader(`[{"Amount":10,"Description":"Lunch"},{}]`))
		w := httptest.NewRecorder()
		h.importTransactionsHandler(w, r)
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"budget exceeded"}]}` {
			t.Fatalf("unexpected response: %d %s", w.Code, w.Body)
		}
	}
}

func TestBulkBadRequest(t *testing.T) {
	for _, tc := range []struct{ query, body string }{
		{"?workers=0", "[]"}, {"?workers=many", "[]"}, {"?workers=33", "[]"},
		{"", "{}"}, {"", "null"}, {"", "["}, {"", "[] {}"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/transactions/bulk"+tc.query, strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		newHandlers(nil).importTransactionsHandler(w, r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s %s: got %d", tc.query, tc.body, w.Code)
		}
	}
}
