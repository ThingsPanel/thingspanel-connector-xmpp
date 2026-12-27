package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
)

type handler struct {
	info          sdk.ConnectorInfo
	mu            sync.RWMutex
	bound         map[string]map[string]any // platform device ID -> merged service and device config
	tokens        map[string]string
	clients       map[string]mqtt.Client
	lastPublished map[string]time.Time
	reconcile     chan struct{}
}

func newHandler(info sdk.ConnectorInfo) *handler {
	return &handler{info: info, bound: map[string]map[string]any{}, tokens: map[string]string{}, clients: map[string]mqtt.Client{}, lastPublished: map[string]time.Time{}, reconcile: make(chan struct{}, 1)}
}

func (h *handler) FormConfigFor(ctx context.Context, req sdk.FormConfigRequest) (sdk.FormConfig, error) {
	if req.FormType == "CFG" {
		return sdk.FormConfig{Schema: map[string]any{
			"type": "object", "title": "设备配置", "properties": map[string]any{},
		}}, nil
	}
	return h.FormConfig(ctx)
}

func (h *handler) RawFormDataFor(_ context.Context, req sdk.FormConfigRequest) (any, bool, error) {
	if req.FormType == "VCRT" {
		return map[string]any{}, true, nil
	}
	return nil, false, nil
}

func (h *handler) ListDevices(ctx context.Context, req sdk.DeviceListRequest) (sdk.DeviceListResponse, error) {
	var cfg map[string]any
	if len(req.Voucher) > 65536 {
		return sdk.DeviceListResponse{}, fmt.Errorf("access-point config too large")
	}
	if err := json.Unmarshal([]byte(req.Voucher), &cfg); err != nil {
		return sdk.DeviceListResponse{}, fmt.Errorf("invalid access-point voucher: %w", err)
	}
	cfg, err := driverConfig(cfg)
	if err != nil {
		return sdk.DeviceListResponse{}, err
	}
	if value(cfg, "source_id") == "" {
		return sdk.DeviceListResponse{}, fmt.Errorf("source_id required")
	}
	items, err := Discover(ctx, cfg)
	if err != nil {
		return sdk.DeviceListResponse{}, err
	}
	list := make([]sdk.DiscoveredDevice, 0, len(items))
	seen := map[string]bool{}
	for _, d := range items {
		if d.ID == "" || seen[d.ID] {
			return sdk.DeviceListResponse{}, fmt.Errorf("empty or duplicate remote id")
		}
		seen[d.ID] = true
		list = append(list, sdk.DiscoveredDevice{DeviceName: d.Name, DeviceNumber: deviceNumber(value(cfg, "source_id"), d.ID), Description: d.Description, ProtocolConfig: marshal(map[string]any{"remote_id": d.ID})})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].DeviceNumber < list[j].DeviceNumber })
	page, size := req.Page, req.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	if page-1 > len(list)/size {
		return sdk.DeviceListResponse{Total: len(list), List: []sdk.DiscoveredDevice{}}, nil
	}
	start := (page - 1) * size
	end := start + min(size, len(list)-start)
	return sdk.DeviceListResponse{Total: len(list), List: list[start:end]}, nil
}

func (h *handler) OnDeviceAdd(_ context.Context, req sdk.DeviceAddRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tokens[req.DeviceID] != req.AccessToken || !sameConfig(h.bound[req.DeviceID], req.DeviceConfig) {
		delete(h.lastPublished, req.DeviceID)
		if client := h.clients[req.DeviceID]; client != nil {
			client.Disconnect(250)
		}
		delete(h.clients, req.DeviceID)
	}
	h.bound[req.DeviceID] = clone(req.DeviceConfig)
	h.tokens[req.DeviceID] = req.AccessToken
	return nil
}
func (h *handler) OnConfigUpdate(_ context.Context, req sdk.ConfigUpdateRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !sameConfig(h.bound[req.DeviceID], req.DeviceConfig) {
		delete(h.lastPublished, req.DeviceID)
		if c := h.clients[req.DeviceID]; c != nil {
			c.Disconnect(250)
			delete(h.clients, req.DeviceID)
		}
	}
	h.bound[req.DeviceID] = clone(req.DeviceConfig)
	return nil
}
func (h *handler) OnDeviceDelete(_ context.Context, req sdk.DeviceDeleteRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.bound, req.DeviceID)
	delete(h.tokens, req.DeviceID)
	delete(h.lastPublished, req.DeviceID)
	if c := h.clients[req.DeviceID]; c != nil {
		c.Disconnect(250)
	}
	delete(h.clients, req.DeviceID)
	return nil
}
func (h *handler) OnEvent(context.Context, sdk.EventNotification) error {
	select {
	case h.reconcile <- struct{}{}:
	default:
	}
	return nil
}

func value(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return strings.TrimSpace(s)
}
func marshal(v any) string { b, _ := json.Marshal(v); return string(b) }
func clone(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}
func deviceNumber(source, id string) string {
	digest := sha256.Sum256([]byte(marshal([]string{"xmpp", source, id})))
	return fmt.Sprintf("tp-%x", digest[:14])
}

