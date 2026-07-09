package projects

type ProjectEntry struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Path              string `json:"path"`
	CreatedAt         int64  `json:"createdAt"`
	UpdatedAt         int64  `json:"updatedAt"`
	DefaultModel      string `json:"defaultModel,omitempty"`
	PermissionProfile string `json:"permissionProfile,omitempty"`
	GitURL            string `json:"gitUrl,omitempty"`
	DefaultBranch     string `json:"defaultBranch,omitempty"`
}

type GitRepoInfo struct {
	URL           string `json:"url,omitempty"`
	DefaultBranch string `json:"defaultBranch,omitempty"`
}
