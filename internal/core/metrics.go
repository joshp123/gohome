package core

import (
	"math"

	"github.com/joshp123/gohome/internal/oauth"
	"github.com/joshp123/gohome/internal/rate"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// MetricsRegistry builds a registry from plugin collectors.
func MetricsRegistry(plugins []*ObservedPlugin) *prometheus.Registry {
	registry := prometheus.NewRegistry()

	for _, collector := range oauth.MetricsCollectors() {
		registry.MustRegister(collector)
	}
	for _, collector := range rate.MetricsCollectors() {
		registry.MustRegister(collector)
	}

	for _, plugin := range plugins {
		for _, collector := range plugin.Collectors() {
			registry.MustRegister(collector)
		}
	}

	return registry
}

// CollectPresent omits optional scalar readings represented internally by NaN.
func CollectPresent(collector prometheus.Collector, ch chan<- prometheus.Metric) {
	if gauge, ok := collector.(prometheus.Gauge); ok {
		var metric dto.Metric
		if gauge.Write(&metric) != nil || math.IsNaN(metric.GetGauge().GetValue()) {
			return
		}
	}
	collector.Collect(ch)
}

// BoolMetricValue is how a yes or no is stored: 1 or 0.
func BoolMetricValue(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

// EmitMetricIfPresent sends a reading the source gave. A missing one stays absent; it is not zero.
func EmitMetricIfPresent[T int | int32 | int64 | uint32 | uint64 | float64](ch chan<- prometheus.Metric, desc *prometheus.Desc, kind prometheus.ValueType, value *T, labels ...string) {
	if value != nil {
		ch <- prometheus.MustNewConstMetric(desc, kind, float64(*value), labels...)
	}
}

func EmitBoolMetricIfPresent(ch chan<- prometheus.Metric, desc *prometheus.Desc, value *bool, labels ...string) {
	if value != nil {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, BoolMetricValue(*value), labels...)
	}
}
