package aws

import (
	"context"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/domain"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer/types"
)

func TestCostExplorerReportUsesActualDateInterval(t *testing.T) {
	day := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name               string
		start, end         time.Time
		from, to           string
		wantStart, wantEnd time.Time
	}{
		{"aligned", day, day.Add(24 * time.Hour), "2026-08-01", "2026-08-02", day, day.Add(24 * time.Hour)},
		{"same-day", day.Add(12 * time.Hour), day.Add(13 * time.Hour), "2026-08-01", "2026-08-02", day, day.Add(24 * time.Hour)},
		{"different-day", day.Add(12 * time.Hour), day.Add(37 * time.Hour), "2026-08-01", "2026-08-02", day, day.Add(24 * time.Hour)},
		{"timezone", day.Add(30 * time.Minute).In(time.FixedZone("UTC-5", -5*3600)), day.Add(90 * time.Minute).In(time.FixedZone("UTC-5", -5*3600)), "2026-08-01", "2026-08-02", day, day.Add(24 * time.Hour)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := &costExplorerMock{output: &costexplorer.GetCostAndUsageOutput{ResultsByTime: []types.ResultByTime{{
				TimePeriod: &types.DateInterval{Start: aws.String(tc.from), End: aws.String(tc.to)},
				Groups:     []types.Group{{Keys: []string{"EC2"}, Metrics: map[string]types.MetricValue{"AmortizedCost": {Amount: aws.String("24"), Unit: aws.String("USD")}}}},
			}}}}
			report, err := NewCostExplorerBillingClient(mock).GetCost(context.Background(), domain.AnalysisContext{}, billing.CostQuery{Start: tc.start, End: tc.end})
			if err != nil {
				t.Fatal(err)
			}
			if mock.input.TimePeriod == nil || aws.ToString(mock.input.TimePeriod.Start) != tc.from || aws.ToString(mock.input.TimePeriod.End) != tc.to {
				t.Fatalf("request interval changed: %+v", mock.input.TimePeriod)
			}
			if !report.Start.Equal(tc.wantStart) || !report.End.Equal(tc.wantEnd) {
				t.Errorf("report interval %s to %s; want %s to %s", report.Start, report.End, tc.wantStart, tc.wantEnd)
			}
			if report.TotalUSD != 24 {
				t.Errorf("raw provider amount = %v; want 24", report.TotalUSD)
			}
		})
	}
}
