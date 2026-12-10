//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DeltrivX/Auto2API/internal/pkg/adminaccess"
	"github.com/DeltrivX/Auto2API/internal/server/middleware"
	"github.com/DeltrivX/Auto2API/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type scopedUserResponseService struct {
	service.AdminService
	filters service.UserListFilters
	writes  int
}

func (*scopedUserResponseService) user() *service.User {
	return &service.User{ID: 7, Email: "user@example.com", Notes: "内部备注", Balance: 123,
		APIKeys: []service.APIKey{{Key: "内部密钥"}}, Subscriptions: []service.UserSubscription{{ID: 8, DailyUsageCredits: 10}}}
}