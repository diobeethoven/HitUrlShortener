// Package metrics exposes request counters in the Prometheus text format.
package metrics

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"
)

var buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.2, 0.5, 1, 2.5}

type key struct {
	route string
	code  int
}

type histogram struct {
	counts []uint64
	sum    float64
	total  uint64
}

// Registry collects per-route request counts and latencies.
type Registry struct {
	mu       sync.Mutex
	requests map[key]uint64
	latency  map[string]*histogram
}

func New() *Registry {
	return &Registry{requests: map[key]uint64{}, latency: map[string]*histogram{}}
}

// Observe records one request. route must be a pattern, never a raw path,
// so that label cardinality stays bounded.
func (r *Registry) Observe(route string, code int, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests[key{route, code}]++
	h := r.latency[route]
	if h == nil {
		h = &histogram{counts: make([]uint64, len(buckets))}
		r.latency[route] = h
	}
	s := d.Seconds()
	for i, b := range buckets {
		if s <= b {
			h.counts[i]++
		}
	}
	h.sum += s
	h.total++
}

func (r *Registry) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	r.write(w)
}

func (r *Registry) write(w io.Writer) {
	r.mu.Lock()
	defer r.mu.Unlock()

	keys := make([]key, 0, len(r.requests))
	for k := range r.requests {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].route != keys[j].route {
			return keys[i].route < keys[j].route
		}
		return keys[i].code < keys[j].code
	})
	fmt.Fprintln(w, "# TYPE klyro_http_requests_total counter")
	for _, k := range keys {
		fmt.Fprintf(w, "klyro_http_requests_total{route=%q,code=\"%d\"} %d\n", k.route, k.code, r.requests[k])
	}

	routes := make([]string, 0, len(r.latency))
	for route := range r.latency {
		routes = append(routes, route)
	}
	sort.Strings(routes)
	fmt.Fprintln(w, "# TYPE klyro_http_request_duration_seconds histogram")
	for _, route := range routes {
		h := r.latency[route]
		for i, b := range buckets {
			fmt.Fprintf(w, "klyro_http_request_duration_seconds_bucket{route=%q,le=\"%g\"} %d\n", route, b, h.counts[i])
		}
		fmt.Fprintf(w, "klyro_http_request_duration_seconds_bucket{route=%q,le=\"+Inf\"} %d\n", route, h.total)
		fmt.Fprintf(w, "klyro_http_request_duration_seconds_sum{route=%q} %g\n", route, h.sum)
		fmt.Fprintf(w, "klyro_http_request_duration_seconds_count{route=%q} %d\n", route, h.total)
	}
}
