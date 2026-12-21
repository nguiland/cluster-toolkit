package flux

import (
	"fmt"
	"sort"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

type dependencyGraph map[resource.Reference][]resource.Reference

func (g dependencyGraph) levels() ([][]resource.Reference, error) {
	var refs []resource.Reference
	for ref := range g {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].String() < refs[j].String() })
	if err := g.detectCycles(refs); err != nil {
		return nil, err
	}
	return g.orderLevels(refs)
}

func (g dependencyGraph) detectCycles(refs []resource.Reference) error {
	detector := cycleDetector{graph: g, state: make(map[resource.Reference]int)}
	for _, ref := range refs {
		if err := detector.visit(ref); err != nil {
			return err
		}
	}
	return nil
}

func (g dependencyGraph) orderLevels(refs []resource.Reference) ([][]resource.Reference, error) {
	done := make(map[resource.Reference]bool)
	var levels [][]resource.Reference
	for len(done) < len(g) {
		level := g.nextLevel(refs, done)
		if len(level) == 0 {
			return nil, fmt.Errorf("Unable to order Flux dependencies")
		}
		for _, ref := range level {
			done[ref] = true
		}
		levels = append(levels, level)
	}
	return levels, nil
}

func (g dependencyGraph) nextLevel(refs []resource.Reference, done map[resource.Reference]bool) []resource.Reference {
	var level []resource.Reference
	for _, ref := range refs {
		if !done[ref] && g.prerequisitesDone(ref, done) {
			level = append(level, ref)
		}
	}
	return level
}

func (g dependencyGraph) prerequisitesDone(ref resource.Reference, done map[resource.Reference]bool) bool {
	for _, dependency := range g[ref] {
		if _, exists := g[dependency]; exists && !done[dependency] {
			return false
		}
	}
	return true
}
