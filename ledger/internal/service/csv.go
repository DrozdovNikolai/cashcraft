package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"ledger/internal/domain"
	"slices"
	"strconv"
	"strings"
)

var csvHeader = []string{"amount", "category", "description", "date"}

func (s *ledgerService) ExportCSV(ctx context.Context) ([]byte, error) {
	txs, err := s.ListTransactions(ctx)
	if err != nil {
		return nil, err
	}
	var data bytes.Buffer
	w := csv.NewWriter(&data)
	if err := w.Write(csvHeader); err != nil {
		return nil, err
	}
	for _, tx := range txs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := w.Write([]string{strconv.FormatFloat(tx.Amount, 'f', 2, 64), tx.Category, tx.Description, tx.Date}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return data.Bytes(), w.Error()
}

func (s *ledgerService) ImportCSV(ctx context.Context, data []byte) (ImportSummary, error) {
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\uFEFF"))))
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, csvHeader) {
		return ImportSummary{}, &ValidationError{Message: "expected CSV header: amount,category,description,date"}
	}
	var transactions []domain.Transaction
	var indices []int
	var rejected []ImportError
	for index := 0; ; index++ {
		if err := ctx.Err(); err != nil {
			return ImportSummary{}, err
		}
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if errors.Is(err, csv.ErrFieldCount) {
			rejected = append(rejected, ImportError{Index: index, Error: "expected four CSV fields"})
			continue
		}
		if err != nil {
			return ImportSummary{}, &ValidationError{Message: err.Error()}
		}
		amount, err := strconv.ParseFloat(strings.TrimSpace(row[0]), 64)
		if err != nil {
			rejected = append(rejected, ImportError{Index: index, Error: "invalid amount"})
			continue
		}
		transactions = append(transactions, domain.Transaction{Amount: amount, Category: row[1], Description: row[2], Date: row[3]})
		indices = append(indices, index)
	}
	summary, err := s.ImportTransactions(ctx, transactions, 1)
	for i := range summary.Errors {
		summary.Errors[i].Index = indices[summary.Errors[i].Index]
	}
	summary.Errors = append(summary.Errors, rejected...)
	summary.Rejected += int64(len(rejected))
	return summary, err
}
