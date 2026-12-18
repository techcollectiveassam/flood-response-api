package affectedarea

import (
	"time"

	"github.com/google/uuid"
)

const (
	StatusReported      = "reported"
	StatusInvestigating = "investigating"
	StatusVerified      = "verified"
	StatusDisputed      = "disputed"
	StatusResolved      = "resolved"
)

type AffectedArea struct {
	ID                 int64
	RefID              uuid.UUID
	Description        string
	DisasterID         int32
	DisasterRefID      uuid.UUID
	Location           string
	Geometry           string
	Latitude           *float64
	Longitude          *float64
	Severity           string
	VerificationStatus string
	ReportCount        int64
}

// AffectedAreaMapItem is one public-map affected area. Geometry is a
// GeoJSON string (Point or Polygon), already simplified for the zoom level;
// rows without any geometry never reach the map. There is deliberately no
// location label: the stored label cannot distinguish a place name from a
// text-source free-text description.
type AffectedAreaMapItem struct {
	RefID              uuid.UUID
	DisasterRefID      uuid.UUID
	Geometry           string
	Severity           string
	VerificationStatus string
	ReportCount        int64
}

type AffectedAreaReport struct {
	ID              int64
	RefID           uuid.UUID
	AreaID          int64
	Description     string
	LocationPayload []byte
	Severity        string
	ReporterName    string
	ReporterMobile  string
	CreatedAt       time.Time
}
