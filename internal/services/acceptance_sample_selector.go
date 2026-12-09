package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/models"
)

// How many samples the user is shown.
const (
	minimumRepresentativeSamples = 5
	maximumRepresentativeSamples = 10
	maximumEdgeSamples           = 2
)

// Transcript event types the edge rules look at.
const (
	acceptanceFireStartedEvent    = "fire_started"
	acceptanceFaultInjectedEvent  = "fault_injected"
	acceptanceProcessKilledEvent  = "process_killed"
	acceptanceFailureOutputPrefix = "failure:"
	acceptanceLedgerOutputPrefix  = "ledger:"
)

// acceptanceStratumKey names one group of ledger entries. It is a struct of three fields (not a joined
// text), so ("a|b","c") and ("a","b|c") stay different groups.
type acceptanceStratumKey struct {
	nodeID    string
	connector string
	operation string
}

// acceptanceFireEventData is the part of a fire_started or fault event the selector reads.
type acceptanceFireEventData struct {
	Fire      int    `json:"fire"`
	FireRunID string `json:"fire_run_id"`
}

// SelectAcceptanceSamples picks representatives (stratified, spread over time) and edge cases from one
// simulation run. It is pure and deterministic: the same run always gives the same samples. The caller fills
// Output and Shown.
func SelectAcceptanceSamples(run models.SimulationOutputs) []models.AcceptanceSample {
	// 1. Pick the representative ledger positions, in ledger order.
	representativeIndexes := pickRepresentativeIndexes(run.Ledger, run.Summary.Seed)

	// 2. Pick the edge cases, skipping entries that are already representatives.
	edgeSamples := pickEdgeSamples(run, representativeIndexes)

	// 3. Representatives first, then edges, with ids S01, S02 ...
	samples := []models.AcceptanceSample{}
	for _, ledgerIndex := range representativeIndexes {
		sample := newLedgerAcceptanceSample(run.Ledger, ledgerIndex)
		sample.Kind = models.AcceptanceSampleKindRepresentative
		samples = append(samples, sample)
	}
	samples = append(samples, edgeSamples...)
	for index := range samples {
		samples[index].ID = fmt.Sprintf("S%02d", index+1)
	}
	return samples
}

// pickRepresentativeIndexes returns the chosen ledger positions in ascending order.
func pickRepresentativeIndexes(ledger []models.LedgerEntry, seed int64) []int {
	strata := groupLedgerIntoStrata(ledger)
	target := representativeTarget(len(ledger), len(strata))
	quotas := shareOutQuotas(strata, target)

	chosenIndexes := []int{}
	for stratumNumber, stratum := range strata {
		positions := spreadPositions(len(stratum), quotas[stratumNumber], seed)
		for _, position := range positions {
			chosenIndexes = append(chosenIndexes, stratum[position])
		}
	}
	sort.Ints(chosenIndexes)
	return chosenIndexes
}

// groupLedgerIntoStrata groups ledger positions by (node, connector, operation), in first-seen order.
func groupLedgerIntoStrata(ledger []models.LedgerEntry) [][]int {
	strata := [][]int{}
	stratumNumbers := map[acceptanceStratumKey]int{}
	for ledgerIndex, entry := range ledger {
		key := acceptanceStratumKey{nodeID: entry.NodeID, connector: entry.Connector, operation: entry.Operation}
		stratumNumber, found := stratumNumbers[key]
		if !found {
			stratumNumber = len(strata)
			stratumNumbers[key] = stratumNumber
			strata = append(strata, []int{})
		}
		strata[stratumNumber] = append(strata[stratumNumber], ledgerIndex)
	}
	return strata
}

// representativeTarget is min(pool size, clamp(stratum count, 5, 10)).
func representativeTarget(poolSize int, strataCount int) int {
	target := strataCount
	if target < minimumRepresentativeSamples {
		target = minimumRepresentativeSamples
	}
	if target > maximumRepresentativeSamples {
		target = maximumRepresentativeSamples
	}
	if poolSize < target {
		return poolSize
	}
	return target
}

