package main

import (
	"errors"
	pb "gateway/ledger/v1"
	"google.golang.org/protobuf/types/known/emptypb"
	"io"
	"net/http"
)

func (h *handlers) importCSV(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		code := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			code = http.StatusRequestEntityTooLarge
		}
		writeJSON(w, r, code, map[string]string{"error": "could not read CSV (maximum 2 MiB)"})
		return
	}
	out, err := h.client.ImportCSV(r.Context(), &pb.TransactionsCSV{Data: data})
	if err != nil {
		writeRPCError(w, r, err)
		return
	}
	writeImportSummary(w, r, out)
}

func (h *handlers) exportCSV(w http.ResponseWriter, r *http.Request) {
	out, err := h.client.ExportCSV(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	w.Write(out.Data)
}
