package gcp

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/domain"

	"cloud.google.com/go/bigquery"
)

type billingRowsMock struct {
	rows   []GCPBillingRow
	calls  int
	sql    string
	params []bigquery.QueryParameter
}

func (m *billingRowsMock) Query(_ context.Context, sql string, params []bigquery.QueryParameter) ([]GCPBillingRow, error) {
	m.calls++
	m.sql = sql
	m.params = params
	return m.rows, nil
}

func TestBigQueryBillingClient_ShouldMapUSDRows(t *testing.T) {
	mock := &billingRowsMock{rows: []GCPBillingRow{
		{Amount: 100.25, Currency: "USD", Service: "Compute Engine"},
		{Amount: 25.75, Currency: "USD", Service: "Google Kubernetes Engine"},
	}}

	client, err := NewBigQueryBillingClient("billing-project", "finops", "gcp_billing_export_resource_v1", mock)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	result, err := client.GetCostWithContext(context.Background(), domain.AnalysisContext{
		Provider:  domain.CloudProviderGCP,
		AccountID: "workload-project",
	}, billing.CostQuery{Start: start, End: end})
	if err != nil {
		t.Fatal(err)
	}

	if result.TotalUSD != 126 {
		t.Fatalf("expected 126 USD, got %f", result.TotalUSD)
	}
	if result.Scope != billing.ScopeProject {
		t.Fatalf("expected project billing scope, got %q", result.Scope)
	}
	if result.Provider != domain.CloudProviderGCP {
		t.Fatalf("expected GCP provider, got %q", result.Provider)
	}
	if len(result.Periods) != 2 {
		t.Fatalf("expected 2 periods, got %d", len(result.Periods))
	}
	if result.Currency != "USD" || !result.Start.Equal(start) || !result.End.Equal(end) {
		t.Fatalf("unexpected billing currency or interval: %#v", result)
	}
	for i, row := range mock.rows {
		period := result.Periods[i]
		if period.Service != row.Service || period.AmountUSD != row.Amount || period.Unit != "USD" {
			t.Fatalf("unexpected period %d: %#v", i, period)
		}
	}
	if mock.calls != 1 || mock.sql == "" || len(mock.params) != 4 {
		t.Fatal("expected one parameterized billing query")
	}
}

func TestBigQueryBillingClient_ShouldRejectMissingProject(t *testing.T) {
	client, err := NewBigQueryBillingClient("billing-project", "finops", "billing", &billingRowsMock{})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.GetCostWithContext(context.Background(), domain.AnalysisContext{Provider: domain.CloudProviderGCP}, billing.CostQuery{
		Start: time.Now().Add(-time.Hour),
		End:   time.Now(),
	})
	if err == nil {
		t.Fatal("expected project validation error")
	}
}

func TestBigQueryBillingClient_ShouldGroupByActualCurrencyAndService(t *testing.T) {
	mock := &billingRowsMock{}
	query := billingTestQuery("")
	_, err := queryBillingTest(t, mock, query)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		"SUM(CAST(cost AS FLOAT64)) AS amount",
		"COALESCE(currency, '') AS currency",
		"COALESCE(service.description, '') AS service",
		"FROM `billing-project.finops.gcp_billing_export_resource_v1`",
		"WHERE usage_start_time >= @start_time",
		"AND usage_start_time < @end_time",
		"AND project.id = @project_id",
		"AND (@service = '' OR service.description = @service)",
		"GROUP BY COALESCE(currency, ''), COALESCE(service.description, '')",
		"ORDER BY 2, 3",
	} {
		if !strings.Contains(mock.sql, fragment) {
			t.Errorf("missing query fragment %q", fragment)
		}
	}
	if strings.Contains(mock.sql, "ANY_VALUE(") {
		t.Error("billing groups must not select arbitrary service/currency values")
	}
	wantParams := []bigquery.QueryParameter{
		{Name: "start_time", Value: query.Start.UTC()},
		{Name: "end_time", Value: query.End.UTC()},
		{Name: "project_id", Value: "workload-project"},
		{Name: "service", Value: query.Service},
	}
	if !reflect.DeepEqual(mock.params, wantParams) {
		t.Fatalf("unexpected billing query parameters: %#v", mock.params)
	}
}

