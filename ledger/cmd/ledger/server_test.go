package main

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "ledger/ledger/v1"
	"testing"
)

func TestReportInvalidRange(t *testing.T) {
	for _, span := range [][2]string{{"", "2026-11-01"}, {"2026-02-30", "2026-03-01"}, {"2026-11-02", "2026-11-01"}} {
		_, err := (&server{}).GetReportSummary(t.Context(), &pb.ReportSummaryRequest{From: span[0], To: span[1]})
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("range %v: got %v", span, err)
		}
	}
}
