package domain

import "time"

// ProbeSeries is one probe's line on a graph.
type ProbeSeries struct {
	ProbeId *string
	Channel string
	Name    *string
	TempMin float64
	TempMax float64
	HumiMin float64
	HumiMax float64
	Points  []LogDay
}

type DailyRollup struct {
	Day      time.Time
	DeviceId string
	ProbeId  *string
	Channel  string
	Name     *string
	AvgTemp  float64
	MinTemp  float64
	MaxTemp  float64
	Samples  int
}

// MobilePoint is all a phone draws.
type MobilePoint struct {
	SendTime        time.Time
	TempDisplay     float64
	HumidityDisplay float64
}

type MobileSeries struct {
	ProbeId *string
	Channel string
	Name    *string
	TempMin float64
	TempMax float64
	HumiMin float64
	HumiMax float64
	Points  []MobilePoint
}

type MobileProbe struct {
	Probe
	// Log holds the latest reading of the last day, if any.
	Log []LogDay
}

type MobileDevice struct {
	Device
	Probe             []MobileProbe
	NotificationCount int
}

type ArchiveMonth struct {
	Month     string
	SizeBytes int64
	Restored  bool
}

type RestoreResult struct {
	Month     string
	RowCount  int
	ObjectKey string
}

type RemoveResult struct {
	Month       string
	RemovedRows int
}

type ArchiveTableStatus struct {
	Table             string
	LastExportedMonth *string
	PendingMonths     []string
	OverdueMonths     []string
}

type ArchiveStatus struct {
	CheckedAt           time.Time
	Healthy             bool
	Reasons             []string
	Tables              []ArchiveTableStatus
	LastSuccessfulRunAt *time.Time
}
