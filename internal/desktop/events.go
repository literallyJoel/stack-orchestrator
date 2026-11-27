package desktop

import "github.com/wailsapp/wails/v3/pkg/application"

func init() {
	application.RegisterEvent[ConnectionState](connectionEvent)
}
