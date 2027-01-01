package analysis

import (
	"cloud-efficiency-engine/internal/analysis/capacity"
	"context"
	"fmt"
	"math"
	"time"

	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/analysis/resolver"
	"cloud-efficiency-engine/internal/analysis/rules"
	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/metrics"
	"cloud-efficiency-engine/internal/pricing"
	providerregistry "cloud-efficiency-engine/internal/providers"
)

type Engine struct {
	provider metrics.Provider

	historicalProvider metrics.HistoricalProvider

	pricingProvider pricing.Provider

	providerRegistry *providerregistry.Registry

	rules []rules.Rule

	optimizer *optimizer.Engine

	resolver *resolver.Resolver

	costCalculator *cost.Calculator

	costAttributor *cost.CostAttributor
}

func NewEngine(
	provider metrics.Provider,
	historicalProvider metrics.HistoricalProvider,
	pricingProvider pricing.Provider,
	rules []rules.Rule,
	optimizationPolicy optimizer.OptimizationPolicy,
	recommendationResolver *resolver.Resolver,
	costCalculator *cost.Calculator,
) *Engine {

	if recommendationResolver == nil {

		recommendationResolver =
			resolver.NewResolver()
	}

	return &Engine{
		provider: provider,

		historicalProvider: historicalProvider,

		pricingProvider: pricingProvider,

		rules: rules,

		optimizer: optimizer.NewEngine(
			optimizationPolicy,
		),

		resolver: recommendationResolver,

		costCalculator: costCalculator,

		costAttributor: cost.NewCostAttributor(),
	}
}

func NewEngineWithRegistry(
	providerRegistry *providerregistry.Registry,
	rules []rules.Rule,
	optimizationPolicy optimizer.OptimizationPolicy,
	recommendationResolver *resolver.Resolver,
	costCalculator *cost.Calculator,
) *Engine {

	if recommendationResolver == nil {

		recommendationResolver =
			resolver.NewResolver()
	}

	return &Engine{
		providerRegistry: providerRegistry,

		rules: rules,

		optimizer: optimizer.NewEngine(
			optimizationPolicy,
		),

		resolver: recommendationResolver,

		costCalculator: costCalculator,

		costAttributor: cost.NewCostAttributor(),
	}
}

