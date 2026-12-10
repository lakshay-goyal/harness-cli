// Package simulaterepositories loads and saves simulation runs. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package simulaterepositories
