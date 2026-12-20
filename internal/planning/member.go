package planning

type BatchMember struct {
	Priority    int64  `json:"priority,omitempty"`
	PlannedDate string `json:"planned_date,omitempty"`
	ID          string `json:"id"`
	Path        string `json:"path"`
	Title       string `json:"title"`
	Type        string `json:"type"`
	Batch       bool   `json:"batch"`
	Status      string `json:"status"`
	Category    string `json:"status_category"`
	State       string `json:"state"`
	Parent      string `json:"parent_id,omitempty"`
	Depth       int    `json:"depth"`
	Repeated    bool   `json:"repeated,omitempty"`
}
