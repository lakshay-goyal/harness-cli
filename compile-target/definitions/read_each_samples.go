package definitions

import (
	"encoding/json"
	"regexp"
	"strings"

	"harness_cli/internal/models/designmodels"
)

// readEachSampleID is the one id a sample or proof run's list holds, so http.read_each asks for exactly one known URL.
const readEachSampleID = "1"

// readEachPlaceholderPattern finds the {field} placeholder of an http.read_each url template.
var readEachPlaceholderPattern = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_.]*\}`)

// ReadEachSampleFeeds returns the extra per-URL answers a whole-workflow sample run or a proof run needs for each
// http.read_each step whose list is the body of an http.read step (the documented "read the ids, then read each id"
// shape): the list URL answers the JSON list [1] ([] when empty), and the item URL filled with 1 answers the block's
// example item as JSON. Every other URL keeps the run's "*" answer. Proof and sample fetchers look a URL up exactly.
// A broken block catalogue is returned as an error, never hidden.
func ReadEachSampleFeeds(spec *designmodels.WorkflowSpec, empty bool) (map[string]any, error) {
	catalogue, catalogueErr := DefaultBlockCatalogue()
	return ReadEachSampleFeedsFrom(spec, empty, catalogue, catalogueErr)
}

// ReadEachSampleFeedsFrom is ReadEachSampleFeeds with the catalogue (and its load error) given by the caller.
func ReadEachSampleFeedsFrom(spec *designmodels.WorkflowSpec, empty bool, catalogue BlockCatalogue, catalogueErr error) (map[string]any, error) {
	feeds := map[string]any{}
	if catalogueErr != nil {
		return nil, catalogueErr
	}
	if spec == nil {
		return feeds, nil
	}
	for _, node := range spec.Nodes {
		listURL, isReadEachOfHTTPBody := readEachListURL(spec, node)
		if !isReadEachOfHTTPBody {
			continue
		}
		feeds[listURL] = sampleJSONAnswer(readEachSampleList(empty))
		template, _ := node.Settings["url"].(string)
		itemURL := readEachPlaceholderPattern.ReplaceAllLiteralString(template, readEachSampleID)
		feeds[itemURL] = sampleJSONAnswer(readEachSampleItem(catalogue))
	}
	return feeds, nil
}

// readEachListURL returns the literal url of the http.read step whose body an http.read_each step reads as its list.
func readEachListURL(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (string, bool) {
	if node.Block != "http.read_each" {
		return "", false
	}
	match := BindingPattern.FindStringSubmatch(strings.TrimSpace(node.In["items"]))
	if len(match) < 3 || match[2] != "body" {
		return "", false
	}
	for _, source := range spec.Nodes {
		listURL, isText := source.Settings["url"].(string)
		if source.ID == match[1] && source.Block == "http.read" && isText && !strings.Contains(listURL, "{{") {
			return listURL, true
		}
	}
	return "", false
}

// readEachSampleList is the JSON list text the list URL answers.
func readEachSampleList(empty bool) string {
	if empty {
		return "[]"
	}
	return "[" + readEachSampleID + "]"
}

// readEachSampleItem is the block's first example item as JSON text, so later steps see realistic fields.
func readEachSampleItem(catalogue BlockCatalogue) string {
	definition, _ := catalogue.Definition("http.read_each")
	items, _ := definition.ExampleOut["items"].([]any)
	if len(items) == 0 {
		return `{"id":` + readEachSampleID + `}`
	}
	encoded, err := json.Marshal(items[0])
	if err != nil {
		return `{"id":` + readEachSampleID + `}`
	}
	return string(encoded)
}

// sampleJSONAnswer is one fetch answer with a JSON body.
func sampleJSONAnswer(body string) map[string]any {
	return map[string]any{"status": 200, "headers": map[string]any{"content-type": "application/json"}, "body": body}
}
