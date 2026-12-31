package cost

import (
	"fmt"
	"math"
	"time"
)

func MonthlyizeCost(
	totalUSD float64,
	start time.Time,
	end time.Time,
) (float64, error) {

	if math.IsNaN(totalUSD) || math.IsInf(totalUSD, 0) {
		return 0, fmt.Errorf("total cost must be finite")
	}

	if start.IsZero() || end.IsZero() {
		return 0, fmt.Errorf("cost period start and end must not be zero")
	}

	if totalUSD < 0 {

		return 0,
			fmt.Errorf(
				"total cost must not be negative",
			)
	}

	if end.Before(start) {

		return 0,
			fmt.Errorf(
				"cost period end must not be before start",
			)
	}

	duration :=
		end.Sub(start)

	if duration <= 0 {

		return 0,
			fmt.Errorf(
				"cost period must be greater than zero",
			)
	}

	const hoursPerMonth = 730.0

	hours :=
		duration.Hours()

	monthly := totalUSD * hoursPerMonth / hours
	if math.IsInf(monthly, 0) || math.IsNaN(monthly) {
		return 0, fmt.Errorf("monthly cost must be finite")
	}

	return monthly, nil
}