// shareOutQuotas gives every stratum target/strata picks (the first target%strata get one more), caps each at the
// stratum size, then hands leftover picks one at a time, in stratum order, to strata with unpicked entries.
func shareOutQuotas(strata [][]int, target int) []int {
	quotas := make([]int, len(strata))
	if len(strata) == 0 {
		return quotas
	}
	baseQuota := target / len(strata)
	extraStrata := target % len(strata)
	pickedSoFar := 0
	for stratumNumber, stratum := range strata {
		quota := baseQuota
		if stratumNumber < extraStrata {
			quota++
		}
		if quota > len(stratum) {
			quota = len(stratum)
		}
		quotas[stratumNumber] = quota
		pickedSoFar += quota
	}
	return handOutLeftoverPicks(strata, quotas, target-pickedSoFar)
}

// handOutLeftoverPicks adds one pick at a time, in stratum order, until none are left or every stratum is full.
func handOutLeftoverPicks(strata [][]int, quotas []int, picksLeft int) []int {
	for picksLeft > 0 {
		handedOutThisRound := 0
		for stratumNumber, stratum := range strata {
			if picksLeft == 0 {
				break
			}
			if quotas[stratumNumber] < len(stratum) {
				quotas[stratumNumber]++
				picksLeft--
				handedOutThisRound++
			}
		}
		if handedOutThisRound == 0 {
			break // every stratum is full
		}
	}
	return quotas
}

// spreadPositions returns pickCount positions in [0, size): (j*size)/pickCount plus a seed offset smaller than
// the step, so the picks are spread evenly and always inside the stratum.
func spreadPositions(size int, pickCount int, seed int64) []int {
	positions := []int{}
	if pickCount == 0 {
		return positions
	}
	step := int64(size / pickCount)
	offset := ((seed % step) + step) % step // never negative, even for a negative seed
	for pickNumber := 0; pickNumber < pickCount; pickNumber++ {
		position := (pickNumber*size)/pickCount + int(offset)
		positions = append(positions, position)
	}
	return positions
}

// newLedgerAcceptanceSample describes one ledger entry as a sample (kind and id are set by the caller).
func newLedgerAcceptanceSample(ledger []models.LedgerEntry, ledgerIndex int) models.AcceptanceSample {
	entry := ledger[ledgerIndex]
	return models.AcceptanceSample{
		OutputID:    fmt.Sprintf("%s%d", acceptanceLedgerOutputPrefix, ledgerIndex+1),
		LedgerIndex: ledgerIndex,
		FireRunID:   entry.RunID,
		NodeID:      entry.NodeID,
		Connector:   entry.Connector,
		Operation:   entry.Operation,
		At:          entry.At,
	}
}

// pickEdgeSamples walks the six edge rules in order: at most one candidate per rule, at most two edges.
func pickEdgeSamples(run models.SimulationOutputs, representativeIndexes []int) []models.AcceptanceSample {
	alreadyChosen := map[int]bool{}
	for _, ledgerIndex := range representativeIndexes {
		alreadyChosen[ledgerIndex] = true
	}

	edges := []models.AcceptanceSample{}
	if len(run.Summary.Failures) > 0 {
		edges = append(edges, newFailedFireSample(run.Summary.Failures[0]))
	}
	ledgerRules := []struct {
		reason        string
		findCandidate func() (int, bool)
	}{
		{models.AcceptanceEdgeReasonDuplicateKey, func() (int, bool) { return findSecondDuplicateKeyEntry(run) }},
		{models.AcceptanceEdgeReasonMissingKey, func() (int, bool) { return findFirstMissingKeyEntry(run.Ledger) }},
		{models.AcceptanceEdgeReasonFaultedFire, func() (int, bool) { return findFirstFaultedFireEntry(run) }},
		{models.AcceptanceEdgeReasonLargestOutput, func() (int, bool) { return findPayloadExtremeEntry(run.Ledger, true) }},
		{models.AcceptanceEdgeReasonSmallestOutput, func() (int, bool) { return findPayloadExtremeEntry(run.Ledger, false) }},
	}
	for _, rule := range ledgerRules {
		if len(edges) >= maximumEdgeSamples {
			break
		}
		ledgerIndex, found := rule.findCandidate()
		if !found || alreadyChosen[ledgerIndex] {
			continue
		}
		alreadyChosen[ledgerIndex] = true
		edge := newLedgerAcceptanceSample(run.Ledger, ledgerIndex)
		edge.EdgeReason = rule.reason
		edges = append(edges, edge)
	}
	return markAsEdges(edges)
}

