package admin

import (
	"time"

	"github.com/DeltrivX/Auto2API/internal/pkg/adminaccess"
	"github.com/DeltrivX/Auto2API/internal/service"
	"github.com/gin-gonic/gin"
)

type scopedAnnouncementReadResponse struct {
	UserID   int64      `json:"user_id"`
	Eligible bool       `json:"eligible"`
	ReadAt   *time.Time `json:"read_at,omitempty"`
}

func adminAnnouncementReadResponse(c *gin.Context, items []service.AnnouncementUserReadStatus) any {
	if adminaccess.RestrictedFromContext(c.Request.Context()) == nil {
		return items
	}
	out := make([]scopedAnnouncementReadResponse, 0, len(items))
	for _, item := range items {
		out = append(out, scopedAnnouncementReadResponse{UserID: item.UserID, Eligible: item.Eligible, ReadAt: item.ReadAt})
	}
	return out
}
