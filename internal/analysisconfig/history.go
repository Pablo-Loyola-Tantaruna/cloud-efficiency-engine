// Package analysisconfig validates history settings without initializing providers.
package analysisconfig

import (
	"errors"
	"strconv"
)

const (
	DefaultLookbackHours    = 168
	DefaultStepSeconds      = 300
	maxHistoryStepIntervals = 11000
)

type History struct {
	LookbackHours int
	StepSeconds   int
}

// ValidateHistory matches the Prometheus range-query interval limit in addition
// to the individual bounds. Callers apply their own default semantics first.
func ValidateHistory(lookbackHours, stepSeconds int) error {
	if lookbackHours < 1 || lookbackHours > 720 {
		return errors.New("lookbackHours must be between 1 and 720")
	}
	if stepSeconds < 15 || stepSeconds > 3600 {
		return errors.New("stepSeconds must be between 15 and 3600")
	}
	// Prometheus checks end.Sub(start)/step > 11000, not inclusive samples.
	if lookbackHours*3600/stepSeconds > maxHistoryStepIntervals {
		return errors.New("lookbackHours and stepSeconds exceed 11000 history intervals; increase stepSeconds or reduce lookbackHours")
	}
	return nil
}

// HistoryFromEnv reads scheduled-analysis settings. Empty values use the
// documented defaults; invalid nonempty values are rejected without echoing them.
func HistoryFromEnv(lookup func(string) string) (History, error) {
	result := History{LookbackHours: DefaultLookbackHours, StepSeconds: DefaultStepSeconds}
	if value := lookup("ANALYSIS_LOOKBACK_HOURS"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return History{}, errors.New("ANALYSIS_LOOKBACK_HOURS must be an integer")
		}
		result.LookbackHours = parsed
	}
	if value := lookup("ANALYSIS_STEP_SECONDS"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return History{}, errors.New("ANALYSIS_STEP_SECONDS must be an integer")
		}
		result.StepSeconds = parsed
	}
	if err := ValidateHistory(result.LookbackHours, result.StepSeconds); err != nil {
		return History{}, err
	}
	return result, nil
}
