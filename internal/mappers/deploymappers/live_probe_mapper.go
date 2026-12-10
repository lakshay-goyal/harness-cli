package deploymappers

import (
	"time"

	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/models/deploymodels"
)

// ToLiveProbeDTO shows a live read probe record; times are RFC 3339 UTC and nodes are never null.
func ToLiveProbeDTO(record *deploymodels.LiveProbeRecord, recordPath string) deploydtos.LiveProbeDTO {
	if record == nil {
		return deploydtos.LiveProbeDTO{Nodes: []deploydtos.LiveProbeNodeDTO{}, RecordPath: recordPath}
	}
	return deploydtos.LiveProbeDTO{
		RunID:      record.RunID,
		Trigger:    record.Trigger,
		Status:     record.Status,
		SpecHash:   record.SpecHash,
		Nodes:      toLiveProbeNodeDTOs(record.Nodes),
		RecordPath: recordPath,
		StartedAt:  record.StartedAt.UTC().Format(time.RFC3339),
		FinishedAt: record.FinishedAt.UTC().Format(time.RFC3339),
	}
}

// toLiveProbeNodeDTOs copies the node results into a new list.
func toLiveProbeNodeDTOs(nodes []deploymodels.LiveProbeNodeResult) []deploydtos.LiveProbeNodeDTO {
	nodeDTOs := []deploydtos.LiveProbeNodeDTO{}
	for _, node := range nodes {
		nodeDTOs = append(nodeDTOs, deploydtos.LiveProbeNodeDTO{
			NodeID:     node.NodeID,
			Connector:  node.Connector,
			Operation:  node.Operation,
			Status:     node.Status,
			ErrorCode:  node.ErrorCode,
			HTTPStatus: node.HTTPStatus,
			LatencyMS:  node.LatencyMilliseconds,
		})
	}
	return nodeDTOs
}

// ToProbedDeploymentDTO shows a probe and, when it deployed, S51's deployment DTO (null otherwise).
func ToProbedDeploymentDTO(probed *deploymodels.ProbedDeployment, recordPath string) deploydtos.ProbedDeploymentDTO {
	probedDTO := deploydtos.ProbedDeploymentDTO{Probe: ToLiveProbeDTO(probed.Probe, recordPath)}
	if probed.Deployment != nil {
		deploymentDTO := ToDeploymentDTO(probed.Deployment)
		probedDTO.Deployment = &deploymentDTO
	}
	return probedDTO
}
