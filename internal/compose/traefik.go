package compose

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Traefik is what a container's labels tell Traefik's Docker provider. It names
// middlewares but never says what they do, since that can hold password hashes.
type Traefik struct {
	Enabled  *bool            `json:"enabled"` // nil when no label says, so Traefik's own setting decides
	Network  string           `json:"network"`
	Hosts    []TraefikHost    `json:"hosts"` // of all routers, none when turned off
	Routers  []TraefikRouter  `json:"routers"`
	Services []TraefikService `json:"services"`
}

// TraefikHost is a host name, or a pattern of them, with its path if it has one.
type TraefikHost struct {
	Name string `json:"name"`
	URL  string `json:"url"` // empty when a browser cannot open it
}

type TraefikRouter struct {
	Protocol     string   `json:"protocol"` // http, tcp, udp
	Name         string   `json:"name"`
	Rule         string   `json:"rule"` // empty means Traefik's default rule
	Entrypoints  []string `json:"entrypoints"`
	TLS          bool     `json:"tls"`
	CertResolver string   `json:"certResolver"`
	Middlewares  []string `json:"middlewares"`
	Service      string   `json:"service"`

	tlsOff bool // tls=false wins over the other tls labels
}

type TraefikService struct {
	Protocol string `json:"protocol"`
	Name     string `json:"name"`
	Port     string `json:"port"`
	Scheme   string `json:"scheme"`
}

// parseTraefik returns nil when there are no Traefik labels.
func parseTraefik(labels map[string]string) *Traefik {
	keys := slices.DeleteFunc(slices.Sorted(maps.Keys(labels)), func(key string) bool { return !strings.HasPrefix(key, "traefik.") })
	if len(keys) == 0 {
		return nil
	}
	t := &Traefik{Hosts: []TraefikHost{}, Routers: []TraefikRouter{}, Services: []TraefikService{}}
	for _, key := range keys {
		low, value := strings.ToLower(key), strings.TrimSpace(labels[key]) // Traefik ignores case after "traefik."
		switch low {
		case "traefik.enable":
			// Traefik skips a container when it cannot read this.
			on, _ := strconv.ParseBool(value)
			t.Enabled = &on
		case "traefik.docker.network":
			t.Network = value
		}
		part := strings.SplitN(low, ".", 5)
		if len(part) < 4 || !slices.Contains([]string{"http", "tcp", "udp"}, part[1]) {
			continue
		}
		name, field := strings.Split(key, ".")[3], strings.Join(part[4:], "")
		switch part[2] {
		case "routers":
			t.router(part[1], name).set(field, value)
		case "services":
			s := t.service(part[1], name)
			switch field {
			case "loadbalancer.server.port":
				s.Port = value
			case "loadbalancer.server.scheme":
				s.Scheme = value
			}
		}
	}
	for i := range t.Routers {
		r := &t.Routers[i]
		r.TLS = r.TLS && !r.tlsOff
		if t.Enabled == nil || *t.Enabled {
			t.addHosts(*r)
		}
	}
	return t
}

func (t *Traefik) router(protocol, name string) *TraefikRouter {
	i := slices.IndexFunc(t.Routers, func(r TraefikRouter) bool {
		return r.Protocol == protocol && strings.EqualFold(r.Name, name)
	})
	if i < 0 {
		i = len(t.Routers)
		t.Routers = append(t.Routers, TraefikRouter{Protocol: protocol, Name: name, Entrypoints: []string{}, Middlewares: []string{}})
	}
	return &t.Routers[i]
}

func (t *Traefik) service(protocol, name string) *TraefikService {
	i := slices.IndexFunc(t.Services, func(s TraefikService) bool {
		return s.Protocol == protocol && strings.EqualFold(s.Name, name)
	})
	if i < 0 {
		i = len(t.Services)
		t.Services = append(t.Services, TraefikService{Protocol: protocol, Name: name})
	}
	return &t.Services[i]
}

