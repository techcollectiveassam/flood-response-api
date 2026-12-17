package affectedarea

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/map"
)

var (
	ErrDisasterNotFound     = apperror.NotFound("disaster_not_found", "disaster not found")
	ErrAffectedAreaNotFound = apperror.NotFound("affected_area_not_found", "affected area not found")
)

type Repository interface {
	WithTx(ctx context.Context, fn func(Repository) error) error
	CreateArea(ctx context.Context, area *AffectedArea) error
	CreateReport(ctx context.Context, report *AffectedAreaReport) error
	UpdateAreaSeverity(ctx context.Context, id int64, severity string) error
	IncrementReportCount(ctx context.Context, id int64) error
	ListAffectedAreas(ctx context.Context, page, limit int) ([]*AffectedArea, int64, error)
	ListAffectedAreasMap(ctx context.Context, disasterID int32, statuses []string, bbox mapapi.BBox, tolerance float64, limit int) ([]*AffectedAreaMapItem, int64, error)
	GetAffectedAreaByRefID(ctx context.Context, refID uuid.UUID) (*AffectedArea, error)
	GetDisasterIDByRefID(ctx context.Context, refID uuid.UUID) (int32, error)
}

type PostgresRepository struct {
	pool    *pgxpool.Pool
	queries *sqlcgen.Queries
}

func NewRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{
		pool:    pool,
		queries: sqlcgen.New(pool),
	}
}

