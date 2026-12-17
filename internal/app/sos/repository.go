package sos

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/map"
)

var ErrDisasterNotFound = apperror.NotFound("disaster_not_found", "disaster not found")

type Repository interface {
	Create(ctx context.Context, sos *SOS) error
	FindDuplicate(ctx context.Context, disasterID int32, mobile, geometry string, radiusMeters float64) (*SOS, error)
	IncrementReportCount(ctx context.Context, id int64) (*SOS, error)
	ListSOS(ctx context.Context, page, limit int) ([]*SOS, int64, error)
	ListSOSMapPoints(ctx context.Context, disasterID int32, statuses []string, bbox mapapi.BBox, limit int) ([]*SOSMapPoint, int64, error)
	ListSOSMapClusters(ctx context.Context, disasterID int32, statuses []string, bbox mapapi.BBox, cellSize float64, limit int) ([]*SOSMapCluster, int64, error)
	GetSOSByTrackingID(ctx context.Context, trackingID uuid.UUID) (*SOS, error)
	GetDisasterIDByRefID(ctx context.Context, refID uuid.UUID) (int32, error)
}

type PostgresRepository struct {
	queries *sqlcgen.Queries
}

func NewRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{
		queries: sqlcgen.New(pool),
	}
}

func (r *PostgresRepository) GetDisasterIDByRefID(ctx context.Context, refID uuid.UUID) (int32, error) {
	id, err := r.queries.GetDisasterIDByRefID(ctx, refID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrDisasterNotFound
		}
		return 0, database.TranslateError(err)
	}
	return id, nil
}

func (r *PostgresRepository) Create(ctx context.Context, sos *SOS) error {
	result, err := r.queries.CreateSOSRequest(ctx, sqlcgen.CreateSOSRequestParams{
		DisasterID:     sos.DisasterID,
		Column2:        pointGeoJSON(sos.Longitude, sos.Latitude),
		ReporterMobile: database.NullableString(sos.ReporterMobile),
		Message:        database.NullableString(sos.Message),
	})
	if err != nil {
		return database.TranslateError(err)
	}

	*sos = *sosFromRow(result.ID, result.TrackingID, result.DisasterID, result.Geometry, result.ReporterMobile, result.Message, result.Status, result.ReportCount, result.CreatedAt, result.UpdatedAt)
	return nil
}

