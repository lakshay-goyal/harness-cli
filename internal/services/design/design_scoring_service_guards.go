package design

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
)

// requiredDesignWeightSum is what the six weights must add up to.
const requiredDesignWeightSum = 100

// checkDesignWeights makes sure no weight is negative and the six weights add up to 100.
func checkDesignWeights(weights designmodels.DesignWeights) error {
	names := designCriterionNames()
	values := designWeightValues(weights)
	sum := 0
	for position, value := range values {
		if value < 0 {
			reason := fmt.Sprintf("weight for %s must not be negative, got %d", names[position], value)
			return sharederrors.NewErrInvalidInput("design weights", reason)
		}
		sum += value
	}
	if sum != requiredDesignWeightSum {
		reason := fmt.Sprintf("weights must add up to %d, got %d", requiredDesignWeightSum, sum)
		return sharederrors.NewErrInvalidInput("design weights", reason)
	}
	return nil
}