func (e *Engine) Analyze(
	ctx context.Context,
	options AnalysisOptions,
) (*AnalysisReport, error) {

	analysisContext :=
		domain.NormalizeAnalysisContext(
			options.Context,
		)

	var (
		metricsProvider    metrics.Provider
		historicalProvider metrics.HistoricalProvider
		pricingProvider    pricing.Provider
		billingProvider    billing.Provider
		capacityProvider   capacity.Provider
	)

	if e.providerRegistry != nil {

		bundle, err :=
			e.providerRegistry.Resolve(
				ctx,
				analysisContext,
			)

		if err != nil {
			return nil, err
		}

		metricsProvider =
			bundle.MetricsProvider

		historicalProvider =
			bundle.HistoricalProvider

		pricingProvider =
			bundle.PricingProvider

		billingProvider =
			bundle.BillingProvider

		capacityProvider =
			bundle.CapacityProvider

	} else {

		metricsProvider =
			e.provider

		historicalProvider =
			e.historicalProvider

		pricingProvider =
			e.pricingProvider
	}

	workloads, err :=
		e.getWorkloads(
			ctx,
			analysisContext,
			options,
			metricsProvider,
		)

	if err != nil {
		return nil, err
	}

	histories :=
		make(
			[]domain.WorkloadHistory,
			0,
		)

	if historicalProvider != nil {

		histories, err =
			e.getWorkloadHistory(
				ctx,
				analysisContext,
				options,
				historicalProvider,
			)

		if err != nil {
			return nil, err
		}
	}

	var prices pricing.ResourcePricing

	if pricingProvider != nil {

		prices, err =
			e.getPricing(
				ctx,
				analysisContext,
				pricingProvider,
			)

		if err != nil {
			return nil, err
		}
	}

	var actualCost *billing.CostReport

	if billingProvider != nil {

		costReport, billingErr :=
			e.getBillingCost(
				ctx,
				analysisContext,
				options,
				billingProvider,
			)

		if billingErr != nil {
			return nil, billingErr
		}

		actualCost =
			&costReport
	}

	report :=
		&AnalysisReport{
			GeneratedAt: time.Now().UTC(),

			Context: analysisContext,

			Namespace: options.Namespace,

			Billing: actualCost,

			Workloads: make(
				[]WorkloadAnalysis,
				0,
				len(workloads),
			),

			NamespaceBreakdown: make(
				[]NamespaceCostBreakdown,
				0,
			),
		}

	for _, workload := range workloads {

		workloadAnalysis :=
			e.analyzeWorkload(
				workload,
				histories,
				prices,
			)

		report.Workloads =
			append(
				report.Workloads,
				workloadAnalysis,
			)
	}

	e.calculateSummary(
		report,
	)

	if err := e.calculateBillingSummary(report); err != nil {
		return nil, err
	}

	if capacityProvider != nil &&
		actualCost != nil &&
		e.costAttributor != nil {

		attribution, attributionErr :=
			e.calculateAttribution(
				ctx,
				analysisContext,
				workloads,
				actualCost,
				capacityProvider,
			)

		if attributionErr != nil {
			return nil, attributionErr
		}

		report.Attribution =
			&attribution
	}

	report.NamespaceBreakdown =
		buildNamespaceCostBreakdown(
			report.Workloads,
		)

	return report, nil
}

func (e *Engine) calculateAttribution(
	ctx context.Context,
	analysisContext domain.AnalysisContext,
	workloads []domain.WorkloadMetrics,
	actualCost *billing.CostReport,
	provider capacity.Provider,
) (cost.AttributionReport, error) {

	cluster, err :=
		provider.GetCapacity(
			ctx,
			analysisContext,
		)

	if err != nil {
		return cost.AttributionReport{},
			err
	}

	monthlyCost, err :=
		cost.MonthlyizeCost(
			actualCost.TotalUSD,
			actualCost.Start,
			actualCost.End,
		)

	if err != nil {

		return cost.AttributionReport{},
			err
	}

	basis := cost.CostBasisUnavailable
	switch {
	case actualCost.Scope == billing.ScopeCluster:
		cluster.MonthlyCostUSD = monthlyCost
		basis = cost.CostBasisClusterBilling
	case cluster.MonthlyCostUSD > 0:
		// Use an independently supplied cluster price, not the wider bill.
		basis = cost.CostBasisClusterPrice
	}
	attribution, err := e.costAttributor.Attribute(workloads, cluster)
	if err != nil {
		return cost.AttributionReport{}, err
	}
	attribution.CostBasis = basis
	return attribution, nil
}

func (e *Engine) getWorkloads(
	ctx context.Context,
	analysisContext domain.AnalysisContext,
	options AnalysisOptions,
	provider metrics.Provider,
) ([]domain.WorkloadMetrics, error) {

	contextAwareProvider, ok :=
		provider.(metrics.ContextAwareProvider)

	if ok {

		return contextAwareProvider.
			GetWorkloadsWithContext(
				ctx,
				analysisContext,
				options.Namespace,
			)
	}

	return provider.GetWorkloads(
		ctx,
		options.Namespace,
	)
}

func (e *Engine) getWorkloadHistory(
	ctx context.Context,
	analysisContext domain.AnalysisContext,
	options AnalysisOptions,
	provider metrics.HistoricalProvider,
) ([]domain.WorkloadHistory, error) {

	contextAwareProvider, ok :=
		provider.(metrics.ContextAwareHistoricalProvider)

	if ok {

		return contextAwareProvider.
			GetWorkloadHistoryWithContext(
				ctx,
				analysisContext,
				options.Namespace,
				options.Start,
				options.End,
				options.Step,
			)
	}

	return provider.
		GetWorkloadHistory(
			ctx,
			options.Namespace,
			options.Start,
			options.End,
			options.Step,
		)
}

