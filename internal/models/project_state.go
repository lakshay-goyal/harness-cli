// Package models holds the data shapes Forge saves and loads.
//
// Models are plain structs: no business logic, no database or file access.
package models

import "time"

// CurrentProjectStateSchemaVersion is the version of the state.json file format.
// Bump it (and add a migration) whenever the shape of ProjectState changes.
const CurrentProjectStateSchemaVersion = 1

// ProjectPhase is the step of the Forge pipeline a project is in.
type ProjectPhase string

// The phases of the Forge pipeline, in order (see architecture.html §08).
const (
	PhaseIntake   ProjectPhase = "intake"
	PhaseResearch ProjectPhase = "research"
	PhaseDesign   ProjectPhase = "design"
	PhaseBuild    ProjectPhase = "build"
	PhaseVerify   ProjectPhase = "verify"
	PhaseSimulate ProjectPhase = "simulate"
	PhaseDeploy   ProjectPhase = "deploy"
)

// ProjectState is what Forge saves in .forge/state.json.
type ProjectState struct {
	SchemaVersion int          `json:"schema_version"`
	Name          string       `json:"name"`
	Goal          string       `json:"goal"`
	Phase         ProjectPhase `json:"phase"`
	CreatedAt     time.Time    `json:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
}
