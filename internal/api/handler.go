package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"cloud-efficiency-engine/internal/analysis"
	"cloud-efficiency-engine/internal/analysisconfig"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

var namespaceLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

type Handler struct {
	engine          AnalysisService
	analysisMetrics *AnalysisMetrics
	analysisContext domain.AnalysisContext
}

func NewHandler(
	engine AnalysisService,
	analysisMetrics *AnalysisMetrics,
) *Handler {

	return NewHandlerWithContext(engine, analysisMetrics, domain.AnalysisContext{})
}

// NewHandlerWithContext uses the same deployment scope as scheduled analyses.
// Requests may confirm that scope, but cannot override configured cloud targets.
func NewHandlerWithContext(engine AnalysisService, analysisMetrics *AnalysisMetrics, scope domain.AnalysisContext) *Handler {
	return &Handler{
		engine:          engine,
		analysisMetrics: analysisMetrics,
		analysisContext: domain.NormalizeAnalysisContext(scope),
	}
}

func (h *Handler) Analyze(
	w http.ResponseWriter,
	r *http.Request,
) {

	requestID :=
		requestIDFromContext(
			r.Context(),
		)

	if r.Method != http.MethodPost {

		writeError(
			w,
			http.StatusMethodNotAllowed,
			ErrCodeInvalidRequest,
			"method not allowed",
			requestID,
		)

		return
	}

	var request AnalyzeRequest

	if err :=
		json.NewDecoder(
			r.Body,
		).Decode(&request); err != nil {

		writeError(
			w,
			http.StatusBadRequest,
			ErrCodeInvalidRequest,
			"invalid JSON request body",
			requestID,
		)

		return
	}

	if strings.TrimSpace(
		request.Namespace,
	) == "" {

		writeError(
			w,
			http.StatusBadRequest,
			ErrCodeInvalidRequest,
			"namespace must not be empty",
			requestID,
		)

		return
	}

	request.Namespace =
		strings.TrimSpace(
			request.Namespace,
		)

	if len(request.Namespace) > 63 || !namespaceLabel.MatchString(request.Namespace) {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidRequest,
			"namespace must be a valid Kubernetes DNS label", requestID)
		return
	}

	if request.LookbackHours == 0 {

		request.LookbackHours =
			analysisconfig.DefaultLookbackHours
	}

	if request.StepSeconds == 0 {

		request.StepSeconds =
			analysisconfig.DefaultStepSeconds
	}

	if err := analysisconfig.ValidateHistory(request.LookbackHours, request.StepSeconds); err != nil {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidRequest, err.Error(), requestID)
		return
	}

	if field := request.scopeMismatch(h.analysisContext); field != "" {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidRequest,
			field+" must match the configured analysis scope", requestID)
		return
	}

	end :=
		time.Now().UTC()

	start :=
		end.Add(
			-time.Duration(
				request.LookbackHours,
			) * time.Hour,
		)

	report, err :=
		h.engine.Analyze(
			r.Context(),
			analysis.AnalysisOptions{
				Namespace: request.Namespace,
				Context:   h.analysisContext,

				Start: start,

				End: end,

				Step: time.Duration(
					request.StepSeconds,
				) * time.Second,
			},
		)

	if err != nil {

		if h.analysisMetrics != nil {

			h.analysisMetrics.RecordAnalysisError()
		}

		writeError(
			w,
			http.StatusInternalServerError,
			ErrCodeAnalysisFailed,
			analysisFailureMessage(err),
			requestID,
		)

		return
	}

	if h.analysisMetrics != nil {

		h.analysisMetrics.RecordAnalysis(
			report.Summary.TotalWorkloads,
			report.Summary.OptimizableWorkloads,
			report.Summary.CurrentMonthlyCostUSD,
			report.Summary.OptimizedMonthlyCostUSD,
			report.Summary.PotentialSavingsUSD,
		)
	}

	w.Header().Set(
		"Content-Type",
		"application/json",
	)

	w.Header().Set(
		"X-Request-ID",
		requestID,
	)

	w.WriteHeader(
		http.StatusOK,
	)

	_ = json.NewEncoder(
		w,
	).Encode(report)
}

func (h *Handler) Health(
	w http.ResponseWriter,
	r *http.Request,
) {

	w.Header().Set(
		"Content-Type",
		"application/json",
	)

	w.WriteHeader(
		http.StatusOK,
	)

	_ = json.NewEncoder(
		w,
	).Encode(
		HealthResponse{
			Status: "UP",
		},
	)
}

func (h *Handler) Ready(
	w http.ResponseWriter,
	r *http.Request,
) {

	w.Header().Set(
		"Content-Type",
		"application/json",
	)

	w.WriteHeader(
		http.StatusOK,
	)

	_ = json.NewEncoder(
		w,
	).Encode(
		ReadinessResponse{
			Status: "UP",
		},
	)
}

func analysisFailureMessage(err error) string {
	switch {
	case errors.Is(err, cost.ErrCPUCapacityMismatch):
		return "observed CPU requests exceed cluster capacity; check pending or rollout workloads and capacity inventory before retrying"
	case errors.Is(err, cost.ErrMemoryCapacityMismatch):
		return "observed memory requests exceed cluster capacity; check pending or rollout workloads and capacity inventory before retrying"
	default:
		return "analysis failed"
	}
}
