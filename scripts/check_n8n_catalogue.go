// Command check_n8n_catalogue checks Forge's own n8n node catalogue against a developer-provided n8n nodes.json.
// It is a developer tool only: no file generated from n8n's licence is stored in Forge.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

type catalogueFile struct {
	Nodes      map[string]catalogueEntry `json:"nodes"`
	Connectors map[string]catalogueEntry `json:"connectors"`
}

type catalogueEntry struct {
	Type             string   `json:"type"`
	TypeVersion      float64  `json:"type_version"`
	RequiredSettings []string `json:"required_settings"`
}

type n8nNode struct {
	name       string
	versions   []float64
	properties map[string]bool
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: scripts/check_n8n_catalogue <path to n8n nodes.json>")
		os.Exit(2)
	}
	n8nPath := os.Args[1]
	if os.Getenv("N8N_NODES_JSON") != "" && n8nPath == "" {
		n8nPath = os.Getenv("N8N_NODES_JSON")
	}
	catalogueBytes, err := os.ReadFile("internal/assets/n8n/node_types.json")
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot read internal/assets/n8n/node_types.json:", err)
		os.Exit(1)
	}
	var catalogue catalogueFile
	if err := json.Unmarshal(catalogueBytes, &catalogue); err != nil {
		fmt.Fprintln(os.Stderr, "invalid Forge n8n catalogue:", err)
		os.Exit(1)
	}
	n8nBytes, err := os.ReadFile(n8nPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot read the n8n nodes file:", err)
		os.Exit(1)
	}
	nodes, err := parseN8nNodes(n8nBytes)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid n8n nodes file:", err)
		os.Exit(1)
	}
	problems := checkEntries("nodes", catalogue.Nodes, nodes)
	problems = append(problems, checkEntries("connectors", catalogue.Connectors, nodes)...)
	sort.Strings(problems)
	if len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintln(os.Stderr, problem)
		}
		os.Exit(1)
	}
	fmt.Printf("ok: %d catalogue entries match %s\n", len(catalogue.Nodes)+len(catalogue.Connectors), n8nPath)
}

func checkEntries(group string, entries map[string]catalogueEntry, nodes map[string]n8nNode) []string {
	problems := []string{}
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		entry := entries[key]
		node, found := nodes[entry.Type]
		if !found {
			problems = append(problems, fmt.Sprintf("%s.%s: %s is not in the n8n file", group, key, entry.Type))
			continue
		}
		if len(node.versions) > 0 && !containsVersion(node.versions, entry.TypeVersion) {
			problems = append(problems, fmt.Sprintf("%s.%s: type_version %v is not one of %v", group, key, entry.TypeVersion, node.versions))
		}
		for _, setting := range entry.RequiredSettings {
			if !node.properties[setting] {
				problems = append(problems, fmt.Sprintf("%s.%s: required setting %q is missing in %s", group, key, setting, entry.Type))
			}
		}
	}
	return problems
}

func containsVersion(versions []float64, wanted float64) bool {
	for _, version := range versions {
		if version == wanted {
			return true
		}
	}
	return false
}

// parseN8nNodes accepts n8n's nodes.json array or an object holding a "nodes" list/map.
func parseN8nNodes(data []byte) (map[string]n8nNode, error) {
	var array []map[string]any
	if err := json.Unmarshal(data, &array); err == nil {
		return indexN8nNodes(array), nil
	}
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}
	nodesValue, hasNodes := object["nodes"]
	if !hasNodes {
		return nil, fmt.Errorf(`missing "nodes"`)
	}
	switch typed := nodesValue.(type) {
	case []any:
		list := []map[string]any{}
		for _, item := range typed {
			if node, ok := item.(map[string]any); ok {
				list = append(list, node)
			}
		}
		return indexN8nNodes(list), nil
	case map[string]any:
		return indexN8nNodeMap(typed), nil
	}
	return nil, fmt.Errorf(`"nodes" is not a list or object`)
}

func indexN8nNodes(list []map[string]any) map[string]n8nNode {
	nodes := map[string]n8nNode{}
	for _, item := range list {
		name, _ := item["name"].(string)
		if name == "" {
			continue
		}
		nodes[name] = n8nNode{name: name, versions: versionsOf(item), properties: propertiesOf(item["properties"])}
	}
	return nodes
}

func indexN8nNodeMap(items map[string]any) map[string]n8nNode {
	nodes := map[string]n8nNode{}
	for key, value := range items {
		item, ok := value.(map[string]any)
		if !ok {
			continue
		}
		name, _ := item["name"].(string)
		if name == "" {
			name = strings.TrimSpace(key)
		}
		nodes[name] = n8nNode{name: name, versions: versionsOf(item), properties: propertiesOf(item["properties"])}
	}
	return nodes
}

func versionsOf(item map[string]any) []float64 {
	versions := []float64{}
	add := func(value any) {
		switch typed := value.(type) {
		case float64:
			versions = append(versions, typed)
		case []any:
			for _, entry := range typed {
				if number, ok := entry.(float64); ok {
					versions = append(versions, number)
				}
			}
		}
	}
	add(item["version"])
	add(item["versions"])
	add(item["defaultVersion"])
	return versions
}

func propertiesOf(value any) map[string]bool {
	properties := map[string]bool{}
	list, ok := value.([]any)
	if !ok {
		return properties
	}
	for _, entry := range list {
		property, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if name, _ := property["name"].(string); name != "" {
			properties[name] = true
		}
		if name, _ := property["displayName"].(string); name != "" {
			properties[name] = true
		}
	}
	return properties
}
