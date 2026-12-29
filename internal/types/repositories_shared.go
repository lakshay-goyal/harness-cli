package types

import (
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// LockRepository saves and loads forge.lock.
type LockRepository interface {
	// LockExists reports whether forge.lock was saved before.
	LockExists() (bool, error)
	// FindLock reads forge.lock. Unknown keys and broken YAML are errors.
	FindLock() (*sharedmodels.ForgeLock, error)
	// SaveLock writes forge.lock in one atomic write.
	SaveLock(lock *sharedmodels.ForgeLock) error
}

// ProjectRepository saves and loads the project state file.
type ProjectRepository interface {
	SaveProjectState(state *sharedmodels.ProjectState) error
	FindProjectState() (*sharedmodels.ProjectState, error)
	ProjectStateExists() (bool, error)
	// StorageLocation says where the state is kept (used in error messages).
	StorageLocation() string
}

// SessionRepository saves and loads sessions/<session-id>.json (pretty JSON, atomic WriteFile).
// It takes ids the service has already checked, so an id never escapes sessions/.
type SessionRepository interface {
	SaveSession(record *SessionRecord) error
	// FindSession returns the saved record; a missing one is an error matching fs.ErrNotExist.
	FindSession(sessionID string) (*SessionRecord, error)
}

// EventRepository appends to and reads .forge/events.jsonl.
type EventRepository interface {
	// AppendEvent writes the event as one compact JSON line (HTML escaping off) with one AppendFile call.
	AppendEvent(event Event) error
	// ListEvents returns every event in file order. A missing file gives an empty list;
	// a bad line gives ErrEventLogCorrupt; a read failure is returned as it is.
	ListEvents() ([]Event, error)
	// ListReadableEvents returns the events like ListEvents but leaves out every bad line, and says how many lines it left
	// out. A reader that proves something uses ListEvents, because the missing line could change the proof.
	ListReadableEvents() (events []Event, skippedLines int, err error)
	// FindLastSequence returns the highest seq of the log, or 0 when no event has one. It reads only the last line,
	// unless that line has no seq (an older Forge wrote it) or is only half there. Then it reads that one log whole.
	FindLastSequence() (int64, error)
	// ListEventLogs reads every log as strictly as ListEvents, one entry per file in the order ListEvents reads them,
	// and reports a log whose last line is an append that never finished instead of hiding it. A reader that proves
	// what one run did uses it, because the unfinished line may be an event of that run.
	ListEventLogs() ([]EventLog, error)
}

// EventLog is one event log file read strictly: its events in file order, and the unfinished last line it ended
// with, if any. An unfinished line has no line break after it and cannot be read: a Forge was stopped while it wrote
// it, or is writing it now.
type EventLog struct {
	File   string  // the log inside the Forge folder, for example runs/<run-id>/events.jsonl
	Events []Event // every readable event; the unfinished line is not one of them
	// UnfinishedLine is the 1-based number of the unfinished last line; 0 when the log ends with a finished line.
	UnfinishedLine int
	// UnfinishedRunID is the run id the unfinished line names; "" when the line was cut before its run id.
	UnfinishedRunID string
}

// EventTextRepository saves the full text of a long event once per run and hash.
type EventTextRepository interface {
	// SaveEventText writes runs/<run-id>/texts/<hash>.txt with the cleaned full text.
	SaveEventText(runID string, hash string, text string) error
}

// CredentialsRepository saves and loads .forge/credentials.json.
type CredentialsRepository interface {
	// SaveCredentials makes sure git ignores the file, then writes it so only the owner can read it.
	SaveCredentials(credentials sharedmodels.Credentials) error
	// FindCredentials reads the file. It returns an fs.ErrNotExist error when nothing was saved.
	FindCredentials() (sharedmodels.Credentials, error)
	// StorageLocation says where the file is kept (used in messages).
	StorageLocation() string
}

// ProjectConfigRepository saves and loads .forge/config.json: the user's inputs, answers and stage decisions.
type ProjectConfigRepository interface {
	SaveProjectConfig(config *sharedmodels.ProjectConfig) error
	// FindProjectConfig reads the file; a missing file is an error matching fs.ErrNotExist.
	FindProjectConfig() (*sharedmodels.ProjectConfig, error)
	ProjectConfigExists() (bool, error)
	StorageLocation() string
}

// AuditRepository appends to and reads .forge/audit.jsonl, one JSON object per line.
type AuditRepository interface {
	// AppendAuditEntry adds the entry as one JSON line ending in "\n".
	AppendAuditEntry(entry sharedmodels.AuditEntry) error
	// FindAuditEntries returns every entry in file order. A missing file gives an empty list;
	// blank lines are skipped.
	FindAuditEntries() ([]sharedmodels.AuditEntry, error)
}

// ProfileRepository loads agent profiles, their system prompts and the tool catalog.
type ProfileRepository interface {
	// FindProfile returns the override in .forge/profiles/ if there is one, else the embedded profile.
	// When neither exists the error matches fs.ErrNotExist.
	FindProfile(name string) (*sharedmodels.AgentProfile, error)
	// ListProfiles returns the seven profiles in name order, each loaded like FindProfile.
	ListProfiles() ([]sharedmodels.AgentProfile, error)
	// ListOverrideFileNames returns the *.yaml file names directly inside .forge/profiles/, sorted.
	ListOverrideFileNames() ([]string, error)
	// FindSystemPrompt returns a profile's prompt text: an override profile's prompt is read from
	// .forge/profiles/ first, then from the embedded files; an embedded profile's only from the embedded files.
	FindSystemPrompt(profile sharedmodels.AgentProfile) (string, error)
	// FindToolCatalog returns the embedded tool catalog (profiles/tools.yaml).
	FindToolCatalog() (*sharedmodels.ToolCatalog, error)
}

// ForgeIndexRepository loads and saves FORGE.md on the project file store.
type ForgeIndexRepository interface {
	// ForgeIndexExists reports whether FORGE.md exists; a symbolic link counts as existing and is not followed (R04.9).
	ForgeIndexExists() (bool, error)
	// FindForgeIndexText returns FORGE.md's raw text; a missing file is an fs.ErrNotExist error,
	// a symbolic link is storage.ErrSymbolicLink and is never read (R04.8).
	FindForgeIndexText() (string, error)
	// FindForgeIndex returns FORGE.md split into user text and the Forge block (R12.1–R12.7, R04.8).
	FindForgeIndex() (*sharedmodels.ForgeIndex, error)
	// SaveForgeIndex renders the index and writes FORGE.md atomically (R04.1, R06.2, R12.4, R12.6).
	SaveForgeIndex(index sharedmodels.ForgeIndex) error
	// StorageLocation returns FORGE.md's path, for messages.
	StorageLocation() string
}

// ModelPriceRepository saves and loads the downloaded price list, shared by every project of the user.
type ModelPriceRepository interface {
	// SaveModelPrices writes the whole list in one atomic write.
	SaveModelPrices(prices ModelPriceList) error
	// FindModelPrices reads the list; a missing file is an error matching fs.ErrNotExist.
	FindModelPrices() (ModelPriceList, error)
}

// ModelPriceList is the downloaded price list and when it was downloaded.
type ModelPriceList struct {
	FetchedAt time.Time        `json:"fetched_at"`
	Models    []ModelListPrice `json:"models"`
}

// RunSummaryRepository saves and loads runs/<run-id>/summary.json.
type RunSummaryRepository interface {
	SaveRunSummary(summary *sharedmodels.RunSummary) error
	FindRunSummary(runID string) (*sharedmodels.RunSummary, error)
	RunSummaryExists(runID string) (bool, error)
}
