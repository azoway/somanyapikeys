package modelsync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/azoway/somanyapikeys/internal/store"
)

// Discoverer fetches OpenAI-compatible GET /models for endpoints and caches results.
type Discoverer struct {
	Store       *store.Store
	Client      *http.Client
	DefaultBase string
	Timeout     time.Duration
}

type DiscoverResult struct {
	EndpointID   int64    `json:"endpoint_id"`
	EndpointName string   `json:"endpoint_name,omitempty"`
	EndpointURL  string   `json:"endpoint_url,omitempty"`
	Count        int      `json:"count"`
	Models       []string `json:"models,omitempty"`
	KeyPrefix    string   `json:"key_prefix,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// DiscoverEndpoint calls upstream /models with a pool key for the endpoint and stores the list.
func (d *Discoverer) DiscoverEndpoint(ctx context.Context, endpointID int64) (*DiscoverResult, error) {
	ep, err := d.Store.GetEndpoint(ctx, endpointID)
	if err != nil {
		return nil, err
	}
	if ep == nil {
		return nil, fmt.Errorf("endpoint not found")
	}
	res := &DiscoverResult{
		EndpointID:   ep.ID,
		EndpointName: ep.Name,
		EndpointURL:  ep.BaseURL,
	}

	key, err := d.Store.PickKeyForEndpoint(ctx, endpointID)
	if err != nil {
		return nil, err
	}
	if key == nil {
		res.Error = "no enabled key for this endpoint"
		return res, fmt.Errorf("%s", res.Error)
	}
	res.KeyPrefix = key.KeyPrefix

	base := strings.TrimRight(key.EndpointURL, "/")
	if base == "" {
		base = strings.TrimRight(ep.BaseURL, "/")
	}
	if base == "" {
		base = strings.TrimRight(d.DefaultBase, "/")
	}
	url := base + "/models"

	timeout := d.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	req.Header.Set("Authorization", "Bearer "+key.Key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "somanyapikeys-modelsync/1.0")

	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		res.Error = fmt.Sprintf("upstream %d: %s", resp.StatusCode, msg)
		return res, fmt.Errorf("%s", res.Error)
	}

	parsed, err := ParseModelsResponse(body)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	if err := d.Store.ReplaceDiscoveredModels(ctx, endpointID, parsed); err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.Count = len(parsed)
	for _, m := range parsed {
		res.Models = append(res.Models, m.ModelID)
	}
	return res, nil
}

// DiscoverAll runs discovery for every enabled endpoint that has keys.
func (d *Discoverer) DiscoverAll(ctx context.Context) ([]DiscoverResult, error) {
	eps, err := d.Store.ListEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	var out []DiscoverResult
	for _, ep := range eps {
		if !ep.Enabled {
			out = append(out, DiscoverResult{
				EndpointID: ep.ID, EndpointName: ep.Name, EndpointURL: ep.BaseURL,
				Error: "endpoint disabled",
			})
			continue
		}
		r, err := d.DiscoverEndpoint(ctx, ep.ID)
		if r == nil {
			r = &DiscoverResult{EndpointID: ep.ID, EndpointName: ep.Name, EndpointURL: ep.BaseURL}
		}
		if err != nil && r.Error == "" {
			r.Error = err.Error()
		}
		out = append(out, *r)
	}
	return out, nil
}

// ParseModelsResponse parses OpenAI-style {"data":[{"id":"...","owned_by":"..."}]} or plain list.
func ParseModelsResponse(body []byte) ([]store.DiscoveredModel, error) {
	var data []json.RawMessage
	// Prefer object wrapper; fall back to top-level array.
	var wrap struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err == nil && wrap.Data != nil {
		data = wrap.Data
	} else {
		var arr []json.RawMessage
		if err2 := json.Unmarshal(body, &arr); err2 != nil {
			if err != nil {
				return nil, fmt.Errorf("invalid models json: %w", err)
			}
			return nil, fmt.Errorf("invalid models json: no data array")
		}
		data = arr
	}
	var out []store.DiscoveredModel
	seen := map[string]bool{}
	for _, raw := range data {
		var item struct {
			ID      string `json:"id"`
			OwnedBy string `json:"owned_by"`
			Object  string `json:"object"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			continue
		}
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		obj := item.Object
		if obj == "" {
			obj = "model"
		}
		out = append(out, store.DiscoveredModel{
			ModelID: id,
			OwnedBy: item.OwnedBy,
			Object:  obj,
		})
	}
	return out, nil
}
