//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DeltrivX/Auto2API/internal/config"
	"github.com/DeltrivX/Auto2API/internal/pkg/ctxkey"
	middleware "github.com/DeltrivX/Auto2API/internal/server/middleware"
	"github.com/DeltrivX/Auto2API/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	cachedBillingInputPrice        = 0.00000125
	cachedBillingStoragePrice      = 0.0000045
	cachedBillingAliasStoragePrice = 0.000009
	cachedBillingTokens            = 1_000_000
)

type cachedBillingRepo struct {
	mu      sync.Mutex
	records map[string]*service.GeminiCachedContent
	// mutations 按记录 id 保存修改意图。
	mutations  map[int64]cachedBillingMutation
	failCommit bool
	nextID     int64
	deleted    []int64
}

type cachedBillingMutation struct {
	token      string
	leaseUntil time.Time
}

func TestReserveGeminiCachedContentCharge_UnsettledChargeHoldsSubscriptionHeadroom(t *testing.T) {
	env := newCachedBillingEnv(t, 1000, 900)
	limit := 110.0
	env.group.SubscriptionType = service.SubscriptionTypeSubscription
	env.group.DailyLimitCredits = &limit
	enableCachedBillingReservations(t, env, &cachedBillingReservationCache{balance: 1000,
		sub: &service.SubscriptionCacheData{Status: service.SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)}})
	sub := &service.UserSubscription{ID: 1, UserID: env.apiKey.UserID, GroupID: env.group.ID, Status: service.SubscriptionStatusActive,
		ExpiresAt: time.Now().Add(time.Hour)}
	reserve := func() (func(), error) {
		var done func()
		var err error
		env.serve(http.MethodPatch, "/", `{}`, nil, func(c *gin.Context) {
			done, err = env.h.reserveGeminiCachedContentCharge(c, env.apiKey, sub, 103.5)
		})
		return done, err
	}

	firstDone, err := reserve()
	require.NoError(t, err)
	_, err = reserve()
	require.ErrorIs(t, err, service.ErrDailyLimitExceeded)
	firstDone()
	secondDone, err := reserve()
	require.NoError(t, err)
	secondDone()
}
