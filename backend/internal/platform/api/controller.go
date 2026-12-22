package api

import mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"

type Controller interface {
	GroupedBy() string
	Middleware() mw.MiddlewareHandler
	Boot(*Mux)
}