func TestBigQueryBillingClient_ShouldRejectUnsupportedCurrencies(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows []GCPBillingRow
	}{
		{"USD then EUR", []GCPBillingRow{{Amount: 40, Currency: "USD", Service: "Compute Engine"}, {Amount: 60, Currency: "EUR", Service: "Cloud Storage"}}},
		{"EUR then USD", []GCPBillingRow{{Amount: 60, Currency: "EUR", Service: "Cloud Storage"}, {Amount: 40, Currency: "USD", Service: "Compute Engine"}}},
		{"all EUR", []GCPBillingRow{{Amount: 60, Currency: "EUR", Service: "Cloud Storage"}}},
		{"missing currency", []GCPBillingRow{{Amount: 60, Currency: "", Service: "Cloud Storage"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := queryBillingTest(t, &billingRowsMock{rows: tc.rows}, billingTestQuery(""))
			if err == nil || !strings.Contains(err.Error(), "requires USD currency") || !reflect.DeepEqual(report, billing.CostReport{}) {
				t.Fatalf("expected currency rejection and no partial report, got %#v %v", report, err)
			}
		})
	}
}

func TestBigQueryBillingClient_ShouldPreserveCompleteUSDBilling(t *testing.T) {
	for _, tc := range []struct {
		name         string
		queryService string
		rows         []GCPBillingRow
		wantTotal    float64
		wantServices []string
	}{
		{"no rows", "", nil, 0, nil},
		{"empty rows", "", []GCPBillingRow{}, 0, nil},
		{"unknown service", "", []GCPBillingRow{{Amount: 5, Currency: "USD"}}, 5, []string{""}},
		{"explicit service fallback", "Compute Engine", []GCPBillingRow{{Amount: 5, Currency: "USD"}}, 5, []string{"Compute Engine"}},
		{"signed adjustments", "", []GCPBillingRow{{Amount: 10, Currency: "USD", Service: "Compute Engine"}, {Amount: -2, Currency: "USD", Service: "Compute Engine"}}, 8, []string{"Compute Engine", "Compute Engine"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := billingTestQuery(tc.queryService)
			report, err := queryBillingTest(t, &billingRowsMock{rows: tc.rows}, query)
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteGCPBilling(t, report, query, tc.wantTotal, tc.rows, tc.wantServices)
		})
	}
}

func billingTestQuery(service string) billing.CostQuery {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	return billing.CostQuery{Start: start, End: start.Add(24 * time.Hour), Service: service}
}

func queryBillingTest(t *testing.T, mock *billingRowsMock, query billing.CostQuery) (billing.CostReport, error) {
	t.Helper()
	client, err := NewBigQueryBillingClient("billing-project", "finops", "gcp_billing_export_resource_v1", mock)
	if err != nil {
		t.Fatal(err)
	}
	report, err := client.GetCostWithContext(context.Background(), domain.AnalysisContext{Provider: domain.CloudProviderGCP, AccountID: "workload-project"}, query)
	if mock.calls != 1 {
		t.Fatalf("expected exactly one billing query, got %d", mock.calls)
	}
	return report, err
}

func assertCompleteGCPBilling(t *testing.T, report billing.CostReport, query billing.CostQuery, total float64, rows []GCPBillingRow, services []string) {
	t.Helper()
	if report.Provider != domain.CloudProviderGCP || report.Currency != "USD" || report.TotalUSD != total ||
		!report.Start.Equal(query.Start) || !report.End.Equal(query.End) || len(report.Periods) != len(rows) {
		t.Fatalf("unexpected complete billing report: %#v", report)
	}
	for i, row := range rows {
		period := report.Periods[i]
		if period.Service != services[i] || period.AmountUSD != row.Amount || period.Unit != "USD" ||
			!period.Start.Equal(query.Start) || !period.End.Equal(query.End) || period.Estimated {
			t.Fatalf("unexpected billing period %d: %#v", i, period)
		}
	}
}