func (r *PostgresRepository) WithTx(ctx context.Context, fn func(Repository) error) error {
	if r.pool == nil {
		return apperror.Internal("nested_transaction", "WithTx cannot be called inside an existing transaction")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())

	if err := fn(&PostgresRepository{queries: sqlcgen.New(tx)}); err != nil {
		return err
	}

	return database.TranslateError(tx.Commit(ctx))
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

func (r *PostgresRepository) CreateArea(ctx context.Context, area *AffectedArea) error {
	result, err := r.queries.CreateAffectedArea(ctx, sqlcgen.CreateAffectedAreaParams{
		Description:        database.NullableString(area.Description),
		DisasterID:         area.DisasterID,
		Location:           database.NullableString(area.Location),
		Column4:            area.Geometry,
		Latitude:           area.Latitude,
		Longitude:          area.Longitude,
		Severity:           sqlcgen.AffectedAreaSeverity(area.Severity),
		VerificationStatus: sqlcgen.AffectedAreaVerificationStatus(area.VerificationStatus),
	})
	if err != nil {
		return database.TranslateError(err)
	}

	area.ID = result.ID
	area.RefID = result.RefID
	area.Description = database.TextValue(result.Description)
	area.DisasterID = result.DisasterID
	area.Location = database.TextValue(result.Location)
	area.Geometry = database.GeometryToText(result.Geometry)
	area.Latitude = result.Latitude
	area.Longitude = result.Longitude
	area.Severity = string(result.Severity)
	area.VerificationStatus = string(result.VerificationStatus)
	area.ReportCount = int64(result.ReportCount)
	return nil
}

func (r *PostgresRepository) CreateReport(ctx context.Context, report *AffectedAreaReport) error {
	result, err := r.queries.CreateAffectedAreaReport(ctx, sqlcgen.CreateAffectedAreaReportParams{
		AreaID:          report.AreaID,
		Description:     database.NullableString(report.Description),
		LocationPayload: report.LocationPayload,
		Severity:        sqlcgen.AffectedAreaSeverity(report.Severity),
		ReporterName:    database.NullableString(report.ReporterName),
		ReporterMobile:  database.NullableString(report.ReporterMobile),
	})
	if err != nil {
		return database.TranslateError(err)
	}

	report.ID = result.ID
	report.RefID = result.RefID
	report.AreaID = result.AreaID
	report.Description = database.TextValue(result.Description)
	report.LocationPayload = result.LocationPayload
	report.Severity = string(result.Severity)
	report.ReporterName = database.TextValue(result.ReporterName)
	report.ReporterMobile = database.TextValue(result.ReporterMobile)
	report.CreatedAt = result.CreatedAt
	return nil
}

func (r *PostgresRepository) UpdateAreaSeverity(ctx context.Context, id int64, severity string) error {
	_, err := r.queries.UpdateAreaSeverity(ctx, sqlcgen.UpdateAreaSeverityParams{
		ID:      id,
		Column2: sqlcgen.AffectedAreaSeverity(severity),
	})
	return database.TranslateError(err)
}

func (r *PostgresRepository) IncrementReportCount(ctx context.Context, id int64) error {
	_, err := r.queries.IncrementReportCount(ctx, id)
	return database.TranslateError(err)
}

func (r *PostgresRepository) ListAffectedAreas(ctx context.Context, page, limit int) ([]*AffectedArea, int64, error) {
	result, err := r.queries.ListAffectedAreas(ctx, sqlcgen.ListAffectedAreasParams{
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

	areas := make([]*AffectedArea, len(result))
	for i, area := range result {
		areas[i] = &AffectedArea{
			ID:                 area.ID,
			RefID:              area.RefID,
			Description:        database.TextValue(area.Description),
			DisasterID:         area.DisasterID,
			DisasterRefID:      area.DisasterRefID,
			Location:           database.TextValue(area.Location),
			Geometry:           database.GeometryToText(area.Geometry),
			Latitude:           area.Latitude,
			Longitude:          area.Longitude,
			Severity:           string(area.Severity),
			VerificationStatus: string(area.VerificationStatus),
			ReportCount:        int64(area.ReportCount),
		}
	}

	return areas, total, nil
}

// geometryJSON renders a sqlc-scanned GeoJSON value (string, []byte, or a
// decoded JSON value) back to JSON text.
func geometryJSON(value any) string {
	if text := database.GeometryToText(value); text != "" {
		return text
	}
	if value == nil {
		return ""
	}
	b, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(b)
}

func (r *PostgresRepository) ListAffectedAreasMap(ctx context.Context, disasterID int32, statuses []string, bbox mapapi.BBox, tolerance float64, limit int) ([]*AffectedAreaMapItem, int64, error) {
	rows, err := r.queries.ListAffectedAreasMap(ctx, sqlcgen.ListAffectedAreasMapParams{
		DisasterID:       disasterID,
		Column2:          statuses,
		StMakeenvelope:   bbox.MinLng,
		StMakeenvelope_2: bbox.MinLat,
		StMakeenvelope_3: bbox.MaxLng,
		StMakeenvelope_4: bbox.MaxLat,
		Column7:          tolerance,
		Limit:            int32(limit),
	})
	if err != nil {
		return nil, 0, database.TranslateError(err)
	}

	items := make([]*AffectedAreaMapItem, len(rows))
	var matching int64
	for i, row := range rows {
		items[i] = &AffectedAreaMapItem{
			RefID:              row.RefID,
			DisasterRefID:      row.DisasterRefID,
			Location:           database.TextValue(row.Location),
			Geometry:           geometryJSON(row.Geometry),
			Severity:           row.Severity,
			VerificationStatus: row.VerificationStatus,
			ReportCount:        int64(row.ReportCount),
		}
		matching = row.MatchingTotal
	}
	return items, matching, nil
}

func (r *PostgresRepository) GetAffectedAreaByRefID(ctx context.Context, refID uuid.UUID) (*AffectedArea, error) {
	result, err := r.queries.GetAffectedAreaByRefID(ctx, refID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAffectedAreaNotFound
		}
		return nil, database.TranslateError(err)
	}

	return &AffectedArea{
		ID:                 result.ID,
		RefID:              result.RefID,
		Description:        database.TextValue(result.Description),
		DisasterID:         result.DisasterID,
		DisasterRefID:      result.DisasterRefID,
		Location:           database.TextValue(result.Location),
		Geometry:           database.GeometryToText(result.Geometry),
		Latitude:           result.Latitude,
		Longitude:          result.Longitude,
		Severity:           string(result.Severity),
		VerificationStatus: string(result.VerificationStatus),
		ReportCount:        int64(result.ReportCount),
	}, nil
}
