// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package managedvms

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	authSvc "github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/gin-gonic/gin"
)

func newAuthService(t *testing.T) *authSvc.Service {
	t.Helper()

	db := testutil.NewSQLiteTestDB(t, &models.User{})
	return &authSvc.Service{DB: db}
}

func seedUser(t *testing.T, authService *authSvc.Service, id uint, admin bool) {
	t.Helper()

	if err := authService.DB.Create(&models.User{
		ID:       id,
		Username: "user",
		Admin:    admin,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
}

func registerTestGroup(t *testing.T, client ManagerClient, enabled func() bool) *gin.Engine {
	t.Helper()

	gin.SetMode(gin.TestMode)
	authService := newAuthService(t)
	telemetryDB := testutil.NewSQLiteTestDB(t)

	r := gin.New()
	api := r.Group("/api")
	group := api.Group("/managed-vms")
	Register(group, client, authService, telemetryDB, enabled)

	return r
}

func TestRegisterRequiresAuthentication(t *testing.T) {
	fake := &fakeManager{inventory: sampleInventory()}
	r := registerTestGroup(t, fake, func() bool { return true })

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnauthorized)
	}
	if fake.inventoryCalls != 0 {
		t.Fatal("unauthenticated request must not reach the manager")
	}

	rr = testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"start","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnauthorized)
	}
	if fake.actionCalls != 0 {
		t.Fatal("unauthenticated action must not reach the manager")
	}
}

// registerAuthorizedGroup reproduces the registration chain for an
// authenticated local session by substituting EnsureAuthenticated with a
// middleware that produces exactly the context the real middleware sets.
func registerAuthorizedGroup(t *testing.T, client ManagerClient, enabled func() bool) (*gin.Engine, *authSvc.Service) {
	t.Helper()

	gin.SetMode(gin.TestMode)
	authService := newAuthService(t)

	r := gin.New()
	api := r.Group("/api")
	group := api.Group("/managed-vms")
	group.Use(func(c *gin.Context) {
		c.Set("AuthType", "sylve")
		c.Set("UserID", uint(1))
		c.Set("AuthScope", "local")
		c.Next()
	})
	group.Use(middleware.RequireLocalAdmin(authService))
	group.Use(RequireLocalHostname())
	group.Use(middleware.LimitRequestBody(MaxRequestBodyBytes))
	RegisterHandlers(group, client, enabled)

	return r, authService
}

func TestRegisterRequiresLocalAdministrator(t *testing.T) {
	fake := &fakeManager{inventory: sampleInventory()}
	r, authService := registerAuthorizedGroup(t, fake, func() bool { return true })
	seedUser(t, authService, 1, false)

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusForbidden)
	}
	if fake.inventoryCalls != 0 {
		t.Fatal("non-admin request must not reach the manager")
	}
}

func TestRegisterAllowsLocalAdministrator(t *testing.T) {
	fake := &fakeManager{inventory: sampleInventory()}
	r, authService := registerAuthorizedGroup(t, fake, func() bool { return true })
	seedUser(t, authService, 1, true)

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rr.Code, http.StatusOK, rr.Body.String())
	}
}

func TestRegisterRejectsNonLocalHostnameBeforeManager(t *testing.T) {
	fake := &fakeManager{inventory: sampleInventory()}
	r, authService := registerAuthorizedGroup(t, fake, func() bool { return true })
	seedUser(t, authService, 1, true)

	localHostname, err := os.Hostname()
	if err != nil {
		t.Fatalf("read local hostname: %v", err)
	}
	remoteHostname := strings.TrimSpace(localHostname) + "-definitely-not-local.invalid"

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, map[string]string{
		"X-Current-Hostname": remoteHostname,
	})
	if rr.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusConflict)
	}

	response := testutil.DecodeJSONResponse[internal.APIResponse[ManagedInventory]](t, rr)
	if response.Message != "managed_vms_local_node_only" {
		t.Fatalf("message = %q, want managed_vms_local_node_only", response.Message)
	}
	if fake.inventoryCalls != 0 {
		t.Fatal("non-local hostname must be rejected before manager invocation")
	}
}

