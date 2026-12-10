package mappers

import (
	"time"

	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// ToLiveProbeDTO shows a live read probe record; times are RFC 3339 UTC and nodes are never null.
func ToLiveProbeDTO(record *models.LiveProbeRecord, recordPath string) dtos.LiveProbeDTO {
	if record == nil {
		return dtos.LiveProbeDTO{Nodes: []dtos.LiveProbeNodeDTO{}, RecordPath: recordPath}
	}
	return dtos.LiveProbeDTO{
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
func toLiveProbeNodeDTOs(nodes []models.LiveProbeNodeResult) []dtos.LiveProbeNodeDTO {
	nodeDTOs := []dtos.LiveProbeNodeDTO{}
	for _, node := range nodes {
		nodeDTOs = append(nodeDTOs, dtos.LiveProbeNodeDTO{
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
func ToProbedDeploymentDTO(probed *models.ProbedDeployment, recordPath string) dtos.ProbedDeploymentDTO {
	probedDTO := dtos.ProbedDeploymentDTO{Probe: ToLiveProbeDTO(probed.Probe, recordPath)}
	if probed.Deployment != nil {
		deploymentDTO := ToDeploymentDTO(probed.Deployment)
		probedDTO.Deployment = &deploymentDTO
	}
	return probedDTO
}
