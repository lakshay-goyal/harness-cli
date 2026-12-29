package shared

// DefaultFailureNotify is the failure notice of a contract whose person chose none, in the slot's default words. They
// are true for every framework: the TypeScript and Python products write logs/failures.log, the Agent SDK product
// writes a summary of every run, and n8n lists its failed executions.
const DefaultFailureNotify = "the workflow's own run records"

// OldDefaultFailureNotify is the default of contracts signed by an older Forge. They are loaded unchanged, so their
// signature stays valid.
const OldDefaultFailureNotify = "forge status"

// IsDefaultFailureNotice reports whether the notice is the default of this or an older Forge.
func IsDefaultFailureNotice(notice string) bool {
	return notice == DefaultFailureNotify || notice == OldDefaultFailureNotify
}
