package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQuery(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing authentication")
		}
		if r.URL.Path == "/api/ds/query" {
			w.Write([]byte(`{"results":{"A":{"frames":[]}}}`))
		} else {
			w.Write([]byte(`{"type":"prometheus"}`))
		}
	}))
	defer s.Close()
	t.Setenv("GQ_URL", s.URL)
	t.Setenv("GQ_TOKEN", "test")
	r := root()
	out := new(bytes.Buffer)
	r.SetOut(out)
	r.SetArgs([]string{"query", "-d", "uid", "--expr", "up"})
	if err := r.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "results") {
		t.Fatal(out.String())
	}
}
func TestMerge(t *testing.T) {
	d := map[string]any{"jsonData": map[string]any{"a": 1, "b": 2}}
	merge(d, map[string]any{"jsonData": map[string]any{"a": 3}})
	if d["jsonData"].(map[string]any)["b"] != 2 {
		t.Fatal(d)
	}
}
