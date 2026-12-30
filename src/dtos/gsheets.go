package dtos

type WebhookRequest struct {
	Token  string  `json:"token"`
	Places []Place `json:"places"`
}

type WebhookResponse struct {
	Added int    `json:"added"`
	Error string `json:"error"`
}
