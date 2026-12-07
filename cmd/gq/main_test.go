package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestCookieAndSubpath(t *testing.T) {
	t.Setenv("TEST_MANAGER_COOKIE", "test-cookie")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 {
			t.Error("GET must not contain body")
		}
		if r.URL.Path != "/grafana/api/datasources" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		c, err := r.Cookie("managertoken")
		if err != nil || c.Value != "test-cookie" {
			t.Error("cookie authentication missing")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[]`))
	}))
	defer s.Close()
	r := root()
	r.SetOut(new(bytes.Buffer))
	r.SetArgs([]string{"--url", s.URL + "/grafana/", "--cookie-name", "managertoken", "--cookie-env", "TEST_MANAGER_COOKIE", "ds", "list"})
	if err := r.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestBasicAuth(t *testing.T) {
	for _, mode := range []string{"flags", "environment", "profile"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("GQ_TOKEN", "")
			t.Setenv("TEST_GQ_PASSWORD", "p:a ss密码")
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				user, password, ok := r.BasicAuth()
				if !ok || user != "reader" || password != "p:a ss密码" {
					t.Error("invalid basic auth")
				}
				w.Write([]byte(`[]`))
			}))
			defer server.Close()
			cfg := filepath.Join(t.TempDir(), "config.json")
			args := []string{"--config", cfg, "--url", server.URL}
			switch mode {
			case "flags":
				args = append(args, "--username", "reader", "--password-env", "TEST_GQ_PASSWORD")
			case "environment":
				t.Setenv("GQ_USERNAME", "reader")
				t.Setenv("GQ_PASSWORD", "p:a ss密码")
			case "profile":
				cmd := root()
				cmd.SetArgs([]string{"--config", cfg, "config", "set", "basic", "--url", server.URL, "--username", "reader", "--password-env", "TEST_GQ_PASSWORD"})
				if err := cmd.Execute(); err != nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(cfg)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(b, []byte("p:a ss密码")) {
					t.Fatal("password saved")
				}
			}
			cmd := root()
			cmd.SetOut(new(bytes.Buffer))
			cmd.SetArgs(append(args, "ds", "list"))
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("calls %d", calls)
			}
		})
	}
}

func TestBasicAuthValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"missing password", []string{"--username", "reader"}},
		{"missing username", []string{"--password", "test-password"}},
		{"empty variable", []string{"--username", "reader", "--password-env", "EMPTY_GQ_PASSWORD"}},
		{"colon username", []string{"--username", "a:b", "--password", "test-password"}},
		{"token conflict", []string{"--username", "reader", "--password", "test-password", "--token", "test-token"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GQ_TOKEN", "")
			t.Setenv("EMPTY_GQ_PASSWORD", "")
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
			defer server.Close()
			args := []string{"--config", filepath.Join(t.TempDir(), "missing.json"), "--url", server.URL}
			args = append(args, tc.args...)
			args = append(args, "ds", "list")
			cmd := root()
			cmd.SetArgs(args)
			err := cmd.Execute()
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), "test-password") || strings.Contains(err.Error(), "test-token") {
				t.Fatal("credentials leaked")
			}
			if calls != 0 {
				t.Fatal("request sent with invalid credentials")
			}
		})
	}
}

func TestBasicAuthRedirectDoesNotLeak(t *testing.T) {
	calls := 0
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) }))
	defer source.Close()
	t.Setenv("GQ_TOKEN", "")
	cmd := root()
	cmd.SetArgs([]string{"--config", filepath.Join(t.TempDir(), "missing"), "--url", source.URL, "--username", "reader", "--password", "test-password", "ds", "list"})
	if cmd.Execute() == nil {
		t.Fatal("expected redirect failure")
	}
	if calls != 0 {
		t.Fatal("followed redirect")
	}
}
