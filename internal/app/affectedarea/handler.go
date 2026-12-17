package affectedarea

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/map"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/pagination"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/response"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/validation"
)

const affectedAreaMapCacheControl = "public, max-age=300, s-maxage=300"

var (
	affectedAreaMapDefaultStatuses = []string{StatusReported, StatusInvestigating, StatusVerified, StatusDisputed}
	affectedAreaMapAllowedStatuses = []string{StatusReported, StatusInvestigating, StatusVerified, StatusDisputed, StatusResolved}
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) CreateAffectedArea(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	var req CreateAffectedAreaRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Warn("create affected area: invalid request body", "error", err)
		response.Error(c, apperror.BadRequest("invalid_request_body", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	result, err := h.service.CreateAffectedArea(c.Request.Context(), req)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("create affected area failed", "error", err)
		}
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusCreated, result)
}

func (h *Handler) ListAffectedAreas(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	var query pagination.Query
	if err := c.ShouldBindQuery(&query); err != nil {
		logger.Warn("list affected areas: invalid query params", "error", err)
		response.Error(c, apperror.BadRequest("invalid_query_params", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	page, limit, err := pagination.Resolve(query, pagination.FromContext(c))
	if err != nil {
		response.Error(c, err)
		return
	}

	result, err := h.service.ListAffectedAreas(c.Request.Context(), page, limit)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("list affected areas failed", "error", err)
		}
		response.Error(c, err)
		return
	}

	items := make([]AffectedAreaResponse, 0, len(result.Areas))
	for _, area := range result.Areas {
		items = append(items, toAffectedAreaResponse(area))
	}

	paginationResp := response.Pagination{
		Page:       page,
		Limit:      limit,
		Total:      result.Total,
		TotalPages: pagination.TotalPages(result.Total, limit),
	}
	response.Paginated(c, http.StatusOK, items, paginationResp)
}

func (h *Handler) ListAffectedAreasMap(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	params, err := mapapi.Parse(
		c.Query("disaster_ref_id"),
		c.Query("bbox"),
		c.Query("zoom"),
		c.Query("status"),
		affectedAreaMapDefaultStatuses,
		affectedAreaMapAllowedStatuses,
	)
	if err != nil {
		logger.Warn("list affected areas map: invalid query params", "error", err)
		response.Error(c, err)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	result, err := h.service.ListAffectedAreasMap(ctx, params)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("list affected areas map failed", "error", err)
		}
		response.Error(c, err)
		return
	}

	items := make([]AffectedAreaMapResponse, 0, len(result.Areas))
	for _, area := range result.Areas {
		items = append(items, toAffectedAreaMapResponse(area))
	}

	items, trimmed := response.TrimToBudget(items, mapapi.MaxUncompressedBytes)
	truncated := result.Truncated || trimmed

	dataJSON, err := json.Marshal(items)
	if err != nil {
		logger.Error("list affected areas map: marshal response", "error", err)
		response.Error(c, apperror.Internal(apperror.CodeInternalError, "internal server error"))
		return
	}
	mapapi.Write(c, http.StatusOK, dataJSON, len(items), result.Matching, truncated, affectedAreaMapCacheControl)
}

func (h *Handler) GetAffectedArea(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	refID, err := uuid.Parse(c.Param("ref_id"))
	if err != nil {
		logger.Warn("get affected area: invalid ref_id", "ref_id", c.Param("ref_id"))
		response.Error(c, apperror.BadRequest("invalid_id", "affected area ref_id must be a valid UUID"))
		return
	}

	area, err := h.service.GetAffectedAreaByRefID(c.Request.Context(), refID)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("get affected area failed", "ref_id", refID, "error", err)
		}
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusOK, toAffectedAreaResponse(area))
}
