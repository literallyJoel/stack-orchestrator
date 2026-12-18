package protocol

// FeaturesEvent is sent to a plugin that declares features, with its
// []Feature as data, as it becomes ready and each time one turns on or off.
const FeaturesEvent = "plugin.features"

// Feature is one of a plugin's features and whether it is available.
type Feature struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Available   bool   `json:"available"`
	// Missing lists the plugins the feature needs that are not available.
	Missing []Missing `json:"missing"`
}

// Missing is a plugin a feature needs, and why it is not available: "not
// installed", "disabled", "stopped", or the version it needs.
type Missing struct {
	Plugin string `json:"plugin"`
	Reason string `json:"reason"`
}
