package sos

import (
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/timeutil"
)

type CreateSOSRequest struct {
	DisasterRefID  string    `json:"disaster_ref_id" binding:"required,uuid"`
	ReporterMobile string    `json:"reporter_mobile"`
	Message        string    `json:"message"`
	Location       *Location `json:"location"`
}

type Location struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type SOSResponse struct {
	TrackingID     string    `json:"tracking_id"`
	Location       *Location `json:"location,omitempty"`
	ReporterMobile string    `json:"reporter_mobile,omitempty"`
	Message        string    `json:"message,omitempty"`
	Status         string    `json:"status"`
	ReportCount    int32     `json:"report_count"`
	CreatedAt      string    `json:"created_at"`
}

// SOSMapPointResponse is the public-map representation of one SOS request:
// masked coordinates only, never reporter mobile, message, or tracking id.
type SOSMapPointResponse struct {
	Type        string  `json:"type"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	Status      string  `json:"status"`
	ReportCount int32   `json:"report_count"`
	CreatedAt   string  `json:"created_at"`
}

// SOSMapClusterResponse is one aggregated cluster at low zoom.
type SOSMapClusterResponse struct {
	Type      string  `json:"type"`
	Count     int64   `json:"count"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func toSOSMapPointResponse(p *SOSMapPoint) SOSMapPointResponse {
	return SOSMapPointResponse{
		Type:        "point",
		Latitude:    p.Latitude,
		Longitude:   p.Longitude,
		Status:      p.Status,
		ReportCount: p.ReportCount,
		CreatedAt:   timeutil.FormatUTC(p.CreatedAt),
	}
}

func toSOSMapClusterResponse(c *SOSMapCluster) SOSMapClusterResponse {
	return SOSMapClusterResponse{
		Type:      "cluster",
		Count:     c.Count,
		Latitude:  c.Latitude,
		Longitude: c.Longitude,
	}
}

func toSOSResponse(s *SOS) SOSResponse {
	resp := SOSResponse{
		TrackingID:     s.TrackingID.String(),
		ReporterMobile: s.ReporterMobile,
		Message:        s.Message,
		Status:         s.Status,
		ReportCount:    s.ReportCount,
		CreatedAt:      timeutil.FormatUTC(s.CreatedAt),
	}
	if s.Latitude != nil && s.Longitude != nil {
		resp.Location = &Location{Latitude: s.Latitude, Longitude: s.Longitude}
	}
	return resp
}
