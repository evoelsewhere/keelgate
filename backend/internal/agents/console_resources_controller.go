package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strconv"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// consoleResourceReader reads the console resources of every tenant.
type consoleResourceReader interface {
	AllResources(ctx context.Context) ([]consoleResource, error)
}

// ConsoleResourcesController hands the console resources to config-sync, with
// their credentials still sealed. Only the config component may call it.
type ConsoleResourcesController struct {
	resources consoleResourceReader
	auth      mw.Middleware
	logger    logging.Logger
}

// NewConsoleResourcesController returns the controller of the internal read.
func NewConsoleResourcesController(resources consoleResourceReader, verifier *token.Verifier, logger logging.Logger) *ConsoleResourcesController {
	return &ConsoleResourcesController{resources: resources, auth: mw.AuthMiddleware(verifier, logger), logger: logger}
}

// GroupedBy implements api.Controller.
func (c *ConsoleResourcesController) GroupedBy() string { return "" }

// Middleware admits only the config command, as the declared endpoints do.
func (c *ConsoleResourcesController) Middleware() mw.MiddlewareHandler {
	return mw.MiddlewareChain(c.auth, mw.RequireSystemCaller(c.logger, declarative.ConfigComponent))
}

// Boot implements api.Controller.
func (c *ConsoleResourcesController) Boot(mux *api.Mux) {
	mux.Handle("GET /internal/console-resources", c.handleList)
}

func (c *ConsoleResourcesController) handleList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := c.resources.AllResources(ctx)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "list console resources", nil), err)
		return
	}
	out := declarative.ConsoleResources{Version: consoleVersion(rows), Resources: []declarative.ConsoleResource{}}
	if r.URL.Query().Get("version") == out.Version {
		out.Unchanged = true
	} else {
		for _, row := range rows {
			out.Resources = append(out.Resources, declarative.ConsoleResource{
				ID: row.ID, TenantID: row.TenantID, Kind: row.Kind, Name: row.Name, Version: row.Version,
				Spec: row.Spec, SealedCredentials: row.Sealed,
			})
		}
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

// consoleVersion is a hash over the sorted id:version pairs of all rows.
func consoleVersion(rows []consoleResource) string {
	pairs := make([]string, 0, len(rows))
	for _, r := range rows {
		pairs = append(pairs, r.ID+":"+strconv.FormatInt(r.Version, 10))
	}
	slices.Sort(pairs)
	sum := sha256.New()
	for _, p := range pairs {
		_, _ = sum.Write([]byte(p + "\n"))
	}
	return hex.EncodeToString(sum.Sum(nil))
}
