package aws

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/domain"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer/types"
)

const (
	awsBillingCurrency = "USD"

	awsCostMetric = "AmortizedCost"

	awsServiceDimension = types.DimensionService

	awsServiceGroup = types.GroupDefinitionTypeDimension

	awsCostGranularity = types.GranularityDaily
)

type BillingSource struct {
	client BillingClient
}

func NewBillingSource(
	client BillingClient,
) *BillingSource {

	return &BillingSource{
		client: client,
	}
}

func (s *BillingSource) GetCost(
	ctx context.Context,
	query billing.CostQuery,
) (billing.CostReport, error) {

	return s.GetCostWithContext(
		ctx,
		domain.AnalysisContext{},
		query,
	)
}

func (s *BillingSource) GetCostWithContext(
	ctx context.Context,
	analysisContext domain.AnalysisContext,
	query billing.CostQuery,
) (billing.CostReport, error) {

	if s.client == nil {

		return billing.CostReport{},
			fmt.Errorf(
				"AWS billing client is not configured",
			)
	}

	if query.Start.IsZero() {

		return billing.CostReport{},
			fmt.Errorf(
				"billing start time must not be zero",
			)
	}

	if query.End.IsZero() {

		return billing.CostReport{},
			fmt.Errorf(
				"billing end time must not be zero",
			)
	}

	if !query.End.After(
		query.Start,
	) {

		return billing.CostReport{},
			fmt.Errorf(
				"billing end time must be after start time",
			)
	}

	return s.client.GetCost(
		ctx,
		analysisContext,
		query,
	)
}

type CostExplorerBillingClient struct {
	client CostExplorerAPI
}

func NewCostExplorerBillingClient(
	client CostExplorerAPI,
) *CostExplorerBillingClient {

	return &CostExplorerBillingClient{
		client: client,
	}
}

func (c *CostExplorerBillingClient) GetCost(
	ctx context.Context,
	analysisContext domain.AnalysisContext,
	query billing.CostQuery,
) (billing.CostReport, error) {

	if c.client == nil {

		return billing.CostReport{},
			fmt.Errorf(
				"AWS Cost Explorer client is not configured",
			)
	}

	if query.Start.IsZero() {

		return billing.CostReport{},
			fmt.Errorf(
				"billing start time must not be zero",
			)
	}

	if query.End.IsZero() {

		return billing.CostReport{},
			fmt.Errorf(
				"billing end time must not be zero",
			)
	}

	if !query.End.After(
		query.Start,
	) {

		return billing.CostReport{},
			fmt.Errorf(
				"billing end time must be after start time",
			)
	}

	// Cost Explorer accepts UTC dates (start inclusive, end exclusive), not
	// timestamps. Preserve the selected date interval in the report so daily
	// billing is never divided by a partial-day analysis window. The requested
	// AWS dates remain unchanged, including the existing same-day fallback.
	start := query.Start.UTC().Truncate(24 * time.Hour)
	end := query.End.UTC().Truncate(24 * time.Hour)
	if start.Equal(end) {
		end = end.Add(24 * time.Hour)
	}

	startDate := start.Format(time.DateOnly)
	endDate := end.Format(time.DateOnly)

	input :=
		&costexplorer.GetCostAndUsageInput{
			TimePeriod: &types.DateInterval{
				Start: aws.String(
					startDate,
				),

				End: aws.String(
					endDate,
				),
			},

			Granularity: awsCostGranularity,

			Metrics: []string{
				awsCostMetric,
			},

			GroupBy: []types.GroupDefinition{
				{
					Type: awsServiceGroup,

					Key: aws.String(
						"SERVICE",
					),
				},
			},
		}

	input.Filter = awsBillingScopeFilter(analysisContext.AccountID, query.Service)

	output, err :=
		c.client.GetCostAndUsage(
			ctx,
			input,
		)

	if err != nil {

		return billing.CostReport{},
			fmt.Errorf(
				"AWS Cost Explorer GetCostAndUsage: %w",
				err,
			)
	}

	// Each additional Cost Explorer page is a separate metered request.
	// Never present a partial response as the complete billing period.
	if output == nil {
		return billing.CostReport{}, fmt.Errorf("AWS Cost Explorer returned no response")
	}
	if aws.ToString(output.NextPageToken) != "" {
		return billing.CostReport{}, fmt.Errorf("AWS Cost Explorer returned paginated results; complete billing totals are unavailable")
	}

	report, err := mapCostExplorerResponse(output, start, end)
	if err != nil {
		return billing.CostReport{}, err
	}
	report.Scope = billing.ScopeCredentialVisible
	if analysisContext.AccountID != "" {
		report.Scope = billing.ScopeAccount
	}
	return report, nil
}

