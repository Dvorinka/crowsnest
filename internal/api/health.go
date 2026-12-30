package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/health"
)

// getHealth returns the one server-side truth about the resolved project's
// health: needs, soon, stale, unwatched and calm. It is intentionally not
// module-gated so Home can still call it when every module is disabled; a
// disabled module contributes nothing and an empty project is unwatched.
func (h *handlers) getHealth(c *gin.Context) {
	projectID := projectOf(c)
	summary, err := health.Collect(c.Request.Context(), h.store.ForProject(projectID), projectID, time.Now())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not compute project health.")
		return
	}
	c.JSON(http.StatusOK, summary)
}
