package desktop

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
)

func init() {
	application.RegisterEvent[ConnectionState](connectionEvent)
	application.RegisterEvent[[]desktopapi.Pending](promptsEvent)
}
