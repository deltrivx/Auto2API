package admin

import (
	middleware2 "github.com/DeltrivX/Auto2API/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// getAdminIDFromContext 提取当前登录管理员的用户 ID，取不到时返回 0。
func getAdminIDFromContext(c *gin.Context) int64 {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		return 0
	}
	return subject.UserID
}
