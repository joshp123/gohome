package growatt

import (
	"time"

	v1 "github.com/joshp123/gohome/proto/gen/plugins/growatt/v1"
)

type Plant struct {
	ID     int64
	Name   string
	Status int32
}

type PlantEnergy struct {
	Inverter         inverterReading
	TodayEnergyKWh   *float64
	MonthlyEnergyKWh *float64
	YearlyEnergyKWh  *float64
	TotalEnergyKWh   *float64
	Timezone         string
}

// inverterReading is one report from the inverter. It reports every five minutes, and stops at night.
type inverterReading struct {
	telemetry   *v1.InverterTelemetry
	outputWatts float64
	readAt      time.Time
}

// current says whether the reading still describes the inverter now.
func (r inverterReading) current() bool {
	return time.Since(r.readAt) <= 15*time.Minute
}
