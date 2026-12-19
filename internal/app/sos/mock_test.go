package sos

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/map"
)

type mockRepository struct {
	findDuplicateResult *SOS
	findDuplicateErr    error
	incrementErr        error
	createErr           error
	listResults         []*SOS
	listTotal           int64
	listErr             error
	mapPoints           []*SOSMapPoint
	mapClusters         []*SOSMapCluster
	mapMatching         int64
	mapErr              error
	mapStatuses         []string
	getByTrackingResult *SOS
	getByTrackingErr    error
	resolveErr          error

	getByTrackingCalls  int
	getByTrackingID     uuid.UUID
	findDuplicateCalled bool
	findDuplicateMobile string
	findDuplicateGeom   string
	findDuplicateRadius float64
	incrementCalls      int
	createCalls         int
	resolveCalls        int
	resolvedRefID       uuid.UUID
}

func (m *mockRepository) Create(ctx context.Context, sos *SOS) error {
	m.createCalls++
	if m.createErr != nil {
		return m.createErr
	}
	sos.ID = 1
	sos.Status = StatusReported
	sos.CreatedAt = time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	return nil
}

func (m *mockRepository) GetDisasterIDByRefID(ctx context.Context, refID uuid.UUID) (int32, error) {
	m.resolveCalls++
	m.resolvedRefID = refID
	if m.resolveErr != nil {
		return 0, m.resolveErr
	}
	return 7, nil
}

func (m *mockRepository) FindDuplicate(ctx context.Context, disasterID int32, mobile, geometry string, radiusMeters float64) (*SOS, error) {
	m.findDuplicateCalled = true
	m.findDuplicateMobile = mobile
	m.findDuplicateGeom = geometry
	m.findDuplicateRadius = radiusMeters
	if m.findDuplicateErr != nil {
		return nil, m.findDuplicateErr
	}
	return m.findDuplicateResult, nil
}

func (m *mockRepository) IncrementReportCount(ctx context.Context, id int64) (*SOS, error) {
	m.incrementCalls++
	if m.incrementErr != nil {
		return nil, m.incrementErr
	}
	s := *m.findDuplicateResult
	s.ReportCount++
	return &s, nil
}

func (m *mockRepository) ListSOS(ctx context.Context, page, limit int) ([]*SOS, int64, error) {
	if m.listErr != nil {
		return nil, 0, m.listErr
	}
	return m.listResults, m.listTotal, nil
}

func (m *mockRepository) ListSOSMapPoints(ctx context.Context, disasterID int32, statuses []string, bbox mapapi.BBox, limit int) ([]*SOSMapPoint, int64, error) {
	m.mapStatuses = statuses
	if m.mapErr != nil {
		return nil, 0, m.mapErr
	}
	return m.mapPoints, m.mapMatching, nil
}

func (m *mockRepository) ListSOSMapClusters(ctx context.Context, disasterID int32, statuses []string, bbox mapapi.BBox, cellSize float64, limit int) ([]*SOSMapCluster, int64, error) {
	m.mapStatuses = statuses
	if m.mapErr != nil {
		return nil, 0, m.mapErr
	}
	return m.mapClusters, m.mapMatching, nil
}

func (m *mockRepository) GetSOSByTrackingID(ctx context.Context, trackingID uuid.UUID) (*SOS, error) {
	m.getByTrackingCalls++
	m.getByTrackingID = trackingID
	if m.getByTrackingErr != nil {
		return nil, m.getByTrackingErr
	}
	return m.getByTrackingResult, nil
}
