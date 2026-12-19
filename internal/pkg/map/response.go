// Map response envelope: {data, meta} with ETag/Cache-Control handling.
package mapapi

import (
	"encoding/json"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/response"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/timeutil"
)

// Meta describes a public map response: how many features were returned
// versus matched the filters, whether the result was capped, and when the
// response was generated.
type Meta struct {
	Returned    int    `json:"returned"`
	Matching    int64  `json:"matching"`
	Truncated   bool   `json:"truncated"`
	GeneratedAt string `json:"generated_at"`
}

// Write writes a {data, meta} map response. dataJSON is the pre-marshaled
// data array. The ETag is weak because it covers only the data plus the match
// counters: generated_at changes between responses without changing the
// equivalence class, so the same validator can represent different bytes.
// Matching the request's If-None-Match short-circuits to a 304 with no body.
func Write(c *gin.Context, status int, dataJSON []byte, returned int, matching int64, truncated bool, cacheControl string) {
	etag := "W/" + response.ETag(dataJSON, matching, truncated)
	c.Header("ETag", etag)
	if cacheControl != "" {
		c.Header("Cache-Control", cacheControl)
	}
	if response.IfNoneMatch(c, etag) {
		c.Status(304)
		return
	}

	meta := Meta{
		Returned:    returned,
		Matching:    matching,
		Truncated:   truncated,
		GeneratedAt: timeutil.FormatUTC(time.Now()),
	}

	body, err := json.Marshal(struct {
		Data json.RawMessage `json:"data"`
		Meta Meta            `json:"meta"`
	}{Data: json.RawMessage(dataJSON), Meta: meta})
	if err != nil {
		response.Error(c, apperror.Internal(apperror.CodeInternalError, "internal server error"))
		return
	}
	c.Data(status, "application/json; charset=utf-8", body)
}
