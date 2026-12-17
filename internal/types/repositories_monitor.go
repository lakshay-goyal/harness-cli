package types

import (
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
)

// RegressionFixtureRepository saves and loads regressions/<run-id>.json.
type RegressionFixtureRepository interface {
	// SaveRegressionFixture writes the fixture atomically as indented JSON and returns "regressions/<run-id>.json".
	// A run id that could leave the regressions folder (empty, ".", "..", "/" or "\") is refused before any write.
	SaveRegressionFixture(fixture *monitormodels.RegressionFixture) (path string, err error)
	// FindRegressionFixture returns an fs.ErrNotExist error when the fixture is missing, and
	// ErrRegressionFixtureCorrupt for bad JSON or a schema version other than 1.
	FindRegressionFixture(runID string) (*monitormodels.RegressionFixture, error)
	// ListRegressionFixtureRunIDs returns the run ids of regressions/*.json, sorted. A missing folder is empty.
	ListRegressionFixtureRunIDs() ([]string, error)
}

// AlertRepository appends and lists monitor alerts in alerts.jsonl.
type AlertRepository interface {
	// AppendAlert writes the alert as one compact JSON line (HTML escaping off) with one AppendFile call.
	AppendAlert(alert monitormodels.Alert) error
	// ListAlerts returns the alerts in file order. A missing file is an empty, non-nil list; a bad line is
	// ErrAlertLogCorrupt naming its 1-based line number.
	ListAlerts() ([]monitormodels.Alert, error)
}

// NotificationRepository appends and lists failure notifications, and keeps the "seen" counter.
type NotificationRepository interface {
	// AppendNotification writes one compact JSON line with one AppendFile call.
	AppendNotification(notification monitormodels.Notification) error
	// ListNotifications returns the lines in file order. A missing file is an empty, non-nil list; a bad line is
	// ErrNotificationLogCorrupt naming its 1-based line number.
	ListNotifications() ([]monitormodels.Notification, error)
	// FindSeenCount returns how many notifications the user has seen; 0 when the marker is missing.
	FindSeenCount() (int, error)
	// SaveSeenCount writes the marker atomically.
	SaveSeenCount(count int) error
}

// UpdateWorkspaceRepository copies the live folders and keeps the update record.
type UpdateWorkspaceRepository interface {
	// FindCurrentUpdate reads updates/current/update.json: fs.ErrNotExist when none,
	// ErrUpdateRecordCorrupt or ErrUnsupportedUpdateRecordVersion for a bad file, the raw store error otherwise.
	FindCurrentUpdate() (*monitormodels.UpdateRecord, error)
	// SaveCurrentUpdate writes the record atomically as 2-space indented JSON ending in a newline.
	SaveCurrentUpdate(record *monitormodels.UpdateRecord) error
	// ArchiveCurrentUpdate writes updates/history/<id>.json, then deletes updates/current/update.json.
	ArchiveCurrentUpdate(record *monitormodels.UpdateRecord) error
	// CopyLive copies the live files of the §4.3 lists into the workspace and fills its sorted Files. On an error the
	// returned workspace still lists every file written so far, so the caller can delete them.
	CopyLive(workspace monitormodels.UpdateWorkspace, nodeIDs []string) (monitormodels.UpdateWorkspace, error)
	// FindState reads the state.json of a workspace, or of the live Forge folder when forgeDirectory is "".
	FindState(forgeDirectory string) (*sharedmodels.ProjectState, error)
	// SaveState writes the state.json of a workspace.
	SaveState(forgeDirectory string, state *sharedmodels.ProjectState) error
	// InstallIntoLive copies a workspace into the live folders by the §4.3 install rules.
	InstallIntoLive(source monitormodels.UpdateWorkspace, sourceNodeIDs []string, otherNodeIDs []string, reportPath string) error
	// DeleteWorkspace deletes every path in Files; a missing file is not an error.
	DeleteWorkspace(workspace monitormodels.UpdateWorkspace) error
	// RestoreVersionFiles writes a stored version's spec.yaml into the Forge folder and forge.lock and prompts/* into the
	// project folder of the workspace; prompts/ files the version lacks and a forge.lock it lacks are deleted. Adds to Files.
	RestoreVersionFiles(workspace monitormodels.UpdateWorkspace, files []deploymodels.VersionSourceFile) (monitormodels.UpdateWorkspace, error)
}