// markAsEdges sets the edge kind on every sample.
func markAsEdges(edges []models.AcceptanceSample) []models.AcceptanceSample {
	for index := range edges {
		edges[index].Kind = models.AcceptanceSampleKindEdge
	}
	return edges
}

// newFailedFireSample describes a failed fire (it has no ledger entry).
func newFailedFireSample(failure models.SimulationFailure) models.AcceptanceSample {
	return models.AcceptanceSample{
		OutputID:    acceptanceFailureOutputPrefix + failure.FireRunID,
		EdgeReason:  models.AcceptanceEdgeReasonFailedFire,
		LedgerIndex: -1,
		Fire:        failure.Fire,
		FireRunID:   failure.FireRunID,
		At:          failure.ScheduledAt,
	}
}

// findSecondDuplicateKeyEntry returns the second ledger entry that has the first duplicate key of the summary.
func findSecondDuplicateKeyEntry(run models.SimulationOutputs) (int, bool) {
	if len(run.Summary.Ledger.DuplicateKeys) == 0 {
		return 0, false
	}
	duplicateKey := run.Summary.Ledger.DuplicateKeys[0]
	if strings.TrimSpace(duplicateKey) == "" {
		return 0, false
	}
	occurrences := 0
	for ledgerIndex, entry := range run.Ledger {
		if entry.IdempotencyKey != duplicateKey {
			continue
		}
		occurrences++
		if occurrences == 2 {
			return ledgerIndex, true
		}
	}
	return 0, false
}

// findFirstMissingKeyEntry returns the first ledger entry with a blank idempotency key.
func findFirstMissingKeyEntry(ledger []models.LedgerEntry) (int, bool) {
	for ledgerIndex, entry := range ledger {
		if strings.TrimSpace(entry.IdempotencyKey) == "" {
			return ledgerIndex, true
		}
	}
	return 0, false
}

// findFirstFaultedFireEntry returns the first ledger entry whose fire had a fault_injected or process_killed event.
// An event is matched to the entry through the fire_run_id of that fire's fire_started events.
func findFirstFaultedFireEntry(run models.SimulationOutputs) (int, bool) {
	faultedFires := map[int]bool{}
	runIDsOfFire := map[int]map[string]bool{}
	for _, event := range run.Transcript {
		data, decoded := decodeFireEventData(event)
		if !decoded {
			continue
		}
		if event.Type == acceptanceFaultInjectedEvent || event.Type == acceptanceProcessKilledEvent {
			faultedFires[data.Fire] = true
		}
		if event.Type == acceptanceFireStartedEvent && data.FireRunID != "" {
			if runIDsOfFire[data.Fire] == nil {
				runIDsOfFire[data.Fire] = map[string]bool{}
			}
			runIDsOfFire[data.Fire][data.FireRunID] = true
		}
	}
	for ledgerIndex, entry := range run.Ledger {
		for fire := range faultedFires {
			if runIDsOfFire[fire][entry.RunID] {
				return ledgerIndex, true
			}
		}
	}
	return 0, false
}

// decodeFireEventData reads fire and fire_run_id from an event; data that does not decode is ignored.
func decodeFireEventData(event models.TranscriptEvent) (acceptanceFireEventData, bool) {
	var data acceptanceFireEventData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return acceptanceFireEventData{}, false
	}
	return data, true
}

// findPayloadExtremeEntry returns the entry with the longest (or shortest) compact payload, earliest on ties.
func findPayloadExtremeEntry(ledger []models.LedgerEntry, wantLongest bool) (int, bool) {
	if len(ledger) == 0 {
		return 0, false
	}
	bestIndex := 0
	bestLength := len(compactPayloadText(ledger[0].Payload))
	for ledgerIndex := 1; ledgerIndex < len(ledger); ledgerIndex++ {
		length := len(compactPayloadText(ledger[ledgerIndex].Payload))
		isBetter := length > bestLength
		if !wantLongest {
			isBetter = length < bestLength
		}
		if isBetter {
			bestIndex, bestLength = ledgerIndex, length
		}
	}
	return bestIndex, true
}

// compactPayloadText returns the payload as compact JSON. Text that is not valid JSON is returned trimmed.
func compactPayloadText(payload json.RawMessage) string {
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, payload); err != nil {
		return strings.TrimSpace(string(payload))
	}
	return compacted.String()
}
