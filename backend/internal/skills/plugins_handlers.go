package skills

import (
	"context"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
)

// pluginManager is the plugin surface the handlers use. *SourceService implements it.
type pluginManager interface {
	ListPlugins(ctx context.Context, tenantID, search, sourceSlug string) (ListPluginsResponse, error)
	GetPlugin(ctx context.Context, tenantID, slug, name string) (PluginDetail, error)
	GetPluginFile(ctx context.Context, tenantID, slug, name, file string) (SkillFileContent, error)
	SetPrograms(ctx context.Context, tenantID string, actor Actor, slug, name string, req ProgramsRequest) (PluginDetail, error)
	SetOptions(ctx context.Context, tenantID string, actor Actor, slug, name string, req OptionsRequest) (PluginDetail, error)
	ConnectServer(ctx context.Context, tenantID string, actor Actor, slug, name, server string, req ConnectRequest) (PluginDetail, error)
	DisconnectServer(ctx context.Context, tenantID, slug, name, server string) (PluginDetail, error)
	DeleteUploadPlugin(ctx context.Context, tenantID string, actor Actor, name string) error
}

func (c *SourceController) bootPlugins(mux *api.Mux) {
	mux.Handle("GET /plugins", c.handleListPlugins)
	mux.Handle("GET /plugins/{source}/{name}", c.handleGetPlugin)
	mux.Handle("GET /plugins/{source}/{name}/file", c.handleGetPluginFile)
	mux.Handle("PUT /plugins/{source}/{name}/programs", c.handleSetPrograms)
	mux.Handle("PUT /plugins/{source}/{name}/options", c.handleSetOptions)
	mux.Handle("PUT /plugins/{source}/{name}/servers/{server}", c.handleConnectServer)
	mux.Handle("DELETE /plugins/{source}/{name}/servers/{server}", c.handleDisconnectServer)
	mux.Handle("DELETE /skill-sources/uploads/plugins/{name}", c.handleDeleteUploadPlugin)
}

func (c *SourceController) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	if tenantID, _, ok := c.caller(w, r); ok {
		q := r.URL.Query()
		out, err := c.plugins.ListPlugins(r.Context(), tenantID, q.Get("search"), q.Get("source"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleGetPlugin(w http.ResponseWriter, r *http.Request) {
	if tenantID, _, ok := c.caller(w, r); ok {
		out, err := c.plugins.GetPlugin(r.Context(), tenantID, r.PathValue("source"), r.PathValue("name"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleGetPluginFile(w http.ResponseWriter, r *http.Request) {
	if tenantID, _, ok := c.caller(w, r); ok {
		out, err := c.plugins.GetPluginFile(r.Context(), tenantID, r.PathValue("source"), r.PathValue("name"), r.URL.Query().Get("path"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleSetPrograms(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := c.caller(w, r)
	var req ProgramsRequest
	if !ok || !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	out, err := c.plugins.SetPrograms(r.Context(), tenantID, actor, r.PathValue("source"), r.PathValue("name"), req)
	reply(c, w, r, http.StatusOK, out, err)
}

func (c *SourceController) handleDeleteUploadPlugin(w http.ResponseWriter, r *http.Request) {
	if tenantID, actor, ok := c.caller(w, r); ok {
		if err := c.plugins.DeleteUploadPlugin(r.Context(), tenantID, actor, r.PathValue("name")); err != nil {
			respondError(w, r, c.logger, err)
			return
		}
		api.NoBody(w, http.StatusNoContent)
	}
}

func (c *SourceController) handleSetOptions(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := c.caller(w, r)
	var req OptionsRequest
	if !ok || !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	out, err := c.plugins.SetOptions(r.Context(), tenantID, actor, r.PathValue("source"), r.PathValue("name"), req)
	reply(c, w, r, http.StatusOK, out, err)
}

func (c *SourceController) handleConnectServer(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := c.caller(w, r)
	var req ConnectRequest
	if !ok || !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	out, err := c.plugins.ConnectServer(r.Context(), tenantID, actor, r.PathValue("source"), r.PathValue("name"), r.PathValue("server"), req)
	reply(c, w, r, http.StatusOK, out, err)
}

func (c *SourceController) handleDisconnectServer(w http.ResponseWriter, r *http.Request) {
	if tenantID, _, ok := c.caller(w, r); ok {
		out, err := c.plugins.DisconnectServer(r.Context(), tenantID, r.PathValue("source"), r.PathValue("name"), r.PathValue("server"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}
