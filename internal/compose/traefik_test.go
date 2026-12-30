package compose

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestTraefikIsNilWithoutLabels(t *testing.T) {
	for _, labels := range []map[string]string{nil, {}, {"com.example.traefik.enable": "true", "traefikish": "x", "Traefik.enable": "true"}} {
		if got := parseTraefik(labels); got != nil {
			t.Errorf("%v: got %+v", labels, got)
		}
	}
}

func TestTraefikSettings(t *testing.T) {
	got := parseTraefik(map[string]string{
		"traefik.enable":                                                "true",
		"traefik.docker.network":                                        "proxy",
		"traefik.HTTP.Routers.Shop.Rule":                                "Host(`shop.example.com`) || Host(`www.example.com`)",
		"traefik.http.routers.shop.entryPoints":                         "websecure, web",
		"traefik.http.routers.shop.tls.certResolver":                    "letsencrypt",
		"traefik.http.routers.shop.middlewares":                         "auth,gzip@file",
		"traefik.http.routers.shop.service":                             "shop",
		"traefik.http.services.shop.loadbalancer.server.port":           "8443",
		"traefik.http.services.shop.loadbalancer.server.scheme":         "https",
		"traefik.http.middlewares.auth.basicauth.users":                 "me:$apr1$secret",
		"traefik.http.middlewares.key.headers.customrequestheaders.Key": "secret",
		"traefik.tcp.routers.db.rule":                                   "HostSNI(`db.example.com`)",
		"traefik.tcp.routers.db.tls":                                    "true",
		"traefik.tcp.services.db.loadbalancer.server.port":              "5432",
	})
	on := true
	want := &Traefik{
		Enabled: &on, Network: "proxy",
		Hosts: []TraefikHost{
			{"shop.example.com", "https://shop.example.com"},
			{"www.example.com", "https://www.example.com"},
			{"db.example.com", ""},
		},
		Routers: []TraefikRouter{
			{Protocol: "http", Name: "Shop", Rule: "Host(`shop.example.com`) || Host(`www.example.com`)", Entrypoints: []string{"websecure", "web"}, TLS: true, CertResolver: "letsencrypt", Middlewares: []string{"auth", "gzip@file"}, Service: "shop"},
			{Protocol: "tcp", Name: "db", Rule: "HostSNI(`db.example.com`)", Entrypoints: []string{}, TLS: true, Middlewares: []string{}},
		},
		Services: []TraefikService{{"http", "shop", "8443", "https"}, {"tcp", "db", "5432", ""}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if out, _ := json.Marshal(got); strings.Contains(string(out), "secret") {
		t.Errorf("a middleware definition got out: %s", out)
	}
}

func TestTraefikEnable(t *testing.T) {
	for value, want := range map[string]bool{"true": true, "True": true, "1": true, "false": false, "0": false, "yes": false} {
		got := parseTraefik(map[string]string{"traefik.enable": value, "traefik.http.routers.a.rule": "Host(`a.example.com`)"})
		if got.Enabled == nil || *got.Enabled != want {
			t.Errorf("%q: got %v", value, got.Enabled)
		}
		if (len(got.Hosts) == 1) != want {
			t.Errorf("%q: hosts %v", value, got.Hosts)
		}
	}
	got := parseTraefik(map[string]string{"traefik.http.routers.a.rule": "Host(`a.example.com`)"})
	if got.Enabled != nil || len(got.Hosts) != 1 {
		t.Errorf("no label: got %+v", got)
	}
}

func TestTraefikHosts(t *testing.T) {
	for rule, want := range map[string][]string{
		"Host(`a.io`)":                                           {"http://a.io"},
		`Host("a.io")`:                                           {"http://a.io"},
		"host(`a.io`)":                                           {"http://a.io"},
		"Host(`a.io`, `b.io`)":                                   {"http://a.io", "http://b.io"},
		"Host(`a.io`) || Host(`b.io`)":                           {"http://a.io", "http://b.io"},
		"Host(`a.io`) || Host(`a.io`)":                           {"http://a.io"},
		"Host(`a.io`) && PathPrefix(`/x`)":                       {"http://a.io/x"},
		"(Host(`a.io`) || Host(`b.io`)) && Path(`/x y`)":         {"http://a.io/x%20y", "http://b.io/x%20y"},
		"Host(`a.io`) || Host(`b.io`) && PathPrefix(`/x`)":       {"http://a.io", "http://b.io/x"},
		"PathPrefix(`/x`) && Method(`GET`) && Host(`a.io`)":      {"http://a.io/x"},
		"Host(`a.io`) && (PathPrefix(`/x`) || PathPrefix(`/y`))": {"http://a.io"},
		"Host(`a.io`) && PathPrefix(`/x`, `/y`)":                 {"http://a.io"},
		"Host(`a.io`) && PathPrefix(`/{id:[0-9]+}`)":             {"http://a.io"},
		"Host(`a.io`) && PathPrefix(`@evil.io`)":                 {"http://a.io"},
		"Host(`a.io`) && !PathPrefix(`/x`)":                      {"http://a.io"},
		"Host(`a.io`) && !Host(`b.io`)":                          {"http://a.io"},
		"!(Host(`a.io`) || Host(`b.io`))":                        nil,
		"HostRegexp(`^.+\\.a\\.io$`)":                            {"text ^.+\\.a\\.io$"},
		"HostRegexp(`a.io`)":                                     {"text a.io"},
		"Host(`javascript:alert(1)`)":                            {"text javascript:alert(1)"},
		"Host(`a.io/x@b.io`)":                                    {"text a.io/x@b.io"},
		"PathPrefix(`/x`)":                                       nil,
		"Host(`a.io`":                                            nil,
		"":                                                       nil,
	} {
		var got []string
		for _, h := range parseTraefik(map[string]string{"traefik.http.routers.r.rule": rule}).Hosts {
			if h.URL == "" {
				h.URL = "text " + h.Name
			}
			got = append(got, h.URL)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", rule, got, want)
		}
	}
}

func TestTraefikTLS(t *testing.T) {
	for _, c := range []struct {
		labels map[string]string
		want   bool
	}{
		{map[string]string{}, false},
		{map[string]string{"tls": "true"}, true},
		{map[string]string{"tls": ""}, true},
		{map[string]string{"tls.certresolver": "le"}, true},
		{map[string]string{"tls": "false", "tls.certresolver": "le"}, false},
		{map[string]string{"TLS": "false", "tls.certresolver": "le"}, false},
	} {
		labels := map[string]string{"traefik.http.routers.r.rule": "Host(`a.io`)"}
		for k, v := range c.labels {
			labels["traefik.http.routers.r."+k] = v
		}
		if got := parseTraefik(labels).Routers[0].TLS; got != c.want {
			t.Errorf("%v: got %v", c.labels, got)
		}
	}
}

func TestTraefikListsAHostOnceAndPrefersHTTPS(t *testing.T) {
	got := parseTraefik(map[string]string{
		"traefik.http.routers.a.rule": "Host(`a.io`)",
		"traefik.http.routers.a.tls":  "true",
		"traefik.http.routers.b.rule": "Host(`a.io`)",
		"traefik.tcp.routers.c.rule":  "HostSNI(`a.io`) || HostSNI(`*`)",
	}).Hosts
	if want := []TraefikHost{{"a.io", "https://a.io"}}; !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}
