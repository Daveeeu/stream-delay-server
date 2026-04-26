package srs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	baseURL string
	http    *http.Client
}

type streamListResponse struct {
	Streams []streamItem `json:"streams"`
}

type streamItem struct {
	Name    string `json:"name"`
	App     string `json:"app"`
	Publish struct {
		Active bool `json:"active"`
	} `json:"publish"`
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (c *Client) StreamStatuses() (map[string]bool, error) {
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/streams", c.baseURL), nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("srs api returned status %d", resp.StatusCode)
	}

	var payload streamListResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	status := make(map[string]bool, len(payload.Streams))
	for _, stream := range payload.Streams {
		if stream.App != "live" {
			continue
		}
		status[stream.Name] = stream.Publish.Active
	}
	return status, nil
}
