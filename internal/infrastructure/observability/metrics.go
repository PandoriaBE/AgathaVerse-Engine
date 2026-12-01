package observability

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
)

type sample struct {
	count   uint64
	seconds float64
}
type Metrics struct {
	mu        sync.Mutex
	requests  map[string]sample
	providers map[string]sample
}

func New() *Metrics { return &Metrics{requests: map[string]sample{}, providers: map[string]sample{}} }
func (m *Metrics) Request(operation, code string, seconds float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := fmt.Sprintf("operation=%q,responseCode=%q", operation, code)
	v := m.requests[key]
	v.count++
	v.seconds += seconds
	m.requests[key] = v
}
func (m *Metrics) Provider(name, code string, seconds float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := fmt.Sprintf("provider=%q,responseCode=%q", name, code)
	v := m.providers[key]
	v.count++
	v.seconds += seconds
	m.providers[key] = v
}
func (m *Metrics) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	reqSnap := make(map[string]sample, len(m.requests))
	reqKeys := make([]string, 0, len(m.requests))
	for k, v := range m.requests {
		reqSnap[k] = v
		reqKeys = append(reqKeys, k)
	}
	provSnap := make(map[string]sample, len(m.providers))
	provKeys := make([]string, 0, len(m.providers))
	for k, v := range m.providers {
		provSnap[k] = v
		provKeys = append(provKeys, k)
	}
	m.mu.Unlock()

	sort.Strings(reqKeys)
	sort.Strings(provKeys)
	var b strings.Builder
	for _, key := range reqKeys {
		v := reqSnap[key]
		fmt.Fprintf(&b, "anime_requests_total{%s} %d\nanime_request_duration_seconds_sum{%s} %f\nanime_request_duration_seconds_count{%s} %d\n", key, v.count, key, v.seconds, key, v.count)
	}
	for _, key := range provKeys {
		v := provSnap[key]
		fmt.Fprintf(&b, "anime_provider_duration_seconds_sum{%s} %f\nanime_provider_duration_seconds_count{%s} %d\n", key, v.seconds, key, v.count)
		if !strings.Contains(key, `responseCode="00"`) {
			fmt.Fprintf(&b, "anime_provider_errors_total{%s} %d\n", key, v.count)
		}
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = w.Write([]byte(b.String()))
}