type Device struct{ ID, Name, Description string }

func (h *handler) FormConfig(context.Context) (sdk.FormConfig, error) {
	s := Schema()
	for k, raw := range s["properties"].(map[string]any) {
		p, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		lower := strings.ToLower(k)
		if p["format"] == "password" || strings.Contains(lower, "password") || strings.HasSuffix(lower, "token") || strings.HasSuffix(lower, "api_key") {
			p["inputType"] = "password"
		}
	}
	s["properties"].(map[string]any)["source_id"] = map[string]any{"type": "string", "title": "接入点唯一编号（不同来源请填不同值，绑定后保持固定）"}
	return sdk.FormConfig{Schema: s}, nil
}
func (h *handler) snapshot() (map[string]map[string]any, map[string]string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	cfg := map[string]map[string]any{}
	tok := map[string]string{}
	for id, c := range h.bound {
		cfg[id] = clone(c)
		tok[id] = h.tokens[id]
	}
	return cfg, tok
}

// Stream workers are scoped to one tenant access point with exact bound IDs.
func (h *handler) runTelemetry(ctx context.Context) {
	type worker struct {
		cancel context.CancelFunc
		done   chan struct{}
	}
	workers := map[string]worker{}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	defer func() {
		for _, w := range workers {
			w.cancel()
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, c := range h.clients {
			c.Disconnect(250)
		}
	}()
	for {
		configs, _ := h.snapshot()
		groups, sources := groupSources(configs)
		for k, w := range workers {
			if _, ok := groups[k]; !ok {
				w.cancel()
				delete(workers, k)
			}
		}
		for k, cfg := range sources {
			if _, ok := workers[k]; ok {
				continue
			}
			run, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			workers[k] = worker{cancel, done}
			go func(k string, cfg map[string]any) {
				defer close(done)
				for run.Err() == nil {
					normalized, e := driverConfig(cfg)
					if e == nil {
						e = runSource(run, normalized, func(remote string, data map[string]any) {
							if run.Err() == nil {
								h.deliver(k, remote, data)
							}
						})
					}
					if run.Err() != nil {
						return
					}
					if e != nil {
						slog.Warn("upstream stream stopped; retrying")
					}
					select {
					case <-run.Done():
						return
					case <-time.After(5 * time.Second):
					}
				}
			}(k, cfg)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (h *handler) deliver(sourceKey, remote string, data map[string]any) {
	if h.info.MQTTBroker == "" || len(data) == 0 {
		return
	}
	payload, e := json.Marshal(data)
	if e != nil || len(payload) > 1<<20 {
		return
	}
	configs, tokens := h.snapshot()
	groups, _ := groupSources(configs)
	for _, id := range groups[sourceKey] {
		if value(configs[id], "remote_id") != remote {
			continue
		}
		client := h.mqttClient(id, tokens[id])
		if client == nil {
			continue
		}
		h.mu.RLock()
		if !sameConfig(h.bound[id], configs[id]) || h.tokens[id] != tokens[id] || h.clients[id] != client {
			h.mu.RUnlock()
			continue
		}
		t := client.Publish("devices/telemetry", 1, false, payload)
		_ = t.WaitTimeout(5 * time.Second)
		h.mu.RUnlock()
	}
}
func (h *handler) mqttClient(deviceID, token string) mqtt.Client {
	h.mu.Lock()
	defer h.mu.Unlock()
	if token == "" || h.tokens[deviceID] != token {
		return nil
	}
	if client := h.clients[deviceID]; client != nil {
		if client.IsConnected() {
			return client
		}
		client.Disconnect(250)
		delete(h.clients, deviceID)
	}
	opts := mqtt.NewClientOptions().AddBroker(h.info.MQTTBroker).SetClientID("xmpp-" + deviceID).SetUsername(token).SetConnectTimeout(5 * time.Second).SetAutoReconnect(false)
	if pass, ok := h.bound[deviceID]["_tp_password"].(string); ok && pass != "" {
		opts.SetPassword(pass)
	}
	c := mqtt.NewClient(opts)
	t := c.Connect()
	if !t.WaitTimeout(6*time.Second) || t.Error() != nil {
		return nil
	}
	h.clients[deviceID] = c
	return c
}

func groupSources(configs map[string]map[string]any) (map[string][]string, map[string]map[string]any) {
	groups := map[string][]string{}
	sources := map[string]map[string]any{}
	for id, cfg := range configs {
		remote := value(cfg, "remote_id")
		if remote == "" || !configuredRemote(cfg, remote) {
			continue
		}
		source := clone(cfg)
		delete(source, "device_number")
		delete(source, "remote_id")
		delete(source, "_tp_password")
		key := marshal(source)
		delete(source, "_tp_scope")
		groups[key] = append(groups[key], id)
		sources[key] = source
	}
	return groups, sources
}
