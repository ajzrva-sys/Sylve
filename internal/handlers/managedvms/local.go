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
	"strings"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/gin-gonic/gin"
)

// RequireLocalHostname rejects requests that select a node other than the
// local one. Managed guests are served by the native manager on this node
// only; unlike cluster resources there is no forwarding path, so a non-local
// selection is refused before the manager is ever invoked.
func RequireLocalHostname() gin.HandlerFunc {
	return func(c *gin.Context) {
		if strings.TrimSpace(c.GetHeader("X-Current-Hostname")) == "" {
			c.Next()
			return
		}

		requested, err := utils.GetCurrentHostnameFromHeader(c.Request.Header, c.Request)
		if err != nil || strings.TrimSpace(requested) == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, internal.APIResponse[any]{
				Status:  "error",
				Message: "invalid_selected_node",
				Error:   "invalid_selected_node",
				Data:    nil,
			})
			return
		}

		local, err := utils.GetSystemHostname()
		local = strings.TrimSpace(local)
		if err != nil || local == "" {
			c.AbortWithStatusJSON(http.StatusInternalServerError, internal.APIResponse[any]{
				Status:  "error",
				Message: "local_hostname_unavailable",
				Error:   "local_hostname_unavailable",
				Data:    nil,
			})
			return
		}

		if !strings.EqualFold(strings.TrimSpace(requested), local) {
			c.AbortWithStatusJSON(http.StatusConflict, internal.APIResponse[any]{
				Status:  "error",
				Message: "managed_vms_local_node_only",
				Error:   "managed_vms_local_node_only",
				Data:    nil,
			})
			return
		}

		c.Next()
	}
}
