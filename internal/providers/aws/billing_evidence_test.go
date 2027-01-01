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

func syntheticAWSBillingMetrics(amount, unit *string) map[string]types.MetricValue {
	return map[string]types.MetricValue{awsCostMetric: {Amount: amount, Unit: unit}}
}

func queryAWSBillingRows(t *testing.T, results []types.ResultByTime) (billing.CostReport, error) {
	t.Helper()
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	mock := &costExplorerMock{output: &costexplorer.GetCostAndUsageOutput{ResultsByTime: results}}
	report, err := NewCostExplorerBillingClient(mock).GetCost(context.Background(), domain.AnalysisContext{}, billing.CostQuery{Start: start, End: start.Add(24 * time.Hour)})
	if mock.calls != 1 || mock.input == nil || mock.input.NextPageToken != nil {
		t.Fatalf("expected one initial request, calls=%d input=%#v", mock.calls, mock.input)
	}
	return report, err
}

func TestCostExplorerRejectsUnknownBillingAmountsAndCurrency(t *testing.T) {
	usd := aws.String("USD")
	valid := syntheticAWSBillingMetrics(aws.String("12.50"), usd)
	cases := []struct {
		name    string
		metrics map[string]types.MetricValue
		want    string
	}{
		{"missing metric", nil, "lacks AmortizedCost"},
		{"missing amount", syntheticAWSBillingMetrics(nil, usd), "lacks an amount"},
		{"empty amount", syntheticAWSBillingMetrics(aws.String(""), usd), "finite and numeric"},
		{"malformed amount", syntheticAWSBillingMetrics(aws.String("not-a-number"), usd), "finite and numeric"},
		{"NaN", syntheticAWSBillingMetrics(aws.String("NaN"), usd), "finite and numeric"},
		{"infinity", syntheticAWSBillingMetrics(aws.String("+Inf"), usd), "finite and numeric"},
		{"out of range", syntheticAWSBillingMetrics(aws.String("1e309"), usd), "finite and numeric"},
		{"missing unit", syntheticAWSBillingMetrics(aws.String("7.50"), nil), "explicit USD"},
		{"empty unit", syntheticAWSBillingMetrics(aws.String("7.50"), aws.String("")), "explicit USD"},
		{"unsupported currency", syntheticAWSBillingMetrics(aws.String("7.50"), aws.String("EUR")), "explicit USD"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report, err := queryAWSBillingRows(t, []types.ResultByTime{{Groups: []types.Group{{Keys: []string{"EC2"}, Metrics: valid}, {Keys: []string{"S3"}, Metrics: tc.metrics}}}})
			assertIncompleteCostExplorerReport(t, report, err, tc.want, nil)
		})
	}
}

func TestCostExplorerRejectsInvalidUngroupedTotals(t *testing.T) {
	report, err := queryAWSBillingRows(t, []types.ResultByTime{
		{Groups: []types.Group{{Metrics: syntheticAWSBillingMetrics(aws.String("12.50"), aws.String("USD"))}}},
		{Total: syntheticAWSBillingMetrics(aws.String("20"), aws.String("EUR"))},
	})
	assertIncompleteCostExplorerReport(t, report, err, "explicit USD", nil)
}

func TestCostExplorerRejectsBillingTotalOverflow(t *testing.T) {
	huge := syntheticAWSBillingMetrics(aws.String("1.7e308"), aws.String("USD"))
	report, err := queryAWSBillingRows(t, []types.ResultByTime{{Groups: []types.Group{{Metrics: huge}, {Metrics: huge}}}})
	assertIncompleteCostExplorerReport(t, report, err, "total must be finite", nil)
}

func TestCostExplorerPreservesCompleteBillingEvidence(t *testing.T) {
	usd := aws.String("USD")
	m := func(amount string) map[string]types.MetricValue {
		return syntheticAWSBillingMetrics(aws.String(amount), usd)
	}
	cases := []struct {
		name      string
		results   []types.ResultByTime
		amount    float64
		periods   int
		estimated bool
	}{
		{"empty complete period", []types.ResultByTime{{}}, 0, 0, false},
		{"explicit zero", []types.ResultByTime{{Groups: []types.Group{{Keys: []string{"EC2"}, Metrics: m("0")}}}}, 0, 1, false},
		{"signed adjustment", []types.ResultByTime{{Estimated: true, Groups: []types.Group{{Metrics: m("12.50")}, {Metrics: m("-2.50")}}}}, 10, 2, true},
		{"grouped total not double counted", []types.ResultByTime{{Total: m("20"), Groups: []types.Group{{Metrics: m("12.50")}, {Metrics: m("7.50")}}}}, 20, 2, false},
		{"ungrouped total", []types.ResultByTime{{Total: m("20")}}, 20, 1, false},
	}
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	query := billing.CostQuery{Start: start, End: start.Add(24 * time.Hour)}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report, err := queryAWSBillingRows(t, tc.results)
			assertCompleteCostExplorerReport(t, report, err, query, tc.amount, tc.periods, tc.estimated)
			if tc.name == "ungrouped total" && report.Periods[0].Service != "" {
				t.Fatal("total-only response must not invent a service name")
			}
		})
	}
}
