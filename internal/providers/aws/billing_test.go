package aws

import (
	"cloud-efficiency-engine/internal/domain"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/billing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer/types"
)

type costExplorerMock struct {
	called bool
	calls  int

	input *costexplorer.GetCostAndUsageInput

	output *costexplorer.GetCostAndUsageOutput

	err error
}

func (m *costExplorerMock) GetCostAndUsage(
	ctx context.Context,
	input *costexplorer.GetCostAndUsageInput,
	optFns ...func(*costexplorer.Options),
) (*costexplorer.GetCostAndUsageOutput, error) {

	m.called = true
	m.calls++

	m.input = input

	return m.output, m.err
}

func TestCostExplorerBillingClient_ShouldReturnCost(
	t *testing.T,
) {

	mock :=
		&costExplorerMock{
			output: &costexplorer.GetCostAndUsageOutput{
				ResultsByTime: []types.ResultByTime{
					{
						Estimated: false,

						TimePeriod: &types.DateInterval{
							Start: aws.String(
								"2026-08-01",
							),

							End: aws.String(
								"2026-08-02",
							),
						},

						Groups: []types.Group{
							{
								Keys: []string{
									"Amazon Elastic Compute Cloud - Compute",
								},

								Metrics: map[string]types.MetricValue{
									"AmortizedCost": {
										Amount: aws.String(
											"12.50",
										),

										Unit: aws.String(
											"USD",
										),
									},
								},
							},
						},
					},
				},
			},
		}

	client :=
		NewCostExplorerBillingClient(
			mock,
		)

	report, err :=
		client.GetCost(
			context.Background(),
			domain.AnalysisContext{},
			billing.CostQuery{
				Start: time.Date(
					2026,
					8,
					1,
					0,
					0,
					0,
					0,
					time.UTC,
				),

				End: time.Date(
					2026,
					8,
					2,
					0,
					0,
					0,
					0,
					time.UTC,
				),
			},
		)

	if err != nil {

		t.Fatalf(
			"expected no error, got %v",
			err,
		)
	}

	if !mock.called {

		t.Fatal(
			"expected Cost Explorer to be called",
		)
	}

	if report.TotalUSD != 12.50 {

		t.Fatalf(
			"expected total 12.50, got %f",
			report.TotalUSD,
		)
	}

	if len(report.Periods) != 1 {

		t.Fatalf(
			"expected 1 period, got %d",
			len(report.Periods),
		)
	}

	if report.Periods[0].Service !=
		"Amazon Elastic Compute Cloud - Compute" {

		t.Fatalf(
			"unexpected service: %s",
			report.Periods[0].Service,
		)
	}
}

func TestCostExplorerBillingClient_ShouldValidateQuery(
	t *testing.T,
) {

	client :=
		NewCostExplorerBillingClient(
			&costExplorerMock{},
		)

	_, err :=
		client.GetCost(
			context.Background(),
			domain.AnalysisContext{},
			billing.CostQuery{},
		)

	if err == nil {

		t.Fatal(
			"expected validation error",
		)
	}
}

func TestCostExplorerRejectsIncompleteBillingWithoutExtraRequests(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	query := billing.CostQuery{Start: start, End: start.Add(24 * time.Hour)}
	providerErr := errors.New("synthetic provider failure")
	populated := func(token *string) *costexplorer.GetCostAndUsageOutput {
		return &costexplorer.GetCostAndUsageOutput{
			NextPageToken: token,
			ResultsByTime: []types.ResultByTime{{
				Estimated:  true,
				TimePeriod: &types.DateInterval{Start: aws.String("2026-08-01"), End: aws.String("2026-08-02")},
				Groups: []types.Group{{
					Keys: []string{"EC2"},
					Metrics: map[string]types.MetricValue{
						"AmortizedCost": {Amount: aws.String("12.50"), Unit: aws.String("USD")},
					},
				}},
			}},
		}
	}
	for _, tc := range []struct {
		name          string
		output        *costexplorer.GetCostAndUsageOutput
		providerErr   error
		wantErr       string
		wantAmount    float64
		wantPeriods   int
		wantEstimated bool
	}{
		{"paginated", populated(aws.String("next-page")), nil, "paginated results", 0, 0, false},
		{"nil response", nil, nil, "no response", 0, 0, false},
		{"provider error", nil, providerErr, "GetCostAndUsage", 0, 0, false},
		{"nil token", populated(nil), nil, "", 12.50, 1, true},
		{"empty token", populated(aws.String("")), nil, "", 12.50, 1, true},
		{"valid empty report", &costexplorer.GetCostAndUsageOutput{}, nil, "", 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := &costExplorerMock{output: tc.output, err: tc.providerErr}
			report, err := NewCostExplorerBillingClient(mock).GetCost(context.Background(), domain.AnalysisContext{}, query)
			if mock.calls != 1 || mock.input == nil || mock.input.NextPageToken != nil {
				t.Fatalf("expected exactly one initial request, got %d, input %#v", mock.calls, mock.input)
			}
			if tc.wantErr != "" {
				assertIncompleteCostExplorerReport(t, report, err, tc.wantErr, tc.providerErr)
				return
			}
			assertCompleteCostExplorerReport(t, report, err, query, tc.wantAmount, tc.wantPeriods, tc.wantEstimated)
		})
	}
}

