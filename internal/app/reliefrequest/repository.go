package reliefrequest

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
)

var (
	ErrDisasterNotFound       = apperror.NotFound("disaster_not_found", "disaster not found")
	ErrReliefRequestNotFound  = apperror.NotFound("relief_request_not_found", "relief request not found")
	ErrCategoryNotFound       = apperror.NotFound("relief_request_category_not_found", "relief request category not found")
)

type Repository interface {
	Create(ctx context.Context, r *ReliefRequest) error
	GetByRefID(ctx context.Context, refID uuid.UUID) (*ReliefRequest, error)
	GetCategory(ctx context.Context, disasterID int32, categoryCode string, categoryID int32) (*Category, error)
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

func (r *PostgresRepository) GetCategory(ctx context.Context, disasterID int32, categoryCode string, categoryID int32) (*Category, error) {
	row, err := r.queries.GetReliefRequestCategory(ctx, sqlcgen.GetReliefRequestCategoryParams{
		DisasterID:   disasterID,
		CategoryCode: categoryCode,
		CategoryID:   categoryID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrCategoryNotFound
		}
		return nil, database.TranslateError(err)
	}

	return &Category{
		ID:         row.ID,
		DisasterID: row.DisasterID,
		Code:       row.Code,
		Name:       row.Name,
	}, nil
}

func (r *PostgresRepository) Create(ctx context.Context, req *ReliefRequest) error {
	row, err := r.queries.CreateReliefRequest(ctx, sqlcgen.CreateReliefRequestParams{
		DisasterID:    req.DisasterID,
		CategoryID:    req.CategoryID,
		Description:   database.NullableString(req.Description),
		Urgency:       sqlcgen.ReliefRequestUrgency(req.Urgency),
		PeopleCount:   req.PeopleCount,
		Location:      pointGeoJSON(req.Longitude, req.Latitude),
		Address:       database.NullableString(req.Address),
		ContactMobile: database.NullableString(req.ContactMobile),
		RequesterName: database.NullableString(req.RequesterName),
	})
	if err != nil {
		return database.TranslateError(err)
	}

	req.ID = row.ID
	req.RefID = row.RefID
	req.DisasterID = row.DisasterID
	req.CategoryID = row.CategoryID
	req.Description = database.TextValue(row.Description)
	req.Urgency = string(row.Urgency)
	req.Status = string(row.Status)
	req.PeopleCount = row.PeopleCount
	req.Latitude, req.Longitude = coordinatesFromGeometry(row.Location)
	req.Address = database.TextValue(row.Address)
	req.ContactMobile = database.TextValue(row.ContactMobile)
	req.RequesterName = database.TextValue(row.RequesterName)
	req.CreatedBy = database.TextValue(row.CreatedBy)
	req.CreatedAt = row.CreatedAt
	req.UpdatedAt = row.UpdatedAt
	return nil
}

func (r *PostgresRepository) GetByRefID(ctx context.Context, refID uuid.UUID) (*ReliefRequest, error) {
	row, err := r.queries.GetReliefRequestByRefID(ctx, refID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrReliefRequestNotFound
		}
		return nil, database.TranslateError(err)
	}

	rr := &ReliefRequest{
		ID:            row.ID,
		RefID:         row.RefID,
		DisasterID:    row.DisasterID,
		DisasterRefID: row.DisasterRefID,
		CategoryID:    row.CategoryID,
		CategoryCode:  row.CategoryCode,
		CategoryName:  row.CategoryName,
		Description:   database.TextValue(row.Description),
		Urgency:       string(row.Urgency),
		Status:        string(row.Status),
		PeopleCount:   row.PeopleCount,
		Address:       database.TextValue(row.Address),
		ContactMobile: database.TextValue(row.ContactMobile),
		RequesterName: database.TextValue(row.RequesterName),
		CreatedBy:     database.TextValue(row.CreatedBy),
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}
	rr.Latitude, rr.Longitude = coordinatesFromGeometry(row.Location)
	return rr, nil
}

// pointGeoJSON builds the GeoJSON Point stored in the location column.
// Coordinates are ordered as [longitude, latitude] per the GeoJSON spec.
// Returns an empty string when no location is provided, which inserts a NULL location.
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

// coordinatesFromGeometry reads latitude/longitude out of a PostGIS geometry
// returned as GeoJSON text. A NULL/empty geometry yields nil values.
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
