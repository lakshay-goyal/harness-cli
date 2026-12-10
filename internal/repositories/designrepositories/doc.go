// Package designrepositories loads and saves specs, design variants, traceability and data-handling summaries. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package designrepositories
