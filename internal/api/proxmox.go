package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/proxmox"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

type proxmoxConnectionInput struct {
	Name                *string   `json:"name"`
	Origin              *string   `json:"origin"`
	MonitorTokenEnv     *string   `json:"monitorTokenEnv"`
	ActionTokenEnv      *string   `json:"actionTokenEnv"`
	CACertPEM           *string   `json:"caCertPem"`
	AllowedVMIDs        *[]int    `json:"allowedVmids"`
	AllowedPool         *string   `json:"allowedPool"`
	ActionsEnabled      *bool     `json:"actionsEnabled"`
	AllowedActions      *[]string `json:"allowedActions"`
	ActionGuestVMIDs    *[]int    `json:"actionGuestVmids"`
	PollIntervalSeconds *int      `json:"pollIntervalSeconds"`
}

func (in proxmoxConnectionInput) apply(c *store.ProxmoxConnection) {
	if in.Name != nil {
		c.Name = *in.Name
	}
	if in.Origin != nil {
		c.Origin = *in.Origin
	}
	if in.MonitorTokenEnv != nil {
		c.MonitorTokenEnv = *in.MonitorTokenEnv
	}
	if in.ActionTokenEnv != nil {
		c.ActionTokenEnv = *in.ActionTokenEnv
	}
	if in.CACertPEM != nil {
		c.CACertPEM = *in.CACertPEM
	}
	if in.AllowedVMIDs != nil {
		c.AllowedVMIDs = append([]int{}, (*in.AllowedVMIDs)...)
	}
	if in.AllowedPool != nil {
		c.AllowedPool = *in.AllowedPool
	}
	if in.ActionsEnabled != nil {
		c.ActionsEnabled = *in.ActionsEnabled
	}
	if in.AllowedActions != nil {
		c.AllowedActions = append([]string{}, (*in.AllowedActions)...)
	}
	if in.ActionGuestVMIDs != nil {
		c.ActionGuestVMIDs = append([]int{}, (*in.ActionGuestVMIDs)...)
	}
	if in.PollIntervalSeconds != nil {
		c.PollIntervalSeconds = *in.PollIntervalSeconds
	}
}

func proxmoxInputError(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, store.ErrInvalid):
		fail(c, http.StatusBadRequest, "invalid_connection", "Check the name, HTTPS origin, token environment names, allowed VMIDs/actions and poll interval (10-3600 seconds).")
	case errors.Is(err, store.ErrExists):
		fail(c, http.StatusConflict, "name_exists", "A Proxmox connection with that name already exists in this project.")
	case errors.Is(err, store.ErrNotFound):
		fail(c, http.StatusNotFound, "not_found", "That Proxmox connection does not exist.")
	default:
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not complete the Proxmox connection request.")
	}
	return true
}

func (h *handlers) listProxmoxConnections(c *gin.Context) {
	st := h.store.ForProject(projectOf(c))
	connections, err := st.ListProxmoxConnections(c.Request.Context())
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"connections": connections})
}

func (h *handlers) createProxmoxConnection(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in proxmoxConnectionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the Proxmox connection fields as JSON.")
		return
	}
	if in.Name == nil || in.Origin == nil || in.MonitorTokenEnv == nil {
		fail(c, http.StatusBadRequest, "invalid_connection", "Name, HTTPS origin and monitoring token environment name are required.")
		return
	}
	var conn store.ProxmoxConnection
	in.apply(&conn)
	st := h.store.ForProject(projectOf(c))
	created, err := st.CreateProxmoxConnection(c.Request.Context(), conn)
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"connection": created})
}

func (h *handlers) getProxmoxConnection(c *gin.Context) {
	st := h.store.ForProject(projectOf(c))
	ctx := c.Request.Context()
	conn, err := st.GetProxmoxConnection(ctx, c.Param("id"))
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	guests, err := st.ListProxmoxGuests(ctx, conn.ID)
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	guests = proxmoxWithActions([]store.ProxmoxConnection{conn}, guests)
	c.JSON(http.StatusOK, gin.H{"connection": conn, "guests": guests})
}

func (h *handlers) updateProxmoxConnection(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in proxmoxConnectionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the Proxmox connection fields to change.")
		return
	}
	st := h.store.ForProject(projectOf(c))
	ctx := c.Request.Context()
	existing, err := st.GetProxmoxConnection(ctx, c.Param("id"))
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	in.apply(&existing)
	updated, err := st.UpdateProxmoxConnection(ctx, existing.ID, existing)
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"connection": updated})
}

func (h *handlers) deleteProxmoxConnection(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	st := h.store.ForProject(projectOf(c))
	if err := st.DeleteProxmoxConnection(c.Request.Context(), c.Param("id")); err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) listProxmoxGuests(c *gin.Context) {
	st := h.store.ForProject(projectOf(c))
	ctx := c.Request.Context()
	guests, err := st.ListProxmoxGuests(ctx, strings.TrimSpace(c.Query("connectionId")))
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	conns, err := st.ListProxmoxConnections(ctx)
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"guests": proxmoxWithActions(conns, guests)})
}

