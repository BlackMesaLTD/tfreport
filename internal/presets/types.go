package presets

// Preset represents a provider preset file.
type Preset struct {
	Provider  string                    `json:"provider"`
	Version   string                    `json:"version"`
	Resources map[string]ResourcePreset `json:"resources"`
}

// ResourcePreset contains enrichment data for a resource type.
type ResourcePreset struct {
	DisplayName string                     `json:"display_name"`
	Icon        *IconPreset                `json:"icon,omitempty"`
	Attributes  map[string]AttributePreset `json:"attributes,omitempty"`
}

// IconPreset names the icon each diagram renderer should draw for a
// resource type. Only names are shipped — never icon artwork.
type IconPreset struct {
	// Eraser is an eraser.io icon name, e.g. "azure-virtual-networks".
	Eraser string `json:"eraser,omitempty"`
}

// AttributePreset contains enrichment data for an attribute.
type AttributePreset struct {
	Description string `json:"description,omitempty"`
	ForceNew    bool   `json:"force_new,omitempty"`
}
