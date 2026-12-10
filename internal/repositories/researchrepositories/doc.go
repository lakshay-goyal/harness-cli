// Package researchrepositories loads and saves research claims, facet progress and the web page cache. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package researchrepositories
