package sos

import (
	"time"

	"github.com/google/uuid"
)

const (
	StatusReported = "reported"
	StatusActive   = "active"
	StatusResolved = "resolved"
)

// SOSMapPoint is a single public-map SOS feature. Coordinates are already
// masked (rounded) by the database query; no reporter data is carried.
type SOSMapPoint struct {
	Latitude    float64
	Longitude   float64
	Status      string
	ReportCount int32
	CreatedAt   time.Time
}

// SOSMapCluster is an aggregated group of SOS points at low zoom.
type SOSMapCluster struct {
	Count     int64
	Latitude  float64
	Longitude float64
}

type SOS struct {
	ID             int64
	TrackingID     uuid.UUID
	DisasterID     int32
	Latitude       *float64
	Longitude      *float64
	ReporterMobile string
	Message        string
	Status         string
	ReportCount    int32
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
