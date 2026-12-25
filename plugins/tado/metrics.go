package tado

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// MetricsCollector reads zones, zone states and weather on each scrape.
type MetricsCollector struct {
	client *Client

	mu         sync.Mutex
	lastReadAt time.Time
}

func NewMetricsCollector(client *Client) *MetricsCollector {
	return &MetricsCollector{client: client}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range observationDescriptors {
		ch <- desc
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := c.collectHome(ctx, ch); err != nil {
		log.Printf("tado source read failed: %v", err)
		emitObservation(ch, scrapeSuccess, 0)
	} else {
		c.lastReadAt = time.Now()
		emitObservation(ch, scrapeSuccess, 1)
	}
	if !c.lastReadAt.IsZero() {
		emitObservation(ch, lastSuccess, float64(c.lastReadAt.Unix()))
	}
}

func (c *MetricsCollector) collectHome(ctx context.Context, ch chan<- prometheus.Metric) error {
	zones, err := c.client.Zones(ctx)
	if err != nil {
		return err
	}
	states, err := c.client.ZoneStates(ctx)
	if err != nil {
		return err
	}
	for _, zone := range zones {
		for _, device := range zone.Devices {
			collectDeviceObservations(ch, device, zone.Name)
		}
		if state, ok := states[zone.ID]; ok {
			collectZoneObservations(ch, state, strconv.Itoa(zone.ID), zone.Name)
		}
	}

	// The rooms are what this source is for, so a missing forecast does not fail the read.
	weather, err := c.client.Weather(ctx)
	if err != nil {
		log.Printf("tado weather read failed: %v", err)
		return nil
	}
	emitState(ch, weatherState, weather.WeatherState)
	emitTimestamp(ch, weatherTimestamp, weather.WeatherTimestamp)
	emitNumber(ch, outsideTemperature, weather.OutsideTemperatureCelsius)
	emitTimestamp(ch, outsideTimestamp, weather.OutsideTemperatureTimestamp)
	emitNumber(ch, solarIntensity, weather.SolarIntensityPercent)
	emitTimestamp(ch, solarTimestamp, weather.SolarIntensityTimestamp)
	return nil
}
