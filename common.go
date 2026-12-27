package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
)

const maxBody = 1 << 20

var fieldName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

func readFlatJSON(b []byte) (map[string]any, error) {
	if len(b) > maxBody {
		return nil, errors.New("body too large")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var raw map[string]any
	if d.Decode(&raw) != nil || raw == nil {
		return nil, errors.New("invalid JSON object")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("trailing JSON")
	}
	out := map[string]any{}
	for k, x := range raw {
		if !fieldName.MatchString(k) || strings.HasPrefix(k, "tp_") {
			continue
		}
		switch x.(type) {
		case string, bool, json.Number:
			out[k] = x
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no scalar fields")
	}
	return out, nil
}
func normalizeIDList(s string, match func(string) bool) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, x := range strings.Split(s, ",") {
		x = strings.TrimSpace(x)
		if !match(x) || seen[x] {
			return nil, errors.New("invalid or duplicate remote ID")
		}
		seen[x] = true
		out = append(out, x)
	}
	if len(out) > 32 {
		return nil, errors.New("at most 32 remote IDs allowed")
	}
	return out, nil
}
func contains(ids []string, s string) bool {
	for _, i := range ids {
		if i == s {
			return true
		}
	}
	return false
}
func addReceipt(data map[string]any) {
	data["tp_connector_received_at"] = time.Now().UTC().Format(time.RFC3339Nano)
}
func devices(ids []string, description string) []Device {
	out := make([]Device, 0, len(ids))
	for _, id := range ids {
		out = append(out, Device{ID: id, Name: id, Description: description})
	}
	return out
}
