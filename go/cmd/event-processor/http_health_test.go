package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPHealthEndpoints(t *testing.T) {
	mux := newHTTPHealthMux()
	for _, path := range []string{"/healthz", "/livez", "/readyz", "/actuator/health"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s code=%d", path, rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["status"] != "UP" {
			t.Fatalf("%s body=%q err=%v", path, rec.Body.String(), err)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/running", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "true\n" {
		t.Fatalf("api/running code=%d body=%q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ping", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "OK" {
		t.Fatalf("api/ping code=%d body=%q", rec.Code, rec.Body.String())
	}
}
