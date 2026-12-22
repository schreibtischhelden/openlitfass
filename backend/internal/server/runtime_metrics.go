package server

import "runtime/metrics"

// runtimeSeries maps a runtime/metrics sample to an openlitfass_ series.
// Only single-valued (uint64 or float64) samples are listed.
type runtimeSeries struct {
	sample string // runtime/metrics name
	name   string // Prometheus name
	typ    string // gauge or counter
	help   string
}

var runtimeSeriesList = []runtimeSeries{
	{"/sched/goroutines:goroutines", "openlitfass_go_goroutines", "gauge", "Live goroutines."},
	{"/memory/classes/heap/objects:bytes", "openlitfass_go_heap_objects_bytes", "gauge", "Memory occupied by live and not yet swept heap objects."},
	{"/memory/classes/total:bytes", "openlitfass_go_memory_total_bytes", "gauge", "All memory mapped by the Go runtime."},
	{"/gc/cycles/total:gc-cycles", "openlitfass_go_gc_cycles_total", "counter", "Completed garbage collection cycles."},
	{"/cpu/classes/gc/pause:cpu-seconds", "openlitfass_go_gc_pause_seconds_total", "counter", "Estimated CPU time spent in stop-the-world garbage collection pauses."},
}

// writeRuntimeMetrics reads the Go runtime numbers with runtime/metrics
// and writes them. Samples the running Go version doesn't know are skipped.
func writeRuntimeMetrics(m *metricWriter) {
	samples := make([]metrics.Sample, len(runtimeSeriesList))
	for i, s := range runtimeSeriesList {
		samples[i].Name = s.sample
	}
	metrics.Read(samples)
	for i, s := range runtimeSeriesList {
		var v float64
		switch samples[i].Value.Kind() {
		case metrics.KindUint64:
			v = float64(samples[i].Value.Uint64())
		case metrics.KindFloat64:
			v = samples[i].Value.Float64()
		default:
			continue
		}
		m.head(s.name, s.typ, s.help)
		m.val(s.name, nil, v)
	}
}
