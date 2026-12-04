package reliefrequest

import (
	"context"

	"github.com/google/uuid"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
)

var ErrInvalidDisasterRef = apperror.BadRequest("invalid_request_body", "disaster_ref_id must be a valid UUID")

var validUrgency = map[string]struct{}{
	"low":    {},
	"medium": {},
	"high":   {},
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) CreateReliefRequest(ctx context.Context, req CreateReliefRequestRequest) (*ReliefRequest, error) {
	logger := logging.FromContext(ctx)
	logger.Debug("create relief request",
		"disaster_ref_id", req.DisasterRefID,
		"category_code", req.CategoryCode,
		"urgency", req.Urgency,
	)

	if err := req.Validate(); err != nil {
		return nil, err
	}
	if _, ok := validUrgency[req.Urgency]; !ok {
		return nil, apperror.BadRequest("invalid_request_body", "urgency must be one of: low, medium, high")
	}

	refID, err := uuid.Parse(req.DisasterRefID)
	if err != nil {
		return nil, ErrInvalidDisasterRef
	}

	disasterID, err := s.repository.GetDisasterIDByRefID(ctx, refID)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("resolve disaster for relief request", "error", err)
		}
		return nil, err
	}

	category, err := s.repository.GetCategoryByCode(ctx, disasterID, req.CategoryCode)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("resolve relief request category", "error", err, "category_code", req.CategoryCode)
		}
		return nil, err
	}

	rr := &ReliefRequest{
		DisasterID:    disasterID,
		DisasterRefID: refID,
		CategoryID:    category.ID,
		CategoryCode:  category.Code,
		CategoryName:  category.Name,
		Description:   req.Description,
		Urgency:       req.Urgency,
		PeopleCount:   req.PeopleCount,
		Address:       req.Address,
		ContactMobile: req.ContactMobile,
		RequesterName: req.RequesterName,
	}
	if req.Location != nil {
		rr.Latitude = req.Location.Latitude
		rr.Longitude = req.Location.Longitude
	}

	if err := s.repository.Create(ctx, rr); err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("create relief request", "error", err)
		}
		return nil, err
	}

	// Create RETURNING does not include joined disaster/category public fields.
	rr.DisasterRefID = refID
	rr.CategoryCode = category.Code
	rr.CategoryName = category.Name

	logger.Debug("relief request created", "id", rr.ID, "ref_id", rr.RefID)
	return rr, nil
}

func (s *Service) GetReliefRequestByRefID(ctx context.Context, refID uuid.UUID) (*ReliefRequest, error) {
	logger := logging.FromContext(ctx)

	rr, err := s.repository.GetByRefID(ctx, refID)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("get relief request by ref id", "error", err, "ref_id", refID)
		}
		return nil, err
	}

	logger.Debug("relief request retrieved", "id", rr.ID, "ref_id", rr.RefID)
	return rr, nil
}