func (e *Engine) getPricing(
	ctx context.Context,
	analysisContext domain.AnalysisContext,
	provider pricing.Provider,
) (pricing.ResourcePricing, error) {

	contextAwareProvider, ok :=
		provider.(pricing.ContextAwareProvider)

	if ok {

		return contextAwareProvider.
			GetPricingWithContext(
				ctx,
				analysisContext,
			)
	}

	return provider.GetPricing(
		ctx,
	)
}

func (e *Engine) analyzeWorkload(
	workload domain.WorkloadMetrics,
	histories []domain.WorkloadHistory,
	prices pricing.ResourcePricing,
) WorkloadAnalysis {

	result :=
		WorkloadAnalysis{
			Workload: workload,

			Status: WorkloadAnalysisStatusInsufficientData,

			Recommendations: make(
				[]domain.Recommendation,
				0,
			),
		}

	var history *domain.WorkloadHistory

	if len(histories) > 0 {

		matchedHistory, err :=
			MatchHistory(
				workload,
				histories,
			)

		if err == nil {

			history =
				matchedHistory

			result.History =
				matchedHistory
		}
	}

	recommendations :=
		make(
			[]domain.Recommendation,
			0,
		)

	// Successful, sufficiently sampled historical decisions are authoritative for
	// their own resource, including an explicit decision not to reduce it.
	historical, cpuTrusted, memoryTrusted := e.historicalRecommendations(workload, history)

	for _, rule := range e.rules {
		recommendation := rule.Evaluate(workload)
		if recommendation == nil {
			continue
		}
		if (cpuTrusted && recommendation.Rule == "CPU_OVERPROVISIONING") ||
			(memoryTrusted && recommendation.Rule == "MEMORY_OVERPROVISIONING") {
			continue
		}
		recommendations = append(recommendations, *recommendation)
	}
	recommendations = append(recommendations, historical...)

	if e.resolver != nil {

		recommendations =
			e.resolver.Resolve(
				recommendations,
			)
	}

	if e.costCalculator != nil {
		recommendations =
			e.costCalculator.EnrichRecommendations(
				workload,
				recommendations,
				prices,
			)
	}

	result.Recommendations =
		recommendations

	if e.costCalculator != nil {

		estimate :=
			e.costCalculator.Estimate(
				workload,
				recommendations,
				prices,
			)

		result.Cost =
			&estimate
	}

	if cpuTrusted || memoryTrusted {

		result.Status =
			WorkloadAnalysisStatusAnalyzed
	}

	return result
}

// Trust is per resource. A successful optimization with a nil result means
// the available evidence supports no reduction, not that the evidence is absent.
func (e *Engine) historicalRecommendations(workload domain.WorkloadMetrics, history *domain.WorkloadHistory) ([]domain.Recommendation, bool, bool) {
	if history == nil || e.optimizer == nil {
		return nil, false, false
	}
	var recommendations []domain.Recommendation
	cpu, cpuErr := e.optimizer.OptimizeCPU(workload, *history)
	memory, memoryErr := e.optimizer.OptimizeMemory(workload, *history)
	if cpuErr == nil && cpu != nil {
		recommendations = append(recommendations, *optimizer.ToCPURecommendation(workload, cpu))
	}
	if memoryErr == nil && memory != nil {
		recommendations = append(recommendations, *optimizer.ToMemoryRecommendation(workload, memory))
	}
	return recommendations,
		cpuErr == nil && e.optimizer.HasSufficientSamples(len(history.CPUUsageMillicores)),
		memoryErr == nil && e.optimizer.HasSufficientSamples(len(history.MemoryUsageBytes))
}