func TestRegisterAcceptsLocalHostname(t *testing.T) {
	fake := &fakeManager{inventory: sampleInventory()}
	r, authService := registerAuthorizedGroup(t, fake, func() bool { return true })
	seedUser(t, authService, 1, true)

	localHostname, err := os.Hostname()
	if err != nil {
		t.Fatalf("read local hostname: %v", err)
	}

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, map[string]string{
		"X-Current-Hostname": strings.TrimSpace(localHostname),
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rr.Code, http.StatusOK, rr.Body.String())
	}
}

func managedVMRoutesSource(t *testing.T) []byte {
	t.Helper()

	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve managed VMs route contract test path")
	}
	routesSource, err := os.ReadFile(filepath.Join(filepath.Dir(filename), "routes.go"))
	if err != nil {
		t.Fatalf("read routes.go: %v", err)
	}

	return routesSource
}

func TestManagedVMRouteRegistration(t *testing.T) {
	source := string(managedVMRoutesSource(t))

	authIndex := strings.Index(source, "group.Use(middleware.EnsureAuthenticated(authService))")
	adminIndex := strings.Index(source, "group.Use(middleware.RequireLocalAdmin(authService))")
	hostIndex := strings.Index(source, "group.Use(RequireLocalHostname())")
	limitIndex := strings.Index(source, "group.Use(middleware.LimitRequestBody(MaxRequestBodyBytes))")
	loggerIndex := strings.Index(source, "group.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))")
	if authIndex < 0 || adminIndex < 0 || hostIndex < 0 || limitIndex < 0 || loggerIndex < 0 ||
		!(authIndex < adminIndex && adminIndex < hostIndex && hostIndex < limitIndex && limitIndex < loggerIndex) {
		t.Error("managed VMs middleware must be ordered as authentication, local administrator, local node, body limit, and request logging")
	}

	for _, route := range []string{
		`group.GET("", handler.Inventory)`,
		`group.GET("/:uuid", handler.VM)`,
		`group.GET("/:uuid/observation", handler.Observation)`,
		`group.GET("/:uuid/operations", handler.Operations)`,
		`group.GET("/:uuid/operations/:operationUuid", handler.Operation)`,
		`group.POST("/:uuid/actions", handler.Action)`,
	} {
		if !strings.Contains(source, route) {
			t.Errorf("managed VMs route registration missing: %s", route)
		}
	}
}

func handlersRoutesSource(t *testing.T) []byte {
	t.Helper()

	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve managed VMs wiring contract test path")
	}
	routesSource, err := os.ReadFile(filepath.Join(filepath.Dir(filename), "..", "routes.go"))
	if err != nil {
		t.Fatalf("read handlers routes.go: %v", err)
	}

	return routesSource
}

// TestManagedVMsHandlerWiring pins the registration in the top-level handler
// routes: a dedicated /managed-vms group, the configured helper as production
// client, and feature enablement read from configuration. The manager client
// is injected through the interface, never constructed from request data.
func TestManagedVMsHandlerWiring(t *testing.T) {
	source := string(handlersRoutesSource(t))

	groupIndex := strings.Index(source, `managedVMs := api.Group("/managed-vms")`)
	if groupIndex < 0 {
		t.Fatal("managed-vms group registration missing from handlers routes")
	}

	registerIndex := strings.Index(source, "managedvmsHandlers.Register(managedVMs, managedvmsHandlers.NewExecClient(config.ParsedConfig.ManagedVMs), authService, telemetryDB")
	if registerIndex < 0 || registerIndex < groupIndex {
		t.Error("managed-vms group must be registered through the injected manager client interface with configuration-only helper paths")
	}

	if !strings.Contains(source, "config.ParsedConfig.ManagedVMs.Enabled") {
		t.Error("managed VMs enablement must be read from configuration, not from request data")
	}
}
