// Package researchdtos holds the output shapes that the commands of the research phase print.
//
// A DTO is the "outbound boundary": commands never print a model directly,
// they map it to a DTO first (see the mappers packages). This keeps what the
// user sees separate from how data is stored.
package researchdtos