func (e *Engine) calculateSummary(
	report *AnalysisReport,
) {

	report.Summary.TotalWorkloads =
		len(
			report.Workloads,
		)

	for _, workload := range report.Workloads {

		if workload.HasTrustedOptimization() {
			report.Summary.OptimizableWorkloads++
		} else if len(workload.Recommendations) > 0 {
			report.Summary.AdvisoryOnlyWorkloads++
		}
		if workload.Status == WorkloadAnalysisStatusInsufficientData {
			report.Summary.InsufficientDataWorkloads++
		}

		if workload.Cost == nil {
			continue
		}

		report.Summary.
			CurrentMonthlyCostUSD +=
			workload.Cost.
				CurrentMonthlyCostUSD

		report.Summary.
			OptimizedMonthlyCostUSD +=
			workload.Cost.
				OptimizedMonthlyCostUSD

		report.Summary.
			PotentialSavingsUSD +=
			workload.Cost.
				PotentialSavingsUSD
	}

	if report.Summary.
		CurrentMonthlyCostUSD > 0 {

		report.Summary.
			SavingsPercentage =
			report.Summary.
				PotentialSavingsUSD /
				report.Summary.
					CurrentMonthlyCostUSD *
				100
	}
}

func (e *Engine) getBillingCost(
	ctx context.Context,
	analysisContext domain.AnalysisContext,
	options AnalysisOptions,
	provider billing.Provider,
) (billing.CostReport, error) {

	query :=
		billing.CostQuery{
			Start: options.Start,

			End: options.End,
		}

	contextAwareProvider, ok :=
		provider.(billing.ContextAwareProvider)

	if ok {

		return contextAwareProvider.
			GetCostWithContext(
				ctx,
				analysisContext,
				query,
			)
	}

	return provider.GetCost(
		ctx,
		query,
	)
}

// calculateBillingSummary preserves the provider-reported total for its actual
// billing period, and compares the unscoped monthly workload model against
// a normalized 730-hour billing run rate when the scopes can be compared.
func (e *Engine) calculateBillingSummary(report *AnalysisReport) error {
	if report == nil {
		return nil
	}
	if report.Billing == nil {
		// Retain the legacy no-billing JSON placeholder. Availability is
		// indicated by the absence of MonthlyizedCloudCostUSD.
		zero := 0.0
		report.Summary.CostVarianceUSD = &zero
		return nil
	}

	if report.Billing.Currency != "USD" {
		return fmt.Errorf("billing variance requires USD, received %q", report.Billing.Currency)
	}

	monthlyCost, err := cost.MonthlyizeCost(
		report.Billing.TotalUSD,
		report.Billing.Start,
		report.Billing.End,
	)
	if err != nil {
		return fmt.Errorf("monthlyize billing cost: %w", err)
	}

	roundedMonthly := math.Round(monthlyCost*100) / 100
	if math.IsInf(roundedMonthly, 0) || math.IsNaN(report.Summary.CurrentMonthlyCostUSD) || math.IsInf(report.Summary.CurrentMonthlyCostUSD, 0) {
		return fmt.Errorf("billing variance is not representable")
	}

	report.Summary.ActualCloudCostUSD = report.Billing.TotalUSD
	report.Summary.MonthlyizedCloudCostUSD = &roundedMonthly
	report.Summary.CostVarianceUSD = nil
	if report.Namespace != "" || report.Billing.Scope != billing.ScopeCluster {
		// Neither a namespace inventory nor a broader or unknown billing
		// scope establishes a comparable cluster-wide amount.
		return nil
	}

	variance := math.Round((roundedMonthly-report.Summary.CurrentMonthlyCostUSD)*100) / 100
	if math.IsNaN(variance) || math.IsInf(variance, 0) {
		return fmt.Errorf("billing variance is not representable")
	}
	report.Summary.CostVarianceUSD = &variance
	return nil
}