func proxmoxWithActions(conns []store.ProxmoxConnection, guests []store.ProxmoxGuest) []store.ProxmoxGuest {
	byConn := make(map[string]store.ProxmoxConnection, len(conns))
	for _, conn := range conns {
		byConn[conn.ID] = conn
	}
	for i := range guests {
		actions := store.ProxmoxGuestAvailableActions(byConn[guests[i].ConnectionID], guests[i])
		if actions == nil {
			actions = []string{}
		}
		guests[i].AvailableActions = actions
	}
	return guests
}

type proxmoxCheckResult struct {
	OK        bool      `json:"ok"`
	Version   string    `json:"version,omitempty"`
	Release   string    `json:"release,omitempty"`
	RepoID    string    `json:"repoId,omitempty"`
	Error     string    `json:"error,omitempty"`
	CheckedAt time.Time `json:"checkedAt"`
}

func (h *handlers) checkProxmoxConnection(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	st := h.store.ForProject(projectOf(c))
	ctx := c.Request.Context()
	conn, err := st.GetProxmoxConnection(ctx, c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That Proxmox connection does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the Proxmox connection.")
		return
	}
	checkedAt := time.Now().UTC()
	res := proxmoxCheckResult{CheckedAt: checkedAt}
	failCheck := func(message string) {
		res.OK = false
		res.Error = message
		_ = st.RecordProxmoxConnectionCheck(ctx, conn.ID, message)
		c.JSON(http.StatusOK, gin.H{"check": res})
	}
	tokenID, tokenSecret, err := work.ParseProxmoxTokenRef(conn.MonitorTokenEnv)
	if err != nil {
		failCheck(err.Error())
		return
	}
	client, err := proxmox.NewClient(proxmox.Config{
		Origin: conn.Origin, TokenID: tokenID, TokenSecret: tokenSecret,
		ClusterCAPEM: []byte(conn.CACertPEM), Timeout: 10 * time.Second, AllowPrivate: h.settingBool("CROWSNEST_ALLOW_PRIVATE_TARGETS", h.allowPrivate),
	})
	if err != nil {
		failCheck(err.Error())
		return
	}
	version, err := client.Version(ctx)
	if err != nil {
		failCheck(err.Error())
		return
	}
	res.OK = true
	res.Version = version.Version
	res.Release = version.Release
	res.RepoID = version.RepoID
	if err := st.RecordProxmoxConnectionCheck(ctx, conn.ID, ""); err != nil && !errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not record the Proxmox connection check.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"check": res})
}

type proxmoxActionRequest struct {
	Action     string `json:"action"`
	RequestKey string `json:"requestKey"`
}

func (h *handlers) submitProxmoxGuestAction(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req proxmoxActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send action as JSON.")
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "start", "shutdown", "reboot":
	default:
		fail(c, http.StatusBadRequest, "invalid_action", "Use start, shutdown or reboot.")
		return
	}
	requestKey := strings.TrimSpace(req.RequestKey)
	if requestKey == "" {
		requestKey = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	}
	if len(requestKey) > 200 || strings.ContainsAny(requestKey, "\r\n\x00") {
		fail(c, http.StatusBadRequest, "invalid_request_key", "Use an idempotency key up to 200 characters.")
		return
	}
	user := userOf(c)
	st := h.store.ForProject(projectOf(c))
	task, duplicate, err := st.SubmitProxmoxAction(c.Request.Context(), store.ProxmoxActionInput{
		GuestID: c.Param("id"), Action: action, RequestKey: requestKey,
		ActorID: user.ID, ActorEmail: user.Email,
	})
	if err != nil {
		var denied *store.ProxmoxActionDeniedError
		switch {
		case errors.As(err, &denied):
			fail(c, http.StatusForbidden, "action_denied", denied.Reason)
		case errors.Is(err, store.ErrProxmoxActionInFlight):
			fail(c, http.StatusConflict, "action_in_flight", "This guest already has an action in flight. Wait for its task to finish.")
		case errors.Is(err, store.ErrInvalid):
			fail(c, http.StatusBadRequest, "invalid_action", "Check the action and idempotency key.")
		case errors.Is(err, store.ErrNotFound):
			fail(c, http.StatusNotFound, "not_found", "That Proxmox guest does not exist.")
		default:
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not record the Proxmox guest action.")
		}
		return
	}
	if duplicate {
		c.JSON(http.StatusOK, gin.H{"task": task, "duplicate": true})
		return
	}
	updated, err := work.DispatchProxmoxTask(c.Request.Context(), work.Deps{
		Store: h.store, Log: h.log, AllowPrivate: h.settingBool("CROWSNEST_ALLOW_PRIVATE_TARGETS", h.allowPrivate),
	}, task)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not dispatch the Proxmox guest action.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"task": updated, "duplicate": false})
}

func (h *handlers) listProxmoxTasks(c *gin.Context) {
	st := h.store.ForProject(projectOf(c))
	limit := 25
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			fail(c, http.StatusBadRequest, "invalid_limit", "Use a limit between 1 and 100.")
			return
		}
		limit = n
	}
	tasks, err := st.ListProxmoxTasks(c.Request.Context(), c.Query("guestId"), c.Query("connectionId"), limit)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list Proxmox action tasks.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"tasks": tasks})
}

func (h *handlers) getProxmoxTask(c *gin.Context) {
	st := h.store.ForProject(projectOf(c))
	task, err := st.GetProxmoxTask(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That Proxmox action task does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the Proxmox action task.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"task": task})
}