func assertIncompleteCostExplorerReport(t *testing.T, report billing.CostReport, err error, wantErr string, providerErr error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), wantErr) || !reflect.DeepEqual(report, billing.CostReport{}) {
		t.Fatalf("expected error and no report, got %#v %v", report, err)
	}
	if providerErr != nil && !errors.Is(err, providerErr) {
		t.Fatalf("provider error lost: %v", err)
	}
}

func assertCompleteCostExplorerReport(t *testing.T, report billing.CostReport, err error, query billing.CostQuery, wantAmount float64, wantPeriods int, wantEstimated bool) {
	t.Helper()
	if err != nil || report.TotalUSD != wantAmount || len(report.Periods) != wantPeriods ||
		report.Estimated != wantEstimated || !report.Start.Equal(query.Start) ||
		!report.End.Equal(query.End) || report.Currency != "USD" || report.Provider != domain.CloudProviderAWS {
		t.Fatalf("unexpected complete report %#v: %v", report, err)
	}
}

func TestCostExplorerBillingUsesConfiguredAccountScope(t *testing.T) {
	const accountID = "123456789012"
	const service = "Amazon Elastic Compute Cloud - Compute"
	accountFilter := types.Expression{Dimensions: &types.DimensionValues{Key: types.DimensionLinkedAccount, Values: []string{accountID}}}
	serviceFilter := types.Expression{Dimensions: &types.DimensionValues{Key: types.DimensionService, Values: []string{service}}}
	cases := []struct {
		name, account, service string
		want                   *types.Expression
	}{
		{"legacy unscoped", "", "", nil},
		{"service only", "", service, &serviceFilter},
		{"account only", accountID, "", &accountFilter},
		{"account and service", accountID, service, &types.Expression{And: []types.Expression{accountFilter, serviceFilter}}},
	}
	start := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock := &costExplorerMock{output: &costexplorer.GetCostAndUsageOutput{ResultsByTime: []types.ResultByTime{{TimePeriod: &types.DateInterval{Start: aws.String("2026-08-01"), End: aws.String("2026-08-02")}, Groups: []types.Group{{Keys: []string{"EC2"}, Metrics: map[string]types.MetricValue{"AmortizedCost": {Amount: aws.String("12.50"), Unit: aws.String("USD")}}}}}}}}
			source := NewBillingSource(NewCostExplorerBillingClient(mock))
			report, err := source.GetCostWithContext(context.Background(), domain.AnalysisContext{Provider: domain.CloudProviderAWS, AccountID: tc.account, Region: "us-west-2", ClusterName: "synthetic-cluster"}, billing.CostQuery{Start: start, End: start.Add(time.Hour), Service: tc.service})
			if err != nil || report.TotalUSD != 12.50 {
				t.Fatalf("unexpected report %#v / %v", report, err)
			}
			wantScope := billing.ScopeCredentialVisible
			if tc.account != "" {
				wantScope = billing.ScopeAccount
			}
			if report.Scope != wantScope {
				t.Fatalf("billing scope = %q, want %q", report.Scope, wantScope)
			}
			want := &costexplorer.GetCostAndUsageInput{TimePeriod: &types.DateInterval{Start: aws.String("2026-08-01"), End: aws.String("2026-08-02")}, Granularity: types.GranularityDaily, Metrics: []string{"AmortizedCost"}, GroupBy: []types.GroupDefinition{{Type: types.GroupDefinitionTypeDimension, Key: aws.String("SERVICE")}}, Filter: tc.want}
			if mock.calls != 1 || !reflect.DeepEqual(mock.input, want) {
				t.Fatalf("expected exactly one scoped query: calls=%d got %#v want %#v", mock.calls, mock.input, want)
			}
		})
	}
}
