package main

import (
	"encoding/json"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSDKHealthAndForm(t *testing.T) {
	srv := sdk.NewServer(sdk.ConnectorInfo{ServiceIdentifier: "test", InstanceID: "test-instance"}, newHandler(sdk.ConnectorInfo{}))
	for _, p := range []string{"/health", "/api/v1/form/config", "/api/v1/form/config?form_type=SVCR", "/api/v1/form/config?form_type=CFG"} {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d", p, w.Code)
		}
		var v map[string]any
		if e := json.Unmarshal(w.Body.Bytes(), &v); e != nil || len(v) == 0 {
			t.Fatalf("bad response %s", p)
		}
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/device/command", nil))
	if w.Code < 400 {
		t.Fatal("unexpected command support")
	}
}
