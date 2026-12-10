// Package deployrepositories loads and saves deployments, approvals, runs, versions and live probes. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package deployrepositories
