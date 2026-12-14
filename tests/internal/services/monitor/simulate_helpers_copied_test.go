package monitor_test

import (
	"context"
	"errors"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
)

// Test helpers copied from the simulate package tests, because a test can only use helpers of its own package.

// shadowFakeSimulationService answers Simulate with a scripted layer, run id and error, and records each call.
type shadowFakeSimulationService struct {
	side      string
	callOrder *[]string
	layer     verifymodels.LayerResult
	runID     string
	err       error
	requests  []requests.SimulateRequest
	contexts  []context.Context
}

func (service *shadowFakeSimulationService) Simulate(ctx context.Context, request requests.SimulateRequest) (verifymodels.LayerResult, string, error) {
	if service.callOrder != nil {
		*service.callOrder = append(*service.callOrder, "Simulate "+service.side)
	}
	service.requests = append(service.requests, request)
	service.contexts = append(service.contexts, ctx)
	return service.layer, service.runID, service.err
}

func (service *shadowFakeSimulationService) SimulatePhase(ctx context.Context, request requests.SimulateRequest) (*verifymodels.SimulationRun, error) {
	return nil, errors.New("shadow fake: SimulatePhase must not be called")
}

func (service *shadowFakeSimulationService) FindLatestSimulation() (*verifymodels.SimulationRun, error) {
	return nil, errors.New("shadow fake: FindLatestSimulation must not be called")
}

// shadowFakeSimulationRepository returns a scripted ledger for one run id.
type shadowFakeSimulationRepository struct {
	ledger      []verifymodels.LedgerEntry
	err         error
	askedRunIDs []string
}

func (repository *shadowFakeSimulationRepository) FindOutputs(runID string) (*verifymodels.SimulationOutputs, error) {
	repository.askedRunIDs = append(repository.askedRunIDs, runID)
	if repository.err != nil {
		return nil, repository.err
	}
	return &verifymodels.SimulationOutputs{Ledger: repository.ledger}, nil
}

func (repository *shadowFakeSimulationRepository) FindRun(runID string) (*verifymodels.SimulationRun, error) {
	return nil, errors.New("shadow fake: FindRun must not be called")
}

func (repository *shadowFakeSimulationRepository) FindLatestRun() (*verifymodels.SimulationRun, error) {
	return nil, errors.New("shadow fake: FindLatestRun must not be called")
}

func (repository *shadowFakeSimulationRepository) CompiledEntryExists() (bool, error) {
	return true, nil
}

func (repository *shadowFakeSimulationRepository) SaveFaultPlan(runID string, plan verifymodels.FaultPlan) (string, error) {
	return "", errors.New("shadow fake: SaveFaultPlan must not be called")
}

func (repository *shadowFakeSimulationRepository) SaveRun(run *verifymodels.SimulationRun) error {
	return errors.New("shadow fake: SaveRun must not be called")
}
