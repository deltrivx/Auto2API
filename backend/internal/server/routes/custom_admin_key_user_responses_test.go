//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DeltrivX/Auto2API/internal/handler"
	adminhandler "github.com/DeltrivX/Auto2API/internal/handler/admin"
	"github.com/DeltrivX/Auto2API/internal/pkg/adminaccess"
	"github.com/DeltrivX/Auto2API/internal/server/middleware"
	"github.com/DeltrivX/Auto2API/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type scopedUserResponses struct {
	service.AdminService
	filters service.UserListFilters
}

func scopedUserFixture() *service.User {
	return &service.User{
		ID: 7, Email: "user@example.com", Username: "测试用户", Role: "user", Status: "active",
		Balance: 123, FrozenBalance: 12, TotalRecharged: 456, Notes: "内部敏感备注",
		AllowedGroups: []int64{3}, RestrictPublicGroups: true, GroupRates: map[int64]float64{3: 0.8},
		APIKeys: []service.APIKey{{ID: 8, Key: "绝不返回的用户密钥"}},
		Subscriptions: []service.UserSubscription{{ID: 2, DailyUsageCredits: 11, WeeklyUsageCredits: 22, MonthlyUsageCredits: 33,
			Group: &service.Group{ID: 3, Name: "内部定价分组", RateMultiplier: 2}}},
	}
}
