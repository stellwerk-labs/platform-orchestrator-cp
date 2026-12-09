package api

import (
	"github.com/labstack/echo/v4"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
)

// getJobRunnerRetirement previews, across organizations, what retiring job
// Runners leaves. Organizations, Environments and Runner types live in Core,
// and an installation operator often holds no role in the organizations.
func (s *Server) getJobRunnerRetirement(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	if err := s.requireMaintenanceReader(c); err != nil {
		return err
	}
	preview, err := model.ReadJobRunnerRetirement(c.Request().Context(), s.Database)
	if err != nil {
		return err
	}
	return c.JSON(200, preview)
}
