package azure

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/domain"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/costmanagement/armcostmanagement/v3"
)

type billingQueryMock struct {
	calls int

	scope string

	parameters armcostmanagement.QueryDefinition

	response armcostmanagement.QueryClientUsageResponse
}

func (m *billingQueryMock) Usage(
	ctx context.Context,
	scope string,
	parameters armcostmanagement.QueryDefinition,
	options *armcostmanagement.QueryClientUsageOptions,
) (armcostmanagement.QueryClientUsageResponse, error) {

	m.calls++
	m.scope = scope
	m.parameters = parameters

	return m.response, nil
}

func TestBillingSource_ShouldMapCostManagementResponse(t *testing.T) {

	mock := &billingQueryMock{
		response: armcostmanagement.QueryClientUsageResponse{
			QueryResult: armcostmanagement.QueryResult{
				Properties: &armcostmanagement.QueryProperties{
					Columns: []*armcostmanagement.QueryColumn{
						{Name: to.Ptr("totalCost")},
						{Name: to.Ptr("Currency")},
					},
					Rows: [][]any{
						{100.25, "USD"},
						{25.75, "USD"},
					},
				},
			},
		},
	}

	source := NewBillingSource(mock)

	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	result, err := source.GetCostWithContext(
		context.Background(),
		domain.AnalysisContext{
			Provider:  domain.CloudProviderAzure,
			AccountID: "subscription-123",
		},
		billing.CostQuery{
			Start:   start,
			End:     end,
			Service: "Azure Kubernetes Service",
		},
	)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.Scope != billing.ScopeAccount {
		t.Fatalf("expected account billing scope, got %q", result.Scope)
	}

	if mock.calls != 1 {
		t.Fatalf("expected one Usage call, got %d", mock.calls)
	}

	if mock.scope != "subscriptions/subscription-123" {
		t.Fatalf("unexpected scope: %s", mock.scope)
	}

	if result.Provider != domain.CloudProviderAzure {
		t.Fatalf("expected Azure provider, got %q", result.Provider)
	}

	if result.Currency != "USD" {
		t.Fatalf("expected USD currency, got %q", result.Currency)
	}

	if result.TotalUSD != 126.0 {
		t.Fatalf("expected total cost 126, got %f", result.TotalUSD)
	}

	if len(result.Periods) != 1 {
		t.Fatalf("expected one period, got %d", len(result.Periods))
	}

	if result.Periods[0].Service != "Azure Kubernetes Service" {
		t.Fatalf("unexpected service: %q", result.Periods[0].Service)
	}
}

func TestBillingSource_ShouldValidateSubscriptionContext(t *testing.T) {

	source := NewBillingSource(&billingQueryMock{})

	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	_, err := source.GetCostWithContext(
		context.Background(),
		domain.AnalysisContext{
			Provider: domain.CloudProviderAzure,
		},
		billing.CostQuery{
			Start: start,
			End:   end,
		},
	)

	if err == nil {
		t.Fatal("expected missing subscription validation error")
	}
}

func TestBillingSource_ShouldRejectNonUSD(t *testing.T) {

	mock := &billingQueryMock{
		response: armcostmanagement.QueryClientUsageResponse{
			QueryResult: armcostmanagement.QueryResult{
				Properties: &armcostmanagement.QueryProperties{
					Columns: []*armcostmanagement.QueryColumn{
						{Name: to.Ptr("totalCost")},
						{Name: to.Ptr("Currency")},
					},
					Rows: [][]any{
						{100.0, "EUR"},
					},
				},
			},
		},
	}

	source := NewBillingSource(mock)

	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	result, err := source.GetCostWithContext(
		context.Background(),
		domain.AnalysisContext{
			Provider:  domain.CloudProviderAzure,
			AccountID: "subscription-123",
		},
		billing.CostQuery{
			Start: start,
			End:   end,
		},
	)

	if err != nil {
		t.Fatalf("expected no transport error, got %v", err)
	}

	if result.Currency != "EUR" {
		t.Fatalf("expected EUR currency, got %q", result.Currency)
	}

	if result.TotalUSD != 0 {
		t.Fatalf("expected USD total to remain zero for non-USD billing, got %f", result.TotalUSD)
	}
}

func TestAzureFloat64_ShouldConvertNumbers(t *testing.T) {

	values := []any{
		float64(1.5),
		float32(2.5),
		int(3),
		int32(4),
		int64(5),
		uint(6),
		uint32(7),
		uint64(8),
	}

	for _, value := range values {
		if _, ok := azureFloat64(value); !ok {
			t.Fatalf("expected numeric value %T to convert", value)
		}
	}
}

