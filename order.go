// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"slices"
	"strings"
)

type dependencyCycleError struct {
	nodes []string
}

func (e *dependencyCycleError) Error() string {
	return "pgschema: dependency cycle between " + e.members()
}

func (e *dependencyCycleError) members() string {
	return strings.Join(e.nodes, ", ")
}

// topologicalOrder places every node after its dependencies. Among the nodes that are ready at the same time, it
// takes the smallest under compare first, so the order is deterministic. Dependencies on unknown nodes are ignored.
func topologicalOrder[T comparable](nodes []T, dependencies func(T) []T, compare func(a, b T) int, name func(T) string) ([]T, error) {
	known := make(map[T]bool, len(nodes))
	for _, node := range nodes {
		known[node] = true
	}

	waitingOn := make(map[T]int, len(nodes))
	dependents := make(map[T][]T, len(nodes))
	for _, node := range nodes {
		for _, dependency := range dependencies(node) {
			if known[dependency] && dependency != node {
				waitingOn[node]++
				dependents[dependency] = append(dependents[dependency], node)
			}
		}
	}

	ready := readyQueue[T]{compare: compare}
	for _, node := range nodes {
		if waitingOn[node] == 0 {
			ready.push(node)
		}
	}

	order := make([]T, 0, len(nodes))
	for len(ready.nodes) > 0 {
		node := ready.pop()
		order = append(order, node)
		for _, dependent := range dependents[node] {
			waitingOn[dependent]--
			if waitingOn[dependent] == 0 {
				ready.push(dependent)
			}
		}
	}

	if len(order) == len(nodes) {
		return order, nil
	}

	// Nodes that merely depend on a cycle are dropped, so the error names only the nodes that form cycles.
	remaining := make(map[T]bool)
	for node, count := range waitingOn {
		if count > 0 {
			remaining[node] = true
		}
	}

	for pruned := true; pruned; {
		pruned = false
		for node := range remaining {
			if !slices.ContainsFunc(dependents[node], func(dependent T) bool { return remaining[dependent] }) {
				delete(remaining, node)
				pruned = true
			}
		}
	}

	names := make([]string, 0, len(remaining))
	for node := range remaining {
		names = append(names, name(node))
	}

	slices.Sort(names)
	return nil, &dependencyCycleError{nodes: names}
}

// readyQueue is a binary heap of the nodes whose dependencies are all placed, the smallest under compare first.
type readyQueue[T any] struct {
	nodes   []T
	compare func(a, b T) int
}

func (q *readyQueue[T]) push(node T) {
	q.nodes = append(q.nodes, node)
	for child := len(q.nodes) - 1; child > 0; {
		parent := (child - 1) / 2
		if q.compare(q.nodes[parent], q.nodes[child]) <= 0 {
			return
		}

		q.nodes[parent], q.nodes[child] = q.nodes[child], q.nodes[parent]
		child = parent
	}
}

func (q *readyQueue[T]) pop() T {
	node, last := q.nodes[0], len(q.nodes)-1
	q.nodes[0] = q.nodes[last]
	q.nodes = q.nodes[:last]
	for parent := 0; ; {
		smallest := parent
		for child := 2*parent + 1; child <= 2*parent+2 && child < last; child++ {
			if q.compare(q.nodes[child], q.nodes[smallest]) < 0 {
				smallest = child
			}
		}

		if smallest == parent {
			return node
		}

		q.nodes[parent], q.nodes[smallest] = q.nodes[smallest], q.nodes[parent]
		parent = smallest
	}
}
