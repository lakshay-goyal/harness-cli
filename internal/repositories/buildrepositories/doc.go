// Package buildrepositories loads and saves the files the build phase writes for the user. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package buildrepositories
