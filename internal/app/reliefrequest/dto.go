package reliefrequest

import (
	"strings"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/timeutil"
)

type CreateReliefRequestRequest struct {
	DisasterRefID string    `json:"disaster_ref_id" binding:"required,uuid"`
	CategoryCode  string    `json:"category_code" binding:"required"`
	Urgency       string    `json:"urgency" binding:"required,oneof=low medium high"`
	Description   string    `json:"description"`
	PeopleCount   *int32    `json:"people_count"`
	Location      *Location `json:"location"`
	Address       string    `json:"address"`
	ContactMobile string    `json:"contact_mobile"`
	RequesterName string    `json:"requester_name"`
}

type Location struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func (r CreateReliefRequestRequest) Validate() error {
	hasMobile := strings.TrimSpace(r.ContactMobile) != ""
	hasLocation := r.Location != nil && (r.Location.Latitude != nil || r.Location.Longitude != nil)
	if !hasMobile && !hasLocation {
		return apperror.BadRequest("invalid_request_body", "either contact_mobile or location is required")
	}
	if r.PeopleCount != nil && *r.PeopleCount < 0 {
		return apperror.BadRequest("invalid_request_body", "people_count must be non-negative")
	}
	if err := validateLocation(r.Location); err != nil {
		return err
	}
	return nil
}

func validateLocation(location *Location) error {
	if location == nil {
		return nil
	}
	hasLatitude := location.Latitude != nil
	hasLongitude := location.Longitude != nil
	if hasLatitude != hasLongitude {
		return apperror.BadRequest("invalid_location", "latitude and longitude must be provided together")
	}
	if hasLatitude {
		if *location.Latitude < -90 || *location.Latitude > 90 ||
			*location.Longitude < -180 || *location.Longitude > 180 {
			return apperror.BadRequest("invalid_location", "latitude must be within -90..90 and longitude within -180..180")
		}
	}
	return nil
}

type ReliefRequestResponse struct {
	RefID         string           `json:"ref_id"`
	DisasterRefID string           `json:"disaster_ref_id"`
	Category      CategoryResponse `json:"category"`
	Urgency       string           `json:"urgency"`
	Status        string           `json:"status"`
	Description   string           `json:"description,omitempty"`
	PeopleCount   *int32           `json:"people_count,omitempty"`
	Location      *Location        `json:"location,omitempty"`
	Address       string           `json:"address,omitempty"`
	ContactMobile string           `json:"contact_mobile,omitempty"`
	RequesterName string           `json:"requester_name,omitempty"`
	CreatedAt     string           `json:"created_at"`
	UpdatedAt     string           `json:"updated_at"`
}

type CategoryResponse struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func toReliefRequestResponse(r *ReliefRequest) ReliefRequestResponse {
	resp := ReliefRequestResponse{
		RefID:         r.RefID.String(),
		DisasterRefID: r.DisasterRefID.String(),
		Category: CategoryResponse{
			Code: r.CategoryCode,
			Name: r.CategoryName,
		},
		Urgency:       r.Urgency,
		Status:        r.Status,
		Description:   r.Description,
		PeopleCount:   r.PeopleCount,
		Address:       r.Address,
		ContactMobile: r.ContactMobile,
		RequesterName: r.RequesterName,
		CreatedAt:     timeutil.FormatUTC(r.CreatedAt),
		UpdatedAt:     timeutil.FormatUTC(r.UpdatedAt),
	}
	if r.Latitude != nil && r.Longitude != nil {
		resp.Location = &Location{Latitude: r.Latitude, Longitude: r.Longitude}
	}
	return resp
}
