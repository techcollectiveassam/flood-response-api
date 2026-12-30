// Package mapapi implements the public situation-map API contract shared by
// the SOS and affected-area map endpoints: request parsing and validation,
// map limits, and the {data, meta} response envelope.
package mapapi

import (
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
)

// ClusterCutoffZoom is the zoom level below which SOS points are returned as
// clusters instead of individual points. the
// server enforces it so payload size and masking stay guaranteed.
const ClusterCutoffZoom = 12

const MaxZoom = 22

// MaxFeatures caps the number of returned features per response. The data
// layer fetches one extra row so callers can detect truncation.
const MaxFeatures = 2000

// MaxUncompressedBytes bounds the marshaled data payload. Typical GeoJSON
// compresses to roughly a third of this, keeping gzipped responses within
// the ~300KB budget.
const MaxUncompressedBytes = 900 * 1024

type BBox struct {
	MinLng float64
	MinLat float64
	MaxLng float64
	MaxLat float64
}

type Params struct {
	DisasterRefID uuid.UUID
	BBox          BBox
	Zoom          int
	Statuses      []string
}

// Clustered reports whether SOS data at this zoom should be clustered.
func (p Params) Clustered() bool {
	return p.Zoom < ClusterCutoffZoom
}

// CellSize returns the cluster grid cell size in degrees for a zoom level:
// a quarter of a map tile at that zoom.
func CellSize(zoom int) float64 {
	return 360.0 / math.Pow(2, float64(zoom)) / 4
}

// SimplifyTolerance returns the PostGIS simplification tolerance in degrees
// for a zoom level: roughly two screen pixels at that zoom.
func SimplifyTolerance(zoom int) float64 {
	return 360.0 / (math.Pow(2, float64(zoom)) * 256) * 2
}

// Parse validates the raw query values. statusRaw is a comma-separated list;
// when empty, defaults are used. Every value must be in allowed.
func Parse(disasterRefIDRaw, bboxRaw, zoomRaw, statusRaw string, defaults, allowed []string) (Params, error) {
	refID, err := uuid.Parse(strings.TrimSpace(disasterRefIDRaw))
	if err != nil {
		return Params{}, apperror.BadRequest("invalid_query_params", "disaster_ref_id is required and must be a valid UUID")
	}

	bbox, err := parseBBox(bboxRaw)
	if err != nil {
		return Params{}, err
	}

	zoom, err := strconv.Atoi(strings.TrimSpace(zoomRaw))
	if err != nil || zoom < 0 || zoom > MaxZoom {
		return Params{}, apperror.BadRequest("invalid_query_params", "zoom is required and must be an integer between 0 and 22")
	}

	statuses, err := parseStatuses(statusRaw, defaults, allowed)
	if err != nil {
		return Params{}, err
	}

	return Params{
		DisasterRefID: refID,
		BBox:          bbox,
		Zoom:          zoom,
		Statuses:      statuses,
	}, nil
}

func parseBBox(raw string) (BBox, error) {
	invalid := func(msg string) error {
		return apperror.BadRequest("invalid_query_params", msg)
	}

	parts := strings.Split(raw, ",")
	if len(parts) != 4 {
		return BBox{}, invalid("bbox is required and must be minLng,minLat,maxLng,maxLat")
	}

	values := make([]float64, 4)
	for i, part := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return BBox{}, invalid("bbox is required and must be minLng,minLat,maxLng,maxLat")
		}
		values[i] = v
	}

	bbox := BBox{MinLng: values[0], MinLat: values[1], MaxLng: values[2], MaxLat: values[3]}
	if bbox.MinLng < -180 || bbox.MaxLng > 180 || bbox.MinLat < -90 || bbox.MaxLat > 90 {
		return BBox{}, invalid("bbox coordinates out of range: longitude -180..180, latitude -90..90")
	}
	if bbox.MinLng > bbox.MaxLng || bbox.MinLat > bbox.MaxLat {
		return BBox{}, invalid("bbox min values must be less than or equal to max values")
	}
	return bbox, nil
}

func parseStatuses(raw string, defaults, allowed []string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		out := make([]string, len(defaults))
		copy(out, defaults)
		return out, nil
	}

	allowedSet := make(map[string]bool, len(allowed))
	for _, s := range allowed {
		allowedSet[s] = true
	}

	seen := make(map[string]bool)
	statuses := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		s := strings.TrimSpace(part)
		if s == "" {
			return nil, apperror.BadRequest("invalid_query_params", "status contains an empty value")
		}
		if !allowedSet[s] {
			return nil, apperror.BadRequest("invalid_query_params", "status contains unsupported value: "+s)
		}
		if !seen[s] {
			seen[s] = true
			statuses = append(statuses, s)
		}
	}
	return statuses, nil
}
