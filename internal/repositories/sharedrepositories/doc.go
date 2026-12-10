// Package sharedrepositories loads and saves the project, its state migrations, the audit and event logs, locks, profiles, sessions, and the JSON
// and YAML codecs the other repositories share. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package sharedrepositories
