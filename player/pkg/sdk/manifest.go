package sdk

// Manifest is the additive SDK view of plugin.json. Older fields stay valid;
// a manifest without permissions gets no permissions and no filesystem access
// outside its own folder.
type Manifest struct {
	Name         string                 `json:"name"`
	Title        string                 `json:"title,omitempty"`
	Version      string                 `json:"version,omitempty"`
	Author       string                 `json:"author,omitempty"`
	Description  string                 `json:"description,omitempty"`
	Entrypoint   string                 `json:"entrypoint,omitempty"`
	SDKVersion   int                    `json:"sdk_version,omitempty"`
	Capabilities []string               `json:"capabilities,omitempty"`
	Permissions  []string               `json:"permissions,omitempty"`
	Config       map[string]interface{} `json:"config,omitempty"`
}
