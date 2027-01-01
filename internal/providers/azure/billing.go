package azure

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/domain"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/costmanagement/armcostmanagement/v3"
)

const (
	azureBillingCurrency = "USD"
	azureCostMetric      = "PreTaxCost"
)

type CostManagementQueryClient interface {
	Usage(
		ctx context.Context,
		scope string,
		parameters armcostmanagement.QueryDefinition,
		options *armcostmanagement.QueryClientUsageOptions,
	) (armcostmanagement.QueryClientUsageResponse, error)
}

type BillingSource struct {
	client CostManagementQueryClient
}

func NewBillingSource(client CostManagementQueryClient) *BillingSource {
	return &BillingSource{client: client}
}

func (s *BillingSource) GetCost(ctx context.Context, query billing.CostQuery) (billing.CostReport, error) {
	return s.GetCostWithContext(ctx, domain.AnalysisContext{}, query)
}

func (s *BillingSource) GetCostWithContext(
	ctx context.Context,
	analysisContext domain.AnalysisContext,
	query billing.CostQuery,
) (billing.CostReport, error) {
	if s == nil || s.client == nil {
		return billing.CostReport{}, fmt.Errorf("Azure Cost Management client is not configured")
	}

	if query.Start.IsZero() {
		return billing.CostReport{}, fmt.Errorf("billing start time must not be zero")
	}

	if query.End.IsZero() {
		return billing.CostReport{}, fmt.Errorf("billing end time must not be zero")
	}

	if !query.End.After(query.Start) {
		return billing.CostReport{}, fmt.Errorf("billing end time must be after start time")
	}

	providerContext := domain.NormalizeAnalysisContext(analysisContext)
	if providerContext.AccountID == "" {
		return billing.CostReport{}, fmt.Errorf(
			"Azure subscription ID must not be empty in analysis context accountId",
		)
	}

	scope := "subscriptions/" + providerContext.AccountID
	parameters := armcostmanagement.QueryDefinition{
		Type: to.Ptr(armcostmanagement.ExportTypeUsage),
		Dataset: &armcostmanagement.QueryDataset{
			Aggregation: map[string]*armcostmanagement.QueryAggregation{
				"totalCost": {
					Name:     to.Ptr(azureCostMetric),
					Function: to.Ptr(armcostmanagement.FunctionTypeSum),
				},
			},
			Granularity: to.Ptr(armcostmanagement.GranularityType("None")),
		},
		Timeframe: to.Ptr(armcostmanagement.TimeframeTypeCustom),
		TimePeriod: &armcostmanagement.QueryTimePeriod{
			From: to.Ptr(query.Start.UTC()),
			To:   to.Ptr(query.End.UTC()),
		},
	}

	if query.Service != "" {
		parameters.Dataset.Filter = &armcostmanagement.QueryFilter{
			Dimensions: &armcostmanagement.QueryComparisonExpression{
				Name:     to.Ptr("ServiceName"),
				Operator: to.Ptr(armcostmanagement.QueryOperatorTypeIn),
				Values:   []*string{to.Ptr(query.Service)},
			},
		}
	}

	response, err := s.client.Usage(ctx, scope, parameters, nil)
	if err != nil {
		return billing.CostReport{}, fmt.Errorf("query Azure Cost Management usage: %w", err)
	}

	return mapAzureCostManagementResponse(response, query.Start.UTC(), query.End.UTC(), query.Service)
}

func mapAzureCostManagementResponse(
	response armcostmanagement.QueryClientUsageResponse,
	start time.Time,
	end time.Time,
	service string,
) (billing.CostReport, error) {
	report := billing.CostReport{
		Provider: domain.CloudProviderAzure, Scope: billing.ScopeAccount, Start: start, End: end, Currency: azureBillingCurrency,
		Periods: []billing.CostPeriod{}, Estimated: false,
	}
	properties := response.QueryResult.Properties
	// The SDK also represents an HTTP 204 response as nil properties.
	if properties == nil {
		return report, nil
	}
	// Do not report a partial page as a complete billing period or issue an additional request.
	if properties.NextLink != nil && *properties.NextLink != "" {
		return billing.CostReport{}, fmt.Errorf("Azure Cost Management returned paginated results; complete billing totals are unavailable")
	}
	if len(properties.Rows) == 0 {
		// Retain the existing zero-period shape when the response identifies its cost column.
		if hasAzureCostColumn(properties.Columns) {
			appendAzureBillingPeriod(&report, service)
		}
		return report, nil
	}
	costIndex, currencyIndex, err := azureBillingColumnIndexes(properties.Columns)
	if err != nil {
		return billing.CostReport{}, err
	}
	total, currency, err := sumAzureBillingRows(properties.Rows, costIndex, currencyIndex)
	if err != nil {
		return billing.CostReport{}, err
	}
	report.Currency = currency
	// Retain the explicit non-USD marker for the billing engine; do not perform currency conversion.
	if currency != azureBillingCurrency {
		return report, nil
	}
	report.TotalUSD = total
	appendAzureBillingPeriod(&report, service)
	return report, nil
}

