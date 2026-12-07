package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

type Profile struct {
	URL         string `json:"url"`
	Token       string `json:"token,omitempty"`
	TokenEnv    string `json:"token_env,omitempty"`
	Org         string `json:"org_id,omitempty"`
	Username    string `json:"username,omitempty"`
	PasswordEnv string `json:"password_env,omitempty"`
}
type Config struct {
	Current  string             `json:"current"`
	Profiles map[string]Profile `json:"profiles"`
}

var version = "0.1.1"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := root().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if ctx.Err() != nil {
			os.Exit(130)
		}
		os.Exit(1)
	}
}
func root() *cobra.Command {
	v := viper.New()
	v.SetEnvPrefix("GQ")
	v.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	v.AutomaticEnv()
	r := &cobra.Command{Use: "gq", Short: "Query and manage Grafana data sources", Version: version, SilenceUsage: true, SilenceErrors: true}
	dir, _ := os.UserConfigDir()
	flags := r.PersistentFlags()
	flags.String("config", filepath.Join(dir, "gq", "config.yaml"), "Configuration path")
	flags.String("profile", "", "Named environment")
	flags.String("url", "", "Grafana URL")
	flags.String("token", "", "Bearer token")
	flags.String("username", "", "Grafana username for HTTP Basic authentication")
	flags.String("password", "", "Grafana password (prefer --password-env)")
	flags.String("password-env", "", "Environment variable holding Grafana password")
	flags.String("cookie-name", "", "Authentication cookie name (requires --cookie-env)")
	flags.String("cookie-env", "", "Environment variable holding authentication cookie value")
	flags.String("org-id", "", "Organization ID")
	flags.Duration("timeout", 30*time.Second, "HTTP timeout")
	flags.StringP("output", "o", "json", "json or table")
	v.BindPFlags(flags)
	load := func() (Config, error) {
		c := Config{Profiles: map[string]Profile{}}
		b, e := os.ReadFile(v.GetString("config"))
		if os.IsNotExist(e) {
			return c, nil
		}
		if e != nil {
			return c, e
		}
		e = json.Unmarshal(b, &c)
		return c, e
	}
	save := func(c Config) error {
		p := v.GetString("config")
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			return e
		}
		b, _ := json.MarshalIndent(c, "", "  ")
		return os.WriteFile(p, b, 0600)
	}
	request := func(cmd *cobra.Command, method, path string, body any) (map[string]any, error) {
		c, e := load()
		if e != nil {
			return nil, e
		}
		name := v.GetString("profile")
		if name == "" {
			name = c.Current
		}
		p := c.Profiles[name]
		if name != "" && p.URL == "" {
			return nil, fmt.Errorf("unknown profile %q", name)
		}
		if x := v.GetString("url"); x != "" {
			p.URL = x
		}
		token := p.Token
		if p.TokenEnv != "" {
			token = os.Getenv(p.TokenEnv)
		}
		if x := v.GetString("token"); x != "" {
			token = x
		}
		org := p.Org
		if x := v.GetString("org-id"); x != "" {
			org = x
		}
		u, e := url.Parse(p.URL)
		if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, fmt.Errorf("valid Grafana URL required")
		}
		b, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		req, e := http.NewRequestWithContext(cmd.Context(), method, strings.TrimRight(p.URL, "/")+path, requestBody(body, b))
		if e != nil {
			return nil, e
		}
		req.Header.Set("Content-Type", "application/json")
		username := p.Username
		if x := v.GetString("username"); x != "" {
			username = x
		}
		passwordEnv := p.PasswordEnv
		if x := v.GetString("password-env"); x != "" {
			passwordEnv = x
		}
		password := ""
		if passwordEnv != "" {
			password = os.Getenv(passwordEnv)
		}
		if x := v.GetString("password"); x != "" {
			password = x
		}
		basicRequested := username != "" || passwordEnv != "" || password != ""
		if basicRequested {
			if token != "" {
				return nil, fmt.Errorf("basic authentication and bearer token cannot be used together")
			}
			if username == "" || password == "" {
				return nil, fmt.Errorf("basic authentication requires username and a non-empty password")
			}
			if strings.Contains(username, ":") {
				return nil, fmt.Errorf("basic authentication username must not contain a colon")
			}
			req.SetBasicAuth(username, password)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		cookieName, cookieEnv := v.GetString("cookie-name"), v.GetString("cookie-env")
		if cookieName != "" || cookieEnv != "" {
			if cookieName == "" || cookieEnv == "" {
				return nil, fmt.Errorf("--cookie-name and --cookie-env must be used together")
			}
			value := os.Getenv(cookieEnv)
			if value == "" {
				return nil, fmt.Errorf("cookie environment variable is empty")
			}
			cookie := &http.Cookie{Name: cookieName, Value: value}
			if cookie.Valid() != nil {
				return nil, fmt.Errorf("invalid authentication cookie")
			}
			req.AddCookie(cookie)
		}
		if org != "" {
			req.Header.Set("X-Grafana-Org-Id", org)
		}
		client := http.Client{Timeout: v.GetDuration("timeout"), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, e := client.Do(req)
		if e != nil {
			return nil, fmt.Errorf("grafana request failed: %w", e)
		}
		defer res.Body.Close()
		var result any
		e = json.NewDecoder(res.Body).Decode(&result)
		out := map[string]any{}
		if m, ok := result.(map[string]any); ok {
			out = m
		} else {
			out["data"] = result
		}
		if res.StatusCode >= 300 {
			return nil, fmt.Errorf("grafana HTTP %d", res.StatusCode)
		}
		return out, e
	}
	print := func(cmd *cobra.Command, m map[string]any) error {
		if v.GetString("output") == "json" {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if x, ok := m["data"]; ok {
				return enc.Encode(x)
			}
			return enc.Encode(m)
		}
		if v.GetString("output") != "table" {
			return fmt.Errorf("output must be json or table")
		}
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
		if results, ok := m["results"].(map[string]any); ok {
			for ref, val := range results {
				result, _ := val.(map[string]any)
				frames, _ := result["frames"].([]any)
				for i, f := range frames {
					frame, _ := f.(map[string]any)
					schema, _ := frame["schema"].(map[string]any)
					data, _ := frame["data"].(map[string]any)
					fields, _ := schema["fields"].([]any)
					cols, _ := data["values"].([]any)
					fmt.Fprintf(w, "Query %s frame %d\n", ref, i)
					for _, f := range fields {
						field, _ := f.(map[string]any)
						fmt.Fprintf(w, "%v %v\t", field["name"], field["labels"])
					}
					fmt.Fprintln(w)
					rows := 0
					for _, c := range cols {
						if a, ok := c.([]any); ok && len(a) > rows {
							rows = len(a)
						}
					}
					for row := 0; row < rows; row++ {
						for _, c := range cols {
							a, _ := c.([]any)
							if row < len(a) {
								fmt.Fprintf(w, "%v\t", a[row])
							} else {
								fmt.Fprint(w, "\t")
							}
						}
						fmt.Fprintln(w)
					}
				}
			}
		} else if items, ok := m["data"].([]any); ok {
			fmt.Fprintln(w, "UID\tNAME\tTYPE\tURL")
			for _, item := range items {
				d, _ := item.(map[string]any)
				fmt.Fprintf(w, "%v\t%v\t%v\t%v\n", d["uid"], d["name"], d["type"], d["url"])
			}
		} else {
			for k, val := range m {
				fmt.Fprintf(w, "%s\t%v\n", k, val)
			}
		}
		return w.Flush()
	}
	read := func(cmd *cobra.Command, p string) (map[string]any, error) {
		var b []byte
		var e error
		if p == "-" {
			b, e = io.ReadAll(cmd.InOrStdin())
		} else {
			b, e = os.ReadFile(p)
		}
		if e != nil {
			return nil, e
		}
		m := map[string]any{}
		e = json.Unmarshal(b, &m)
		return m, e
	}
	cfg := &cobra.Command{Use: "config"}
	r.AddCommand(cfg)
	for _, action := range []string{"set", "use", "list", "show", "delete"} {
		a := action
		c := &cobra.Command{Use: a + " [name]", RunE: func(cmd *cobra.Command, args []string) error {
			c, e := load()
			if e != nil {
				return e
			}
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			switch a {
			case "set":
				u, _ := cmd.Flags().GetString("url")
				t, _ := cmd.Flags().GetString("token")
				te, _ := cmd.Flags().GetString("token-env")
				org, _ := cmd.Flags().GetString("org-id")
				username, _ := cmd.Flags().GetString("username")
				passwordEnv, _ := cmd.Flags().GetString("password-env")
				if (username != "" || passwordEnv != "") && (t != "" || te != "") {
					return fmt.Errorf("basic authentication and bearer token cannot be used together")
				}
				if (username == "") != (passwordEnv == "") {
					return fmt.Errorf("--username and --password-env must be used together when saving a profile")
				}
				if strings.Contains(username, ":") {
					return fmt.Errorf("basic authentication username must not contain a colon")
				}
				c.Profiles[name] = Profile{URL: u, Token: t, TokenEnv: te, Org: org, Username: username, PasswordEnv: passwordEnv}
				if c.Current == "" {
					c.Current = name
				}
				return save(c)
			case "use":
				if _, ok := c.Profiles[name]; !ok {
					return fmt.Errorf("unknown profile")
				}
				c.Current = name
				return save(c)
			case "delete":
				delete(c.Profiles, name)
				if c.Current == name {
					c.Current = ""
				}
				return save(c)
			default:
				for n, p := range c.Profiles {
					p.Token = ""
					c.Profiles[n] = p
				}
				if a == "show" {
					return json.NewEncoder(cmd.OutOrStdout()).Encode(c.Profiles[name])
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(c)
			}
		}}
		if a == "list" {
			c.Args = cobra.NoArgs
		} else {
			c.Args = cobra.ExactArgs(1)
		}
		if a == "set" {
			c.Flags().String("url", "", "Grafana URL")
			c.MarkFlagRequired("url")
			c.Flags().String("token", "", "Saved token")
			c.Flags().String("token-env", "", "Token environment variable")
			c.Flags().String("org-id", "", "Organization")
			c.Flags().String("username", "", "Saved Grafana username")
			c.Flags().String("password-env", "", "Password environment variable; password is never saved")
		}
		cfg.AddCommand(c)
	}
	ds := &cobra.Command{Use: "datasource", Aliases: []string{"ds"}}
	r.AddCommand(ds)
	for _, action := range []string{"list", "get", "create", "update", "delete", "health"} {
		a := action
		var file string
		c := &cobra.Command{Use: a + " [uid]", RunE: func(cmd *cobra.Command, args []string) error {
			method, path := "GET", "/api/datasources"
			var body any
			if len(args) > 0 {
				path += "/uid/" + url.PathEscape(args[0])
			}
			switch a {
			case "health":
				path += "/health"
			case "delete":
				method = "DELETE"
			case "create", "update":
				m, e := read(cmd, file)
				if e != nil {
					return e
				}
				body = m
				method = "POST"
				if a == "update" {
					method = "PUT"
					old, e := request(cmd, "GET", path, nil)
					if e != nil {
						return e
					}
					delete(old, "secureJsonFields")
					merge(old, m)
					body = old
				}
			}
			m, e := request(cmd, method, path, body)
			if e != nil {
				return e
			}
			return print(cmd, m)
		}}
		if a == "list" || a == "create" {
			c.Args = cobra.NoArgs
		} else {
			c.Args = cobra.ExactArgs(1)
		}
		if a == "create" || a == "update" {
			c.Flags().StringVarP(&file, "file", "f", "", "JSON input; - for stdin")
			c.MarkFlagRequired("file")
		}
		ds.AddCommand(c)
	}
	var file, uid, expr, from, to, interval string
	var instant bool
	var points, limit int
	q := &cobra.Command{Use: "query", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		var body map[string]any
		if file != "" {
			var e error
			body, e = read(cmd, file)
			if e != nil {
				return e
			}
		} else {
			if uid == "" || expr == "" {
				return fmt.Errorf("--datasource and --expr required")
			}
			ds, e := request(cmd, "GET", "/api/datasources/uid/"+url.PathEscape(uid), nil)
			if e != nil {
				return e
			}
			typ, _ := ds["type"].(string)
			model := map[string]any{"refId": "A", "datasource": map[string]any{"uid": uid, "type": typ}, "intervalMs": 1000, "maxDataPoints": points}
			d, e := time.ParseDuration(interval)
			if e != nil || d <= 0 {
				return fmt.Errorf("invalid interval")
			}
			model["intervalMs"] = d.Milliseconds()
			switch typ {
			case "prometheus":
				model["expr"] = expr
				model["instant"] = instant
				model["range"] = !instant
			case "loki":
				model["expr"] = expr
				model["queryType"] = "range"
				if instant {
					model["queryType"] = "instant"
				}
				model["maxLines"] = limit
			case "mysql", "postgres", "grafana-postgresql-datasource":
				model["rawSql"] = expr
				model["format"] = "table"
				model["rawQuery"] = true
			case "elasticsearch":
				model["query"] = expr
				model["metrics"] = []any{map[string]any{"id": "1", "type": "logs", "settings": map[string]any{"limit": limit}}}
				model["bucketAggs"] = []any{}
			default:
				return fmt.Errorf("unsupported shortcut type %s; use --file", typ)
			}
			body = map[string]any{"from": from, "to": to, "queries": []any{model}}
		}
		m, e := request(cmd, "POST", "/api/ds/query", body)
		if e != nil {
			return e
		}
		if e = print(cmd, m); e != nil {
			return e
		}
		if results, ok := m["results"].(map[string]any); ok {
			for ref, val := range results {
				if x, ok := val.(map[string]any); ok {
					if x["error"] != nil {
						return fmt.Errorf("query %s failed", ref)
					}
				}
			}
		}
		return nil
	}}
	q.Flags().StringVarP(&file, "file", "f", "", "Complete Grafana query JSON")
	q.Flags().StringVarP(&uid, "datasource", "d", "", "Data source UID")
	q.Flags().StringVar(&expr, "expr", "", "Query expression")
	q.Flags().StringVar(&from, "from", "now-1h", "Start time")
	q.Flags().StringVar(&to, "to", "now", "End time")
	q.Flags().StringVar(&interval, "interval", "1s", "Query interval")
	q.Flags().IntVar(&points, "max-data-points", 1000, "Maximum points")
	q.Flags().IntVar(&limit, "limit", 1000, "Log limit")
	q.Flags().BoolVar(&instant, "instant", false, "Instant query")
	for _, name := range []string{"datasource", "expr", "from", "to", "interval", "max-data-points", "limit", "instant"} {
		q.MarkFlagsMutuallyExclusive("file", name)
	}
	r.AddCommand(q)
	return r
}
func merge(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				merge(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
}

// GET and DELETE requests without a payload must not carry a JSON null body.
func requestBody(body any, encoded []byte) io.Reader {
	if body == nil {
		return nil
	}
	return bytes.NewReader(encoded)
}
