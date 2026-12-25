package growatt

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/joshp123/gohome/internal/core"
	v1 "github.com/joshp123/gohome/proto/gen/plugins/growatt/v1"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	// The inverter reports every five minutes and this source is scraped every minute. Just under five minutes, less
	// than the ten seconds a fetch may take, makes the fifth scrape after a fetch fetch again. At five minutes it
	// would be the sixth, and some reports would never be read.
	growattMinFetchInterval = 4*time.Minute + 50*time.Second
	growattFetchTimeout     = 10 * time.Second
)

var plantLabels = []string{"plant_id", "plant_name"}

var (
	currentPowerDesc = prometheus.NewDesc("gohome_growatt_current_power_watts", "Current power output per plant (watts)", plantLabels, nil)
	todayEnergyDesc  = prometheus.NewDesc("gohome_growatt_today_energy_kwh", "Today's energy per plant (kWh)", plantLabels, nil)
	monthEnergyDesc  = prometheus.NewDesc("gohome_growatt_monthly_energy_kwh", "Monthly energy per plant (kWh)", plantLabels, nil)
	yearEnergyDesc   = prometheus.NewDesc("gohome_growatt_yearly_energy_kwh", "Yearly energy per plant (kWh)", plantLabels, nil)
	totalEnergyDesc  = prometheus.NewDesc("gohome_growatt_total_energy_kwh", "Total lifetime energy per plant (kWh)", plantLabels, nil)
	lastUpdateDesc   = prometheus.NewDesc("gohome_growatt_last_update_timestamp_seconds", "Last update timestamp per plant (epoch seconds)", plantLabels, nil)
	lastSuccessDesc  = prometheus.NewDesc("gohome_growatt_last_success_timestamp_seconds", "Last successful Growatt scrape timestamp (epoch seconds)", nil, nil)
	successDesc      = prometheus.NewDesc("gohome_growatt_scrape_success", "Last scrape success (1=ok, 0=error)", nil, nil)

	inverterDescs = inverterMetricDescs()
)

func inverterMetricDescs() map[v1.InverterQuantity]*prometheus.Desc {
	descs := make(map[v1.InverterQuantity]*prometheus.Desc)
	for quantity, metric := range inverterMetrics {
		descs[quantity] = prometheus.NewDesc(metric.name, metric.help, []string{"plant_id", "plant_name", "serial", "channel"}, nil)
	}
	return descs
}

// MetricsCollector reads the plant at most once per inverter report.
type MetricsCollector struct {
	client *Client

	mu          sync.Mutex
	attemptedAt time.Time
	lastSuccess time.Time
	latest      *plantReading // nil after a failed fetch
}

type plantReading struct {
	plant  Plant
	energy PlantEnergy
}

func NewMetricsCollector(client *Client) *MetricsCollector {
	return &MetricsCollector{client: client}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{currentPowerDesc, todayEnergyDesc, monthEnergyDesc, yearEnergyDesc, totalEnergyDesc, lastUpdateDesc, lastSuccessDesc, successDesc} {
		ch <- desc
	}
	for _, desc := range inverterDescs {
		ch <- desc
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.attemptedAt) >= growattMinFetchInterval {
		c.fetch()
	}
	ch <- prometheus.MustNewConstMetric(successDesc, prometheus.GaugeValue, core.BoolMetricValue(c.latest != nil))
	if !c.lastSuccess.IsZero() {
		ch <- prometheus.MustNewConstMetric(lastSuccessDesc, prometheus.GaugeValue, float64(c.lastSuccess.Unix()))
	}
	if c.latest != nil {
		c.latest.emit(ch)
	}
}

func (c *MetricsCollector) fetch() {
	ctx, cancel := context.WithTimeout(context.Background(), growattFetchTimeout)
	defer cancel()
	reading, err := c.client.readPlant(ctx, 0)
	c.attemptedAt = time.Now()
	c.latest = reading
	if err != nil {
		log.Printf("growatt source read failed: %v", err)
		return
	}
	c.lastSuccess = c.attemptedAt
}

func (r *plantReading) emit(ch chan<- prometheus.Metric) {
	plantID := strconv.FormatInt(r.plant.ID, 10)
	inverter := r.energy.Inverter
	core.EmitMetricIfPresent(ch, todayEnergyDesc, prometheus.GaugeValue, r.energy.TodayEnergyKWh, plantID, r.plant.Name)
	core.EmitMetricIfPresent(ch, monthEnergyDesc, prometheus.GaugeValue, r.energy.MonthlyEnergyKWh, plantID, r.plant.Name)
	core.EmitMetricIfPresent(ch, yearEnergyDesc, prometheus.GaugeValue, r.energy.YearlyEnergyKWh, plantID, r.plant.Name)
	core.EmitMetricIfPresent(ch, totalEnergyDesc, prometheus.GaugeValue, r.energy.TotalEnergyKWh, plantID, r.plant.Name)
	ch <- prometheus.MustNewConstMetric(lastUpdateDesc, prometheus.GaugeValue, float64(inverter.readAt.Unix()), plantID, r.plant.Name)
	if !inverter.current() {
		return
	}
	ch <- prometheus.MustNewConstMetric(currentPowerDesc, prometheus.GaugeValue, inverter.outputWatts, plantID, r.plant.Name)
	for _, reading := range inverter.telemetry.Measurements {
		ch <- prometheus.MustNewConstMetric(inverterDescs[reading.Quantity], prometheus.GaugeValue, reading.Value, plantID, r.plant.Name, inverter.telemetry.Serial, reading.Channel)
	}
}