func (r *PostgresRepository) FindDuplicate(ctx context.Context, disasterID int32, mobile, geometry string, radiusMeters float64) (*SOS, error) {
	result, err := r.queries.FindSOSDuplicate(ctx, sqlcgen.FindSOSDuplicateParams{
		DisasterID: disasterID,
		Column2:    mobile,
		Column3:    geometry,
		Column4:    radiusMeters,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, database.TranslateError(err)
	}

	return sosFromRow(result.ID, result.TrackingID, result.DisasterID, result.Geometry, result.ReporterMobile, result.Message, result.Status, result.ReportCount, result.CreatedAt, result.UpdatedAt), nil
}

func (r *PostgresRepository) IncrementReportCount(ctx context.Context, id int64) (*SOS, error) {
	result, err := r.queries.IncrementSOSReportCount(ctx, id)
	if err != nil {
		return nil, database.TranslateError(err)
	}

	return sosFromRow(result.ID, result.TrackingID, result.DisasterID, result.Geometry, result.ReporterMobile, result.Message, result.Status, result.ReportCount, result.CreatedAt, result.UpdatedAt), nil
}

func sosFromRow(id int64, trackingID uuid.UUID, disasterID int32, geometry interface{}, reporterMobile, message *string, status sqlcgen.SosStatus, reportCount int32, createdAt, updatedAt time.Time) *SOS {
	s := &SOS{
		ID:             id,
		TrackingID:     trackingID,
		DisasterID:     disasterID,
		ReporterMobile: database.TextValue(reporterMobile),
		Message:        database.TextValue(message),
		Status:         string(status),
		ReportCount:    reportCount,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}
	s.Latitude, s.Longitude = coordinatesFromGeometry(geometry)
	return s
}

// pointGeoJSON builds the GeoJSON Point the database stores in its geom
// column. Coordinates are ordered as [longitude, latitude] per the GeoJSON
// spec. Returns an empty string when no location is provided, which inserts
// a NULL geom.
func pointGeoJSON(longitude, latitude *float64) string {
	if longitude == nil || latitude == nil {
		return ""
	}

	payload, err := json.Marshal(struct {
		Type        string     `json:"type"`
		Coordinates [2]float64 `json:"coordinates"`
	}{
		Type:        "Point",
		Coordinates: [2]float64{*longitude, *latitude},
	})
	if err != nil {
		return ""
	}

	return string(payload)
}

// coordinatesFromGeometry reads the latitude/longitude back out of the
// database's geom column, which PostGIS returns as GeoJSON text. A NULL geom
// yields nil values.
func coordinatesFromGeometry(value interface{}) (*float64, *float64) {
	geometry := database.GeometryToText(value)
	if geometry == "" {
		return nil, nil
	}

	var payload struct {
		Type        string     `json:"type"`
		Coordinates [2]float64 `json:"coordinates"`
	}
	if err := json.Unmarshal([]byte(geometry), &payload); err != nil {
		return nil, nil
	}
	if payload.Type != "Point" {
		return nil, nil
	}

	latitude := payload.Coordinates[1]
	longitude := payload.Coordinates[0]
	return &latitude, &longitude
}

func (r *PostgresRepository) ListSOS(ctx context.Context, page, limit int) ([]*SOS, int64, error) {
	result, err := r.queries.ListSOSRequests(ctx, sqlcgen.ListSOSRequestsParams{
		Limit:  int32(limit),
		Offset: int32((page - 1) * limit),
	})
	if err != nil {
		return nil, 0, database.TranslateError(err)
	}
	var total int64
	if len(result) > 0 {
		total = result[0].TotalCount
	}

	sosList := make([]*SOS, len(result))
	for i, row := range result {
		sosList[i] = sosFromRow(row.ID, row.TrackingID, row.DisasterID, row.Geometry, row.ReporterMobile, row.Message, row.Status, row.ReportCount, row.CreatedAt, row.UpdatedAt)
	}
	return sosList, total, nil
}

func (r *PostgresRepository) ListSOSMapPoints(ctx context.Context, disasterID int32, statuses []string, bbox mapapi.BBox, limit int) ([]*SOSMapPoint, int64, error) {
	rows, err := r.queries.ListSOSMapPoints(ctx, sqlcgen.ListSOSMapPointsParams{
		DisasterID:       disasterID,
		Column2:          statuses,
		StMakeenvelope:   bbox.MinLng,
		StMakeenvelope_2: bbox.MinLat,
		StMakeenvelope_3: bbox.MaxLng,
		StMakeenvelope_4: bbox.MaxLat,
		Limit:            int32(limit),
	})
	if err != nil {
		return nil, 0, database.TranslateError(err)
	}

	points := make([]*SOSMapPoint, len(rows))
	var matching int64
	for i, row := range rows {
		points[i] = &SOSMapPoint{
			Latitude:    row.Latitude,
			Longitude:   row.Longitude,
			Status:      row.Status,
			ReportCount: row.ReportCount,
			CreatedAt:   row.CreatedAt,
		}
		matching = row.MatchingTotal
	}
	return points, matching, nil
}

func (r *PostgresRepository) ListSOSMapClusters(ctx context.Context, disasterID int32, statuses []string, bbox mapapi.BBox, cellSize float64, limit int) ([]*SOSMapCluster, int64, error) {
	rows, err := r.queries.ListSOSMapClusters(ctx, sqlcgen.ListSOSMapClustersParams{
		DisasterID:       disasterID,
		Column2:          statuses,
		StMakeenvelope:   bbox.MinLng,
		StMakeenvelope_2: bbox.MinLat,
		StMakeenvelope_3: bbox.MaxLng,
		StMakeenvelope_4: bbox.MaxLat,
		Column7:          cellSize,
		Limit:            int32(limit),
	})
	if err != nil {
		return nil, 0, database.TranslateError(err)
	}

	clusters := make([]*SOSMapCluster, len(rows))
	var matching int64
	for i, row := range rows {
		clusters[i] = &SOSMapCluster{
			Count:     row.PointCount,
			Latitude:  row.Latitude,
			Longitude: row.Longitude,
		}
		matching = row.MatchingTotal
	}
	return clusters, matching, nil
}

func (r *PostgresRepository) GetSOSByTrackingID(ctx context.Context, trackingID uuid.UUID) (*SOS, error) {
	result, err := r.queries.GetSOSRequestByTrackingID(ctx, trackingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, database.TranslateError(err)
	}

	return sosFromRow(result.ID, result.TrackingID, result.DisasterID, result.Geometry, result.ReporterMobile, result.Message, result.Status, result.ReportCount, result.CreatedAt, result.UpdatedAt), nil
}
