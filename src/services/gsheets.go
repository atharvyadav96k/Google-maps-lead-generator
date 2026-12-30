package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"google-maps-lead-generator/dtos"
	"net/http"
	"time"
)

func SendToSheet(ctx context.Context, scriptURL, token string, places []dtos.Place) (int, error) {
	if len(places) == 0 {
		return 0, nil
	}

	body, err := json.Marshal(dtos.WebhookRequest{Token: token, Places: places})
	if err != nil {
		return 0, fmt.Errorf("encode places: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, scriptURL, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 2 * time.Minute}

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("send to sheet: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("script returned status %s", resp.Status)
	}

	var result dtos.WebhookResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, fmt.Errorf("read reply (check the script URL and access setting): %w", err)
	}

	if result.Error != "" {
		return 0, fmt.Errorf("script error: %s", result.Error)
	}

	return result.Added, nil
}