func awsBillingScopeFilter(accountID, service string) *types.Expression {
	filters := make([]types.Expression, 0, 2)
	if accountID != "" {
		filters = append(filters, types.Expression{
			Dimensions: &types.DimensionValues{Key: types.DimensionLinkedAccount, Values: []string{accountID}},
		})
	}
	if service != "" {
		filters = append(filters, types.Expression{
			Dimensions: &types.DimensionValues{Key: awsServiceDimension, Values: []string{service}},
		})
	}
	switch len(filters) {
	case 0:
		return nil
	case 1:
		return &filters[0]
	default:
		return &types.Expression{And: filters}
	}
}

func mapCostExplorerResponse(output *costexplorer.GetCostAndUsageOutput, start, end time.Time) (billing.CostReport, error) {
	report := billing.CostReport{
		Provider: domain.CloudProviderAWS,
		Start:    start,
		End:      end,
		Currency: awsBillingCurrency,
		Periods:  make([]billing.CostPeriod, 0),
	}
	if output == nil {
		return billing.CostReport{}, fmt.Errorf("AWS Cost Explorer returned no response")
	}
	for _, result := range output.ResultsByTime {
		periods, err := mapCostExplorerPeriods(result, start, end)
		if err != nil {
			return billing.CostReport{}, err
		}
		for _, period := range periods {
			report.TotalUSD += period.AmountUSD
			if math.IsInf(report.TotalUSD, 0) || math.IsNaN(report.TotalUSD) {
				return billing.CostReport{}, fmt.Errorf("AWS Cost Explorer billing total must be finite")
			}
		}
		report.Estimated = report.Estimated || result.Estimated
		report.Periods = append(report.Periods, periods...)
	}
	return report, nil
}

func mapCostExplorerPeriods(result types.ResultByTime, start, end time.Time) ([]billing.CostPeriod, error) {
	groups := result.Groups
	// Total is the aggregate of a grouped result, not an additional charge.
	// Use it only when no groups were returned; do not invent a service name.
	if len(groups) == 0 && len(result.Total) > 0 {
		groups = []types.Group{{Metrics: result.Total}}
	}
	if result.TimePeriod != nil {
		start = costExplorerDateOrDefault(result.TimePeriod.Start, start)
		end = costExplorerDateOrDefault(result.TimePeriod.End, end)
	}
	periods := make([]billing.CostPeriod, 0, len(groups))
	for _, group := range groups {
		amount, err := costExplorerUSD(group.Metrics)
		if err != nil {
			return nil, err
		}
		service := ""
		if len(group.Keys) > 0 {
			service = group.Keys[0]
		}
		periods = append(periods, billing.CostPeriod{
			Start:     start,
			End:       end,
			Service:   service,
			AmountUSD: amount,
			Unit:      awsBillingCurrency,
			Estimated: result.Estimated,
		})
	}
	return periods, nil
}

func costExplorerDateOrDefault(value *string, fallback time.Time) time.Time {
	if value == nil {
		return fallback
	}
	parsed, err := time.Parse(time.DateOnly, *value)
	if err != nil {
		return fallback
	}
	return parsed.UTC()
}

func costExplorerUSD(metrics map[string]types.MetricValue) (float64, error) {
	metric, ok := metrics[awsCostMetric]
	if !ok {
		return 0, fmt.Errorf("AWS Cost Explorer billing row lacks AmortizedCost")
	}
	if aws.ToString(metric.Unit) != awsBillingCurrency {
		return 0, fmt.Errorf("AWS Cost Explorer billing row requires explicit USD currency")
	}
	if metric.Amount == nil {
		return 0, fmt.Errorf("AWS Cost Explorer billing row lacks an amount")
	}
	amount, err := strconv.ParseFloat(*metric.Amount, 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, fmt.Errorf("AWS Cost Explorer billing amount must be finite and numeric")
	}
	return amount, nil
}
