package sos

import (
	"context"

	"github.com/google/uuid"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/map"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/pagination"
)

var (
	ErrInvalidSOS         = apperror.BadRequest("invalid_sos", "either reporter_mobile or location is required")
	ErrInvalidLocation    = apperror.BadRequest("invalid_location", "latitude and longitude must be provided together")
	ErrInvalidCoordinate  = apperror.BadRequest("invalid_location", "latitude must be within -90..90 and longitude within -180..180")
	ErrInvalidDisasterRef = apperror.BadRequest("invalid_request_body", "disaster_ref_id must be a valid UUID")
	ErrSOSNotFound        = apperror.NotFound("sos_not_found", "no sos request found for the given tracking id")
)

type Service struct {
	repository            Repository
	duplicateRadiusMeters float64
}

func NewService(repository Repository, duplicateRadiusMeters float64) *Service {
	return &Service{
		repository:            repository,
		duplicateRadiusMeters: duplicateRadiusMeters,
	}
}

// CreateSOS creates a new SOS request or merges it into a duplicate. The
// returned boolean reports whether a new row was created.
func (s *Service) CreateSOS(ctx context.Context, req CreateSOSRequest) (*SOS, bool, error) {
	logger := logging.FromContext(ctx)
	logger.Debug("create sos request",
		"disaster_ref_id", req.DisasterRefID,
		"reporter_mobile", req.ReporterMobile,
	)

	if err := validateCreateSOS(req); err != nil {
		return nil, false, err
	}

	refID, err := uuid.Parse(req.DisasterRefID)
	if err != nil {
		return nil, false, ErrInvalidDisasterRef
	}

	disasterID, err := s.repository.GetDisasterIDByRefID(ctx, refID)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("resolve disaster for sos", "error", err)
		}
		return nil, false, err
	}

	geometry := pointGeoJSON(locationLongitude(req.Location), locationLatitude(req.Location))
	matched, err := s.repository.FindDuplicate(ctx, disasterID, req.ReporterMobile, geometry, s.duplicateRadiusMeters)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("find duplicate sos", "error", err)
		}
		return nil, false, err
	}

	if matched != nil {
		existing, err := s.repository.IncrementReportCount(ctx, matched.ID)
		if err != nil {
			if apperror.HTTPStatus(err) >= 500 {
				logger.Error("increment sos report count", "error", err)
			}
			return nil, false, err
		}

		logger.Debug("duplicate sos merged", "id", existing.ID, "report_count", existing.ReportCount)
		return existing, false, nil
	}

	sosRequest := &SOS{
		DisasterID:     disasterID,
		Latitude:       locationLatitude(req.Location),
		Longitude:      locationLongitude(req.Location),
		ReporterMobile: req.ReporterMobile,
		Message:        req.Message,
		Status:         StatusReported,
	}

	if err := s.repository.Create(ctx, sosRequest); err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("create sos", "error", err)
		}
		return nil, false, err
	}

	logger.Debug("sos created", "id", sosRequest.ID)
	return sosRequest, true, nil
}

func validateCreateSOS(req CreateSOSRequest) error {
	hasMobile := req.ReporterMobile != ""
	hasLocation := req.Location != nil &&
		(req.Location.Latitude != nil || req.Location.Longitude != nil)

	if !hasMobile && !hasLocation {
		return ErrInvalidSOS
	}
	if hasLocation {
		if req.Location.Latitude == nil || req.Location.Longitude == nil {
			return ErrInvalidLocation
		}
		if *req.Location.Latitude < -90 || *req.Location.Latitude > 90 ||
			*req.Location.Longitude < -180 || *req.Location.Longitude > 180 {
			return ErrInvalidCoordinate
		}
	}
	return nil
}

func locationLatitude(location *Location) *float64 {
	if location == nil {
		return nil
	}
	return location.Latitude
}

func locationLongitude(location *Location) *float64 {
	if location == nil {
		return nil
	}
	return location.Longitude
}

func (s *Service) ListSOS(ctx context.Context, page, limit int) (*pagination.Result[*SOS], error) {
	logger := logging.FromContext(ctx)
	sosList, total, err := s.repository.ListSOS(ctx, page, limit)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("list sos", "error", err)
		}
		return nil, err
	}

	logger.Debug("sos listed", "count", len(sosList), "total", total)
	return &pagination.Result[*SOS]{Items: sosList, Total: total}, nil
}

// SOSMapResult is one page of public-map SOS data: either individual
// masked points or low-zoom clusters, never both.
type SOSMapResult struct {
	Points    []*SOSMapPoint
	Clusters  []*SOSMapCluster
	Matching  int64
	Truncated bool
	Clustered bool
}

// ListSOSMap returns every matching SOS with a location inside the bbox,
// capped at mapapi.MaxFeatures. One extra row is fetched to detect
// truncation. Points are newest-first; clusters are largest-first.
func (s *Service) ListSOSMap(ctx context.Context, params mapapi.Params) (*SOSMapResult, error) {
	logger := logging.FromContext(ctx)

	disasterID, err := s.repository.GetDisasterIDByRefID(ctx, params.DisasterRefID)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("list sos map: resolve disaster", "error", err)
		}
		return nil, err
	}

	limit := mapapi.MaxFeatures + 1
	result := &SOSMapResult{Clustered: params.Clustered()}

	if params.Clustered() {
		clusters, matching, err := s.repository.ListSOSMapClusters(ctx, disasterID, params.Statuses, params.BBox, mapapi.CellSize(params.Zoom), limit)
		if err != nil {
			if apperror.HTTPStatus(err) >= 500 {
				logger.Error("list sos map clusters", "error", err)
			}
			return nil, err
		}
		result.Matching = matching
		result.Truncated = len(clusters) > mapapi.MaxFeatures
		result.Clusters = clusters[:min(len(clusters), mapapi.MaxFeatures)]
	} else {
		points, matching, err := s.repository.ListSOSMapPoints(ctx, disasterID, params.Statuses, params.BBox, limit)
		if err != nil {
			if apperror.HTTPStatus(err) >= 500 {
				logger.Error("list sos map points", "error", err)
			}
			return nil, err
		}
		result.Matching = matching
		result.Truncated = len(points) > mapapi.MaxFeatures
		result.Points = points[:min(len(points), mapapi.MaxFeatures)]
	}

	logger.Debug("sos map listed", "zoom", params.Zoom, "clustered", result.Clustered,
		"points", len(result.Points), "clusters", len(result.Clusters),
		"matching", result.Matching, "truncated", result.Truncated)
	return result, nil
}

func (s *Service) GetSOSByTrackingID(ctx context.Context, trackingID uuid.UUID) (*SOS, error) {
	logger := logging.FromContext(ctx)
	sosRequest, err := s.repository.GetSOSByTrackingID(ctx, trackingID)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("get sos by tracking id", "error", err)
		}
		return nil, err
	}
	if sosRequest == nil {
		return nil, ErrSOSNotFound
	}

	logger.Debug("sos retrieved", "id", sosRequest.ID)
	return sosRequest, nil
}
