package usersessionbootstrap

import (
	"github.com/dujiao-next/internal/app/container"
	usersessionhttp "github.com/dujiao-next/internal/modules/usersession/transport/http"
)

func NewHandler(c *container.Container) *usersessionhttp.Handler {
	if c == nil || c.UserSessionService == nil {
		return nil
	}
	return usersessionhttp.NewHandler(c.UserSessionService)
}
