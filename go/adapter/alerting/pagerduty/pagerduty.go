package pagerduty

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const eventsEndpoint = "https://events.pagerduty.com/v2/enqueue"

type Client struct {
	RoutingKey string
	HTTPClient *http.Client
}

func NewClient(routingKey string) *Client {
	return &Client{RoutingKey: routingKey, HTTPClient: &http.Client{Timeout: 30 * time.Second}}
}

type Payload struct {
	Summary   string `json:"summary"`
	Source    string `json:"source"`
	Severity  string `json:"severity"`
	Timestamp string `json:"timestamp,omitempty"`
}

type Event struct {
	RoutingKey  string   `json:"routing_key"`
	EventAction string   `json:"event_action"`
	DedupKey    string   `json:"dedup_key,omitempty"`
	Payload     *Payload `json:"payload,omitempty"`
}

func (c *Client) Trigger(ctx context.Context, dedupKey, summary, source, severity string) (string, error) {
	ev := Event{
		RoutingKey:  c.RoutingKey,
		EventAction: "trigger",
		DedupKey:    dedupKey,
		Payload:     &Payload{Summary: summary, Source: source, Severity: severity, Timestamp: time.Now().UTC().Format(time.RFC3339)},
	}
	return c.send(ctx, ev)
}

func (c *Client) Resolve(ctx context.Context, dedupKey string) (string, error) {
	ev := Event{
		RoutingKey:  c.RoutingKey,
		EventAction: "resolve",
		DedupKey:    dedupKey,
	}
	return c.send(ctx, ev)
}

func (c *Client) send(ctx context.Context, ev Event) (string, error) {
	b, err := json.Marshal(ev)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, eventsEndpoint, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusAccepted {
		return "", fmt.Errorf("pagerduty HTTP %d: %s", resp.StatusCode, string(body))
	}
	return string(body), nil
}
