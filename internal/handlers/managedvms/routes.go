// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package managedvms

import (
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	authServicePkg "github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Register attaches the managed VMs routes to the given group with the full
// middleware chain: authentication, local-administrator authorization,
// local-node selection enforcement, body limits and request logging. The
// manager client is injected so tests can substitute a fake; production
// wiring passes the unavailable stub until the manager side lands.
func Register(
	group *gin.RouterGroup,
	client ManagerClient,
	authService *authServicePkg.Service,
	telemetryDB *gorm.DB,
	enabled func() bool,
) {
	group.Use(middleware.EnsureAuthenticated(authService))
	group.Use(middleware.RequireLocalAdmin(authService))
	group.Use(RequireLocalHostname())
	group.Use(middleware.LimitRequestBody(MaxRequestBodyBytes))
	group.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))

	RegisterHandlers(group, client, enabled)
}

// RegisterHandlers binds the managed VMs routes without the authentication
// chain, for callers and tests that assemble their own middleware.
func RegisterHandlers(group *gin.RouterGroup, client ManagerClient, enabled func() bool) {
	handler := NewHandler(client, enabled)

	group.GET("", handler.Inventory)
	group.GET("/:uuid", handler.VM)
	group.GET("/:uuid/observation", handler.Observation)
	group.GET("/:uuid/operations", handler.Operations)
	group.GET("/:uuid/operations/:operationUuid", handler.Operation)
	group.POST("/:uuid/actions", handler.Action)
}
