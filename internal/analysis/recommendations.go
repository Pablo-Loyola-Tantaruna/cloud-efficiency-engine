package analysis

import (
	"sort"

	capacityengine "cloud-efficiency-engine/internal/analysis/capacity"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

const TopRecommendationsLimit = 10

func buildTopRecommendations(
	workloads []WorkloadAnalysis,
	clusterName string,
	attribution *cost.AttributionReport,
) []domain.Recommendation {

	recommendations := make([]domain.Recommendation, 0)

	for _, workload := range workloads {
		for _, recommendation := range workload.Recommendations {
			if !recommendation.Actionable || recommendation.AnnualizedSavingsUSD <= 0 {
				continue
			}
			recommendations = append(recommendations, recommendation)
		}
	}

	if attribution != nil {
		recommendations = appendCapacityRecommendations(recommendations, workloads, clusterName, clusterForRecommendations(attribution))
	}

	sortRecommendations(recommendations)

	if len(recommendations) > TopRecommendationsLimit {
		recommendations = recommendations[:TopRecommendationsLimit]
	}

	return recommendations
}

func clusterForRecommendations(attribution *cost.AttributionReport) cost.ClusterCapacity {
	cluster := attribution.Cluster
	if !attribution.HasKnownCostBasis() {
		cluster.MonthlyCostUSD = 0
	}
	return cluster
}

func sortRecommendations(recommendations []domain.Recommendation) {
	sort.SliceStable(
		recommendations,
		func(i, j int) bool {
			if recommendations[i].AnnualizedSavingsUSD != recommendations[j].AnnualizedSavingsUSD {
				return recommendations[i].AnnualizedSavingsUSD > recommendations[j].AnnualizedSavingsUSD
			}
			if recommendations[i].Priority != recommendations[j].Priority {
				return recommendationPriorityRank(recommendations[i].Priority) >
					recommendationPriorityRank(recommendations[j].Priority)
			}
			if recommendations[i].Workload != recommendations[j].Workload {
				return recommendations[i].Workload < recommendations[j].Workload
			}
			return recommendations[i].Rule < recommendations[j].Rule
		},
	)

}

func appendCapacityRecommendations(
	recommendations []domain.Recommendation,
	workloads []WorkloadAnalysis,
	clusterName string,
	cluster cost.ClusterCapacity,
) []domain.Recommendation {
	workloadViews, assignments := capacityViews(workloads)
	if len(cluster.NodeGroups) == 0 {
		recommendation, err := capacityengine.BuildClusterRightsizingRecommendation(clusterName, cluster, workloadViews)
		if err == nil && recommendation != nil && recommendation.Actionable && recommendation.AnnualizedSavingsUSD > 0 {
			return append(recommendations, *recommendation)
		}
		return recommendations
	}

	nodeGroupRecommendations, err := capacityengine.BuildNodeGroupRightsizingRecommendations(
		nodeGroupsWithEstimatedPricing(cluster), assignments,
	)
	if err != nil {
		return recommendations
	}
	for _, recommendation := range nodeGroupRecommendations {
		if recommendation.Actionable && recommendation.AnnualizedSavingsUSD > 0 {
			recommendations = append(recommendations, recommendation)
		}
	}
	return recommendations
}

func nodeGroupsWithEstimatedPricing(cluster cost.ClusterCapacity) []cost.NodeGroupCapacity {
	groups := make([]cost.NodeGroupCapacity, 0, len(cluster.NodeGroups))
	totalNodes := int64(0)
	for _, group := range cluster.NodeGroups {
		if group.NodeCount > 0 {
			totalNodes += group.NodeCount
		}
	}
	for _, group := range cluster.NodeGroups {
		if group.MonthlyCostUSD <= 0 && group.HourlyCostUSD <= 0 && totalNodes > 0 && cluster.MonthlyCostUSD > 0 {
			group.MonthlyCostUSD = cluster.MonthlyCostUSD * float64(group.NodeCount) / float64(totalNodes)
			group.PricingSource = cost.PricingSourceEstimated
		}
		groups = append(groups, group)
	}
	return groups
}

// Normalize effective demand once for both cluster and node-group models.
// An invalid workload invalidates the capacity estimate, not the other
// workload recommendations. Dropping only that workload would overstate spare capacity.
func capacityViews(workloads []WorkloadAnalysis) ([]capacityengine.WorkloadAnalysisView, []capacityengine.NodeGroupWorkloadView) {
	views := make([]capacityengine.WorkloadAnalysisView, 0, len(workloads))
	assignments := make([]capacityengine.NodeGroupWorkloadView, 0)
	for _, workload := range workloads {
		view, err := capacityengine.NewEffectiveDemandView(workload.Workload, workload.Recommendations)
		if err != nil {
			return nil, nil
		}
		views = append(views, view)
		if workload.Workload.NodeGroup != "" {
			assignments = append(assignments, capacityengine.NodeGroupWorkloadView{GroupName: workload.Workload.NodeGroup, Workloads: []capacityengine.WorkloadAnalysisView{view}})
		}
	}
	return views, assignments
}

func recommendationPriorityRank(
	priority domain.RecommendationPriority,
) int {

	switch priority {
	case domain.RecommendationPriorityCritical:
		return 4
	case domain.RecommendationPriorityHigh:
		return 3
	case domain.RecommendationPriorityMedium:
		return 2
	case domain.RecommendationPriorityLow:
		return 1
	default:
		return 0
	}
}
