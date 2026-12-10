package lintrules

import (
	"sort"

	"harness_cli/internal/models/designmodels"
)

// specGraph is the node graph of a spec, built once per rule run and shared by L0-01 and L0-02.
// It only holds valid edges: both ends non-blank and naming a known node.
type specGraph struct {
	nodeIndex     map[string]int      // first index of each non-blank id
	successors    map[string][]string // sorted, known nodes only, duplicates removed
	incomingCount map[string]int
}

// buildSpecGraph indexes the nodes and keeps every valid edge once. A nil spec gives an empty graph.
func buildSpecGraph(spec *designmodels.WorkflowSpec) specGraph {
	graph := specGraph{
		nodeIndex:     map[string]int{},
		successors:    map[string][]string{},
		incomingCount: map[string]int{},
	}
	// Both rules check for a nil spec before calling this; the guard stays so a future rule cannot crash here (R18).
	if spec == nil {
		return graph
	}

	for index, node := range spec.Nodes {
		if isBlank(node.ID) || graph.isKnownNode(node.ID) {
			continue
		}
		graph.nodeIndex[node.ID] = index
	}
	for _, edge := range spec.Edges {
		graph.addEdge(edge[0], edge[1])
	}
	for _, nextNodes := range graph.successors {
		sort.Strings(nextNodes)
	}
	return graph
}

// addEdge records the edge from → to, unless an end is unknown or the edge is already there.
func (graph specGraph) addEdge(from string, to string) {
	if !graph.isKnownNode(from) || !graph.isKnownNode(to) {
		return
	}
	if containsText(graph.successors[from], to) {
		return
	}
	graph.successors[from] = append(graph.successors[from], to)
	graph.incomingCount[to]++
}

// isKnownNode reports whether some node has this (non-blank) id.
func (graph specGraph) isKnownNode(nodeID string) bool {
	_, known := graph.nodeIndex[nodeID]
	return known
}

// isFirstNodeWithID reports whether the node at index is the one the graph uses for its id.
// Nodes with a blank id, and later copies of an id, are only reported by L0-01's structure check.
func (graph specGraph) isFirstNodeWithID(index int, nodeID string) bool {
	firstIndex, known := graph.nodeIndex[nodeID]
	return known && firstIndex == index
}

// hasNoEdges reports whether no valid edge starts or ends at the node.
func (graph specGraph) hasNoEdges(nodeID string) bool {
	return graph.incomingCount[nodeID] == 0 && len(graph.successors[nodeID]) == 0
}

// reachableFrom returns every node a breadth-first walk along edges reaches from start, start included.
func (graph specGraph) reachableFrom(start string) map[string]bool {
	reached := map[string]bool{start: true}
	queue := []string{start}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, next := range graph.successors[current] {
			if reached[next] {
				continue
			}
			reached[next] = true
			queue = append(queue, next)
		}
	}
	return reached
}
