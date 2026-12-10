// Package intakerepositories loads and saves intents and recipes. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package intakerepositories
