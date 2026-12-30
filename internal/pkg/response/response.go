package response

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
)

type Pagination struct {
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	Total      int64 `json:"total"`
	TotalPages int   `json:"total_pages"`
}

func Data(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"data": data})
}

func Paginated(c *gin.Context, status int, data any, pagination Pagination) {
	c.JSON(status, gin.H{"data": data, "pagination": pagination})
}

// TrimToBudget drops trailing items (lowest priority, given the caller's
// ordering) until the estimated marshaled size fits maxBytes. The second
// return value reports whether anything was dropped.
func TrimToBudget[T any](items []T, maxBytes int) ([]T, bool) {
	if len(items) == 0 {
		return items, false
	}
	size := 2 // surrounding brackets
	keep := len(items)
	for i, item := range items {
		b, err := json.Marshal(item)
		if err != nil {
			continue
		}
		size += len(b)
		if i > 0 {
			size++ // comma separator
		}
		if size > maxBytes {
			keep = i
			break
		}
	}
	if keep == len(items) {
		return items, false
	}
	return items[:keep], true
}

// ETag builds a strong ETag by hashing the given parts in order. Byte slices
// and strings are hashed as-is; other values are JSON-marshaled first.
func ETag(parts ...any) string {
	h := sha256.New()
	for _, part := range parts {
		switch v := part.(type) {
		case []byte:
			h.Write(v)
		case string:
			h.Write([]byte(v))
		default:
			if b, err := json.Marshal(v); err == nil {
				h.Write(b)
			}
		}
		h.Write([]byte{0}) // separator so part boundaries are unambiguous
	}
	return `"` + hex.EncodeToString(h.Sum(nil)) + `"`
}

// IfNoneMatch reports whether the request's If-None-Match header matches
// etag using weak comparison (RFC 9110 §13.1.2).
func IfNoneMatch(c *gin.Context, etag string) bool {
	header := c.GetHeader("If-None-Match")
	if header == "" {
		return false
	}
	tag := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(header, ",") {
		v := strings.TrimSpace(part)
		if v == "*" || strings.TrimPrefix(v, "W/") == tag {
			return true
		}
	}
	return false
}

func Error(c *gin.Context, err error) {
	body := gin.H{
		"code":    apperror.Code(err),
		"message": apperror.Message(err),
	}
	if details := apperror.Details(err); len(details) > 0 {
		body["details"] = details
	}
	c.JSON(apperror.HTTPStatus(err), gin.H{"error": body})
}
