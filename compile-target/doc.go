// Package compiletarget holds every compile target of the Forge CLI: the compile service, shared template
// rendering, and the output helpers every target uses.
//
// Each target lives in its own folder so the code for one framework or service stays easy to find:
//   - typescript/  the TypeScript project target
//   - n8n/         the n8n workflow JSON target
//   - agent-sdk/   the Claude Agent SDK target
//   - python/      the python, crewai and langgraph family target
//   - definitions/ the spec-to-definition mapping shared by several targets
package compiletarget