func (r *TraefikRouter) set(field, value string) {
	switch field {
	case "rule":
		r.Rule = value
	case "entrypoints":
		r.Entrypoints = commas(value)
	case "middlewares":
		r.Middlewares = commas(value)
	case "service":
		r.Service = value
	case "tls":
		r.TLS = value == "" || strings.EqualFold(value, "true")
		r.tlsOff = !r.TLS
	case "tls.certresolver":
		r.CertResolver = value
	}
	if strings.HasPrefix(field, "tls.") {
		r.TLS = true
	}
}

func commas(s string) []string {
	out := []string{}
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// addHosts adds the hosts of a router. Two routers often share one, to redirect
// HTTP to HTTPS, so each is listed once and HTTPS wins.
func (t *Traefik) addHosts(r TraefikRouter) {
	for _, h := range ruleHosts(r.Rule) {
		host := TraefikHost{Name: h.name + h.path}
		if r.Protocol == "http" && !h.pattern && hostname.MatchString(h.name) {
			u := url.URL{Scheme: "http", Host: h.name, Path: h.path}
			if r.TLS {
				u.Scheme = "https"
			}
			host.URL = u.String()
		}
		i := slices.IndexFunc(t.Hosts, func(o TraefikHost) bool { return o.Name == host.Name })
		if i < 0 {
			t.Hosts = append(t.Hosts, host)
		} else if t.Hosts[i].URL == "" || strings.HasPrefix(host.URL, "https:") {
			t.Hosts[i] = host
		}
	}
}

var hostname = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]*[A-Za-z0-9_])?$`)

type ruleHost struct {
	name, path string
	pattern    bool
}

// ruleHosts lists the hosts a rule asks for. Traefik reads rules with Go's
// expression parser too, so both agree on quotes, brackets and precedence.
func ruleHosts(rule string) []ruleHost {
	expr, err := parser.ParseExpr(rule)
	if err != nil {
		return nil
	}
	var out []ruleHost
	var walk func(e ast.Expr, paths []string)
	walk = func(e ast.Expr, paths []string) {
		switch e := e.(type) {
		case *ast.ParenExpr:
			walk(e.X, paths)
		case *ast.BinaryExpr:
			left, right := paths, paths
			if e.Op == token.LAND {
				left, right = slices.Concat(paths, rulePaths(e.Y)), slices.Concat(paths, rulePaths(e.X))
			}
			walk(e.X, left)
			walk(e.Y, right)
		case *ast.CallExpr:
			name, args := matcher(e)
			if !slices.Contains([]string{"host", "hostheader", "hostregexp", "hostsni", "hostsniregexp"}, name) {
				return
			}
			path := ""
			if len(paths) == 1 && strings.HasPrefix(paths[0], "/") && paths[0] != "/" && !strings.Contains(paths[0], "{") {
				path = paths[0]
			}
			for _, a := range args {
				if a != "" && a != "*" { // HostSNI(`*`) takes any
					out = append(out, ruleHost{a, path, strings.HasSuffix(name, "regexp")})
				}
			}
		}
		// Anything else is a "not", which names hosts it does not serve.
	}
	walk(expr, nil)
	return out
}

// rulePaths lists the paths that every match of e must have.
func rulePaths(e ast.Expr) []string {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return rulePaths(e.X)
	case *ast.BinaryExpr:
		if e.Op == token.LAND {
			return slices.Concat(rulePaths(e.X), rulePaths(e.Y))
		}
	case *ast.CallExpr:
		if name, args := matcher(e); name == "path" || name == "pathprefix" {
			return args
		}
	}
	return nil
}

func matcher(e *ast.CallExpr) (name string, args []string) {
	fn, ok := e.Fun.(*ast.Ident)
	if !ok {
		return "", nil
	}
	for _, a := range e.Args {
		if lit, ok := a.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				args = append(args, s)
			}
		}
	}
	return strings.ToLower(fn.Name), args
}