func appendAzureBillingPeriod(report *billing.CostReport, service string) {
	report.Periods = append(report.Periods, billing.CostPeriod{
		Start: report.Start, End: report.End, Service: service,
		AmountUSD: report.TotalUSD, Unit: azureBillingCurrency, Estimated: report.Estimated,
	})
}

func hasAzureCostColumn(columns []*armcostmanagement.QueryColumn) bool {
	for _, column := range columns {
		if column != nil && column.Name != nil && isAzureCostColumn(*column.Name) {
			return true
		}
	}
	return false
}

func isAzureCostColumn(name string) bool {
	return strings.EqualFold(name, azureCostMetric) || strings.EqualFold(name, "totalCost")
}

func azureBillingColumnIndexes(columns []*armcostmanagement.QueryColumn) (int, int, error) {
	costIndex, currencyIndex := -1, -1
	for index, column := range columns {
		if column == nil || column.Name == nil {
			continue
		}
		switch {
		case isAzureCostColumn(*column.Name):
			if costIndex >= 0 {
				return -1, -1, fmt.Errorf("Azure Cost Management returned ambiguous cost columns")
			}
			costIndex = index
		case strings.EqualFold(*column.Name, "currency"):
			if currencyIndex >= 0 {
				return -1, -1, fmt.Errorf("Azure Cost Management returned ambiguous currency columns")
			}
			currencyIndex = index
		}
	}
	if costIndex < 0 || currencyIndex < 0 {
		return -1, -1, fmt.Errorf("Azure Cost Management billing rows require cost and currency columns")
	}
	return costIndex, currencyIndex, nil
}

func sumAzureBillingRows(rows [][]any, costIndex, currencyIndex int) (float64, string, error) {
	var total float64
	var currency string
	for _, row := range rows {
		amount, rowCurrency, err := readAzureBillingRow(row, costIndex, currencyIndex)
		if err != nil {
			return 0, "", err
		}
		if currency != "" && currency != rowCurrency {
			return 0, "", fmt.Errorf("Azure Cost Management returned mixed billing currencies")
		}
		currency = rowCurrency
		total += amount
		if math.IsNaN(total) || math.IsInf(total, 0) {
			return 0, "", fmt.Errorf("Azure Cost Management total must be finite")
		}
	}
	return total, currency, nil
}

func readAzureBillingRow(row []any, costIndex, currencyIndex int) (float64, string, error) {
	if costIndex >= len(row) || currencyIndex >= len(row) {
		return 0, "", fmt.Errorf("Azure Cost Management returned incomplete billing row")
	}
	amount, ok := azureFloat64(row[costIndex])
	if !ok || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, "", fmt.Errorf("Azure Cost Management billing amount must be finite and numeric")
	}
	currency, ok := row[currencyIndex].(string)
	if !ok || !isAzureCurrencyCode(currency) {
		return 0, "", fmt.Errorf("Azure Cost Management billing row requires a valid currency code")
	}
	return amount, currency, nil
}

func isAzureCurrencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < 'A' || code[i] > 'Z' {
			return false
		}
	}
	return true
}

func azureFloat64(value any) (float64, bool) {
	switch value := value.(type) {
	case float64:
		return value, true
	case float32:
		return float64(value), true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	case int32:
		return float64(value), true
	case uint:
		return float64(value), true
	case uint64:
		return float64(value), true
	case uint32:
		return float64(value), true
	default:
		return 0, false
	}
}

var _ billing.Provider = (*BillingSource)(nil)
var _ billing.ContextAwareProvider = (*BillingSource)(nil)
