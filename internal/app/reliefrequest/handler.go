package reliefrequest

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/response"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/validation"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) CreateReliefRequest(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	var req CreateReliefRequestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Warn("create relief request: invalid request body", "error", err)
		response.Error(c, apperror.BadRequest("invalid_request_body", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	result, err := h.service.CreateReliefRequest(c.Request.Context(), req)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("create relief request failed", "error", err)
		}
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusCreated, toReliefRequestResponse(result))
}

func (h *Handler) GetReliefRequestByRefID(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	refID, err := uuid.Parse(c.Param("ref_id"))
	if err != nil {
		response.Error(c, apperror.BadRequest("invalid_id", "relief request ref_id must be a valid UUID"))
		return
	}

	result, err := h.service.GetReliefRequestByRefID(c.Request.Context(), refID)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("get relief request failed", "ref_id", refID, "error", err)
		}
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusOK, toReliefRequestResponse(result))
}
