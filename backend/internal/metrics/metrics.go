// Package metrics keeps counters and serves them in the Prometheus text format.
package metrics

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"sync"
)

// Registry is a set of named values. A name may carry labels, for example
// `requests_total{code="200"}`. The nil Registry discards everything.
type Registry struct {
	mu     sync.Mutex
	values map[string]float64
}

// New returns an empty registry.
func New() *Registry { return &Registry{values: map[string]float64{}} }

// Add increases a counter.
func (r *Registry) Add(name string, delta float64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.values[name] += delta
}

// Value returns a counter's current value.
func (r *Registry) Value(name string) float64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.values[name]
}

// Write prints every value, sorted by name.
func (r *Registry) Write(w io.Writer) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(r.values)) {
		fmt.Fprintf(w, "%s %g\n", name, r.values[name])
	}
}
