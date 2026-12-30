package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// Shared host response helpers and agent install command.
func hostJSON(ctx context.Context, st *store.Store, ent *entity.Service, host *store.Host) gin.H {
	containerCount := 0
	if containers, err := st.ListHostContainers(ctx, host.ID); err == nil {
		containerCount = len(containers)
	}
	return hostJSONWithContainerCount(host, containerCount)
}

func hostJSONWithContainerCount(host *store.Host, containerCount int) gin.H {
	var lastSeenAt any
	if host.LastSeenAt.Valid {
		lastSeenAt = host.LastSeenAt.Time.UTC()
	}
	return gin.H{
		"id":             host.ID,
		"entityId":       host.EntityID,
		"name":           host.Name,
		"hostname":       host.Hostname,
		"role":           host.Role,
		"source":         host.Source,
		"tokenPrefix":    host.TokenPrefix,
		"status":         host.Status,
		"os":             host.OS,
		"arch":           host.Arch,
		"kernel":         host.Kernel,
		"cores":          host.Cores,
		"memoryBytes":    host.MemoryBytes,
		"uptimeSeconds":  host.UptimeSeconds,
		"agentVersion":   host.AgentVersion,
		"region":         host.Region,
		"labels":         host.Labels,
		"latestMetrics":  host.LatestMetrics,
		"containerCount": containerCount,
		"lastSeenAt":     lastSeenAt,
		"createdAt":      host.CreatedAt,
		"updatedAt":      host.UpdatedAt,
	}
}

func containerJSON(c *store.HostContainer) gin.H {
	return gin.H{
		"id":                    c.ID,
		"entityId":              c.EntityID,
		"hostId":                c.HostID,
		"containerId":           c.ContainerID,
		"name":                  c.Name,
		"image":                 c.Image,
		"runtime":               c.Runtime,
		"state":                 c.State,
		"health":                c.Health,
		"restarts":              c.Restarts,
		"cpuPercent":            c.CPUPct,
		"memoryBytes":           c.MemBytes,
		"memoryLimitBytes":      c.MemLimitBytes,
		"netRxBytesPerSec":      c.NetRxBPS,
		"netTxBytesPerSec":      c.NetTxBPS,
		"blockReadBytesPerSec":  c.BlockReadBPS,
		"blockWriteBytesPerSec": c.BlockWriteBPS,
		"labels":                c.Labels,
		"lastSeenAt":            c.LastSeenAt,
	}
}

// installCommand returns the single working enrollment command built from the
// configured public URL. The Docker image command waits for A4d.
func (h *handlers) installCommand(c *gin.Context, token string) string {
	server := strings.TrimRight(strings.TrimSpace(h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL)), "/")
	if server == "" {
		scheme := "http"
		if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		server = scheme + "://" + c.Request.Host
	}
	return fmt.Sprintf("CROWSNEST_SERVER=%s CROWSNEST_AGENT_TOKEN=%s crowsnest agent", server, token)
}
