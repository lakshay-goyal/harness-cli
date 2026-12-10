// Package verifyrepositories loads and saves verify reports, blocked reports, evals, acceptance labels and holistic judge verdicts. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package verifyrepositories
