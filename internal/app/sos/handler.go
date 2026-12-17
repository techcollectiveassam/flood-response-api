package sos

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

const sosMapCacheControl = "public, max-age=60, s-maxage=60"

var (
	sosMapDefaultStatuses = []string{StatusReported, StatusActive}
	sosMapAllowedStatuses = []string{StatusReported, StatusActive, StatusResolved}
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) CreateSOS(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	var req CreateSOSRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Warn("create sos: invalid request body", "error", err)
		response.Error(c, apperror.BadRequest("invalid_request_body", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	result, created, err := h.service.CreateSOS(c.Request.Context(), req)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("create sos failed", "error", err)
		}
		response.Error(c, err)
		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	response.Data(c, status, toSOSResponse(result))
}

func (h *Handler) ListSOS(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	var query pagination.Query
	if err := c.ShouldBindQuery(&query); err != nil {
		logger.Warn("list sos: invalid query params", "error", err)
		response.Error(c, apperror.BadRequest("invalid_query_params", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	page, limit, err := pagination.Resolve(query, pagination.FromContext(c))
	if err != nil {
		response.Error(c, err)
		return
	}

	result, err := h.service.ListSOS(c.Request.Context(), page, limit)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("list sos failed", "error", err)
		}
		response.Error(c, err)
		return
	}

	items := make([]SOSResponse, 0, len(result.Items))
	for _, s := range result.Items {
		items = append(items, toSOSResponse(s))
	}

	paginationResp := response.Pagination{
		Page:       page,
		Limit:      limit,
		Total:      result.Total,
		TotalPages: pagination.TotalPages(result.Total, limit),
	}
	response.Paginated(c, http.StatusOK, items, paginationResp)
}

func (h *Handler) ListSOSMap(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())

	params, err := mapapi.Parse(
		c.Query("disaster_ref_id"),
		c.Query("bbox"),
		c.Query("zoom"),
		c.Query("status"),
		sosMapDefaultStatuses,
		sosMapAllowedStatuses,
	)
	if err != nil {
		logger.Warn("list sos map: invalid query params", "error", err)
		response.Error(c, err)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	result, err := h.service.ListSOSMap(ctx, params)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("list sos map failed", "error", err)
		}
		response.Error(c, err)
		return
	}

	if result.Clustered {
		items := make([]SOSMapClusterResponse, 0, len(result.Clusters))
		for _, cluster := range result.Clusters {
			items = append(items, toSOSMapClusterResponse(cluster))
		}
		writeSOSMapResponse(c, items, result.Matching, result.Truncated)
		return
	}

	items := make([]SOSMapPointResponse, 0, len(result.Points))
	for _, point := range result.Points {
		items = append(items, toSOSMapPointResponse(point))
	}
	writeSOSMapResponse(c, items, result.Matching, result.Truncated)
}

// writeSOSMapResponse applies the byte budget, then writes the {data, meta}
// envelope with ETag/Cache-Control handling.
func writeSOSMapResponse[T any](c *gin.Context, items []T, matching int64, truncated bool) {
	items, trimmed := response.TrimToBudget(items, mapapi.MaxUncompressedBytes)
	truncated = truncated || trimmed

	dataJSON, err := json.Marshal(items)
	if err != nil {
		response.Error(c, apperror.Internal(apperror.CodeInternalError, "internal server error"))
		return
	}
	mapapi.Write(c, http.StatusOK, dataJSON, len(items), matching, truncated, sosMapCacheControl)
}

func (h *Handler) GetSOSByTrackingID(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())
	trackingID, err := uuid.Parse(c.Param("tracking_id"))
	if err != nil {
		response.Error(c, ErrSOSNotFound)
		return
	}

	result, err := h.service.GetSOSByTrackingID(c.Request.Context(), trackingID)
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("get sos by tracking id failed", "error", err)
		}
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusOK, toSOSResponse(result))
}
