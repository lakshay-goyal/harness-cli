// Package benchrepositories loads and saves ForgeBench tasks, runs, A/B results, contributions and recipe promotion proposals. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package benchrepositories