func TestBillingSourceRejectsIncompleteAzureResponses(t *testing.T) {
	cols := func(names ...string) []*armcostmanagement.QueryColumn {
		result := make([]*armcostmanagement.QueryColumn, 0, len(names))
		for _, name := range names {
			result = append(result, &armcostmanagement.QueryColumn{Name: to.Ptr(name)})
		}
		return result
	}
	standard := cols("totalCost", "Currency")
	cases := []struct {
		name    string
		columns []*armcostmanagement.QueryColumn
		rows    [][]any
		next    *string
		want    string
	}{
		{"pagination", standard, [][]any{{12.5, "USD"}}, to.Ptr("https://example.invalid/next"), "paginated"},
		{"pagination no rows", nil, nil, to.Ptr("https://example.invalid/next"), "paginated"},
		{"missing cost", cols("Currency"), [][]any{{"USD"}}, nil, "cost and currency"},
		{"missing currency", cols("totalCost"), [][]any{{12.5}}, nil, "cost and currency"},
		{"duplicate cost", cols("totalCost", "PreTaxCost", "Currency"), [][]any{{12.5, 12.5, "USD"}}, nil, "ambiguous cost"},
		{"duplicate currency", cols("totalCost", "Currency", "currency"), [][]any{{12.5, "USD", "USD"}}, nil, "ambiguous currency"},
		{"truncated second row", standard, [][]any{{12.5, "USD"}, {7.5}}, nil, "incomplete billing row"},
		{"invalid amount", standard, [][]any{{12.5, "USD"}, {"bad", "USD"}}, nil, "finite and numeric"},
		{"nonfinite amount", standard, [][]any{{math.NaN(), "USD"}}, nil, "finite and numeric"},
		{"infinite amount", standard, [][]any{{math.Inf(1), "USD"}}, nil, "finite and numeric"},
		{"overflow sum", standard, [][]any{{math.MaxFloat64, "USD"}, {math.MaxFloat64, "USD"}}, nil, "total must be finite"},
		{"missing currency value", standard, [][]any{{12.5, nil}}, nil, "valid currency code"},
		{"blank currency value", standard, [][]any{{12.5, ""}}, nil, "valid currency code"},
		{"invalid currency code", standard, [][]any{{12.5, "USD "}}, nil, "valid currency code"},
		{"nonstring currency", standard, [][]any{{12.5, 123}}, nil, "valid currency code"},
		{"mixed currencies", standard, [][]any{{12.5, "USD"}, {7.5, "EUR"}}, nil, "mixed billing currencies"},
		{"reverse mixed currencies", standard, [][]any{{12.5, "EUR"}, {7.5, "USD"}}, nil, "mixed billing currencies"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			props := &armcostmanagement.QueryProperties{Columns: tc.columns, Rows: tc.rows, NextLink: tc.next}
			report, err := queryAzureBillingFixture(t, props)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !reflect.DeepEqual(report, billing.CostReport{}) {
				t.Fatalf("expected no report and %q, got %#v / %v", tc.want, report, err)
			}
		})
	}
}
func TestBillingSourceCompleteAzureControls(t *testing.T) {
	columns := []*armcostmanagement.QueryColumn{{Name: to.Ptr("Currency")}, {Name: to.Ptr("PreTaxCost")}}
	for _, tc := range []struct {
		name    string
		props   *armcostmanagement.QueryProperties
		amount  float64
		periods int
	}{
		{"no content", nil, 0, 0},
		{"empty without columns", &armcostmanagement.QueryProperties{}, 0, 0},
		{"complete empty response", &armcostmanagement.QueryProperties{Columns: columns}, 0, 1},
		{"known zero", &armcostmanagement.QueryProperties{Columns: columns, Rows: [][]any{{"USD", 0.0}}}, 0, 1},
		{"signed adjustment", &armcostmanagement.QueryProperties{Columns: columns, Rows: [][]any{{"USD", 100.25}, {"USD", -25.75}}, NextLink: to.Ptr("")}, 74.50, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := queryAzureBillingFixture(t, tc.props)
			if err != nil || report.TotalUSD != tc.amount || len(report.Periods) != tc.periods || report.Currency != "USD" || report.Provider != domain.CloudProviderAzure {
				t.Fatalf("unexpected complete report %#v, %v", report, err)
			}
		})
	}
}
func queryAzureBillingFixture(t *testing.T, props *armcostmanagement.QueryProperties) (billing.CostReport, error) {
	t.Helper()
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	mock := &billingQueryMock{response: armcostmanagement.QueryClientUsageResponse{QueryResult: armcostmanagement.QueryResult{Properties: props}}}
	report, err := NewBillingSource(mock).GetCostWithContext(context.Background(), domain.AnalysisContext{Provider: domain.CloudProviderAzure, AccountID: "synthetic-subscription"}, billing.CostQuery{Start: start, End: start.Add(24 * time.Hour), Service: "synthetic-service"})
	if mock.calls != 1 || mock.scope != "subscriptions/synthetic-subscription" {
		t.Fatalf("unexpected query: count=%d scope=%q", mock.calls, mock.scope)
	}
	return report, err
}
