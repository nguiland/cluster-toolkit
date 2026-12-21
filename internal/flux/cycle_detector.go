package flux

import (
	"fmt"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

type cycleDetector struct {
	graph dependencyGraph
	state map[resource.Reference]int
	path  []resource.Reference
}

func (d *cycleDetector) visit(ref resource.Reference) error {
	const (
		visiting = 1
		visited  = 2
	)
	if d.state[ref] == visited {
		return nil
	}
	if d.state[ref] == visiting {
		return dependencyCycleError(d.path, ref)
	}
	if _, found := d.graph[ref]; !found {
		return nil
	}
	d.state[ref] = visiting
	d.path = append(d.path, ref)
	for _, dependency := range d.graph[ref] {
		if err := d.visit(dependency); err != nil {
			return err
		}
	}
	d.path = d.path[:len(d.path)-1]
	d.state[ref] = visited
	return nil
}

func dependencyCycleError(path []resource.Reference, ref resource.Reference) error {
	var cycle []string
	start := 0
	for path[start] != ref {
		start++
	}
	for _, item := range path[start:] {
		cycle = append(cycle, item.String())
	}
	cycle = append(cycle, ref.String())
	return fmt.Errorf("Flux dependency cycle: %s", strings.Join(cycle, " -> "))
}
