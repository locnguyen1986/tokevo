package interfaces

import (
	"tokevo/core/internal/bootstrap/httpserver"

	"github.com/google/wire"
)

var InterfacesProvider = wire.NewSet(
	httpserver.NewHttpServer,
)
