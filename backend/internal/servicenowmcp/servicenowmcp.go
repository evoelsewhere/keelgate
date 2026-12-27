// Package servicenowmcp is the ServiceNow MCP server: four tools on the Table
// API for every tenant. It stores nothing. The tool gateway sends the instance,
// the client id and the client secret of an integration with each call, and
// ServiceNow decides what the user of that client may do.
package servicenowmcp

import (
	"context"
	"net/http"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	servicenowclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicenow"
	servicenowint "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/servicenow"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mcpkit "github.com/evoelsewhere/keelgate/backend/internal/platform/mcp"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
)

// route is where the server answers MCP requests. It shares its process with
// the Slack MCP server.
const route = "/servicenow/mcp"

// NewServer returns the MCP server, which calls ServiceNow through client.
func NewServer(client *servicenowclient.Client) *sdk.Server {
	srv := mcpkit.NewServer("servicenow", "0.1.0")
	registerTools(srv, tools{client: client})
	return srv
}

// Controller mounts the server behind the check of the login.
type Controller struct {
	handler http.Handler
}

// NewController returns the controller for srv.
func NewController(srv *sdk.Server, logger logging.Logger) *Controller {
	return &Controller{handler: requireLogin(mcpkit.NewController(route, srv).Handler(), logger)}
}

func (c *Controller) GroupedBy() string { return "" }

// Middleware is empty: the server authorizes nothing. The tool gateway checks
// the tool scope, and ServiceNow checks the client.
func (c *Controller) Middleware() mw.MiddlewareHandler { return mw.MiddlewareChain() }

func (c *Controller) Boot(mux *api.Mux) { mux.HandleFileServer(route, c.handler) }

// Handler returns the MCP handler behind the check of the login.
func (c *Controller) Handler() http.Handler { return c.handler }

type loginKey struct{}

// loginOf is the login of the request. The controller refuses a request without one.
func loginOf(ctx context.Context) servicenowclient.Login {
	login, _ := ctx.Value(loginKey{}).(servicenowclient.Login)
	return login
}

// requireLogin answers 401 to a request that does not name an instance and its client.
func requireLogin(next http.Handler, logger logging.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret, bearer := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
		login := servicenowclient.Login{
			Instance: r.Header.Get(servicenowint.InstanceHeader), ClientID: r.Header.Get(servicenowint.ClientIDHeader), ClientSecret: secret,
		}
		if !bearer || secret == "" || !servicenowint.ValidInstance(login.Instance) || !servicenowint.ValidClientID(login.ClientID) {
			api.ErrorResponse(r.Context(), w, logger, api.UnauthorizedError(api.ErrCodeUnauthorized, "a ServiceNow instance and its client are required", nil), nil)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), loginKey{}, login)))
	})
}
