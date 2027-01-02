package dtos

// WebhookRequest says where the leads belong: Country / BusinessType / State / City.
type WebhookRequest struct {
	Token        string  `json:"token"`
	Country      string  `json:"country"`
	BusinessType string  `json:"business_type"`
	State        string  `json:"state"`
	City         string  `json:"city"`
	Places       []Place `json:"places"`
}

type WebhookResponse struct {
	Added int    `json:"added"`
	Error string `json:"error"`
}
