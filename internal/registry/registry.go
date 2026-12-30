// Package registry asks image registries which image a tag points at now.
package registry

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Client reads digests. It never logs, and its errors are short texts for the
// user that hold no address, token or password.
type Client struct {
	http   *http.Client
	config string // Docker's config.json, read again for every login
}

func NewClient() *Client {
	dir := os.Getenv("DOCKER_CONFIG")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".docker")
	}
	return newClient(&http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		DialContext:            (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout:    5 * time.Second,
		IdleConnTimeout:        10 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		ForceAttemptHTTP2:      true,
	}, filepath.Join(dir, "config.json"))
}

func newClient(t http.RoundTripper, config string) *Client {
	return &Client{config: config, http: &http.Client{Transport: t, Timeout: 10 * time.Second, CheckRedirect: redirect}}
}

// redirect follows a registry elsewhere, but takes no login along. Go itself
// would still send it to subdomains, and to the same host without TLS.
func redirect(r *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	if !safe(r.URL, via[0].URL) {
		return errors.New("redirect to an unprotected address")
	}
	if r.URL.Host != via[0].URL.Host {
		r.Header.Del("Authorization")
	}
	return nil
}

// safe reports whether from may send us to u. Only a registry on this machine
// may use plain http, and only to stay on this machine.
func safe(u, from *url.URL) bool {
	return u.Scheme == "https" || u.Scheme == "http" && from.Scheme == "http" && loopback(u.Hostname())
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

type image struct{ host, path, tag string }

var (
	hostRule   = regexp.MustCompile(`^([A-Za-z0-9.-]+|\[[0-9a-fA-F:]+\])(:[0-9]+)?$`)
	pathRule   = regexp.MustCompile(`^[a-z0-9]+([._-]+[a-z0-9]+)*(/[a-z0-9]+([._-]+[a-z0-9]+)*)*$`)
	tagRule    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	digestRule = regexp.MustCompile(`^sha(256:[0-9a-f]{64}|512:[0-9a-f]{128})$`)
	paramRule  = regexp.MustCompile(`(\w+)="([^"]*)"`)
)

// parse splits a full reference, such as docker.io/library/nginx:latest.
func parse(ref string) (image, error) {
	host, rest, _ := strings.Cut(ref, "/")
	i := strings.LastIndex(rest, ":")
	if i < 0 || !hostRule.MatchString(host) || !pathRule.MatchString(rest[:i]) || !tagRule.MatchString(rest[i+1:]) {
		return image{}, errors.New("its name cannot be read")
	}
	return image{host, rest[:i], rest[i+1:]}, nil
}

func (i image) hub() bool { return i.host == "docker.io" || i.host == "index.docker.io" }

// name is what the user calls the registry.
func (i image) name() string {
	if i.hub() {
		return "Docker Hub"
	}
	return i.host
}

func (i image) url() string {
	u := url.URL{Scheme: "https", Host: i.host, Path: "/v2/" + i.path + "/manifests/" + i.tag}
	if i.hub() {
		u.Host = "registry-1.docker.io"
	}
	if loopback(u.Hostname()) {
		u.Scheme = "http"
	}
	return u.String()
}

// Digest returns the digest that a full reference has in its registry.
func (c *Client) Digest(ctx context.Context, ref string) (string, error) {
	img, err := parse(ref)
	if err != nil {
		return "", err
	}
	unreachable := fmt.Errorf("%s could not be reached", img.name())
	res, err := c.head(ctx, img, "")
	if err != nil {
		return "", unreachable
	}
	var login login
	if res.StatusCode == http.StatusUnauthorized {
		// Only the registry that a login is for may ask for it.
		if res.Request.URL.String() == img.url() {
			login = c.login(img)
		}
		auth, err := c.authorize(ctx, img, res, login)
		if err != nil {
			return "", err
		}
		if auth != "" {
			if res, err = c.head(ctx, img, auth); err != nil {
				return "", unreachable
			}
		}
	}
	switch code := res.StatusCode; code {
	case http.StatusOK:
		if d := res.Header.Get("Docker-Content-Digest"); digestRule.MatchString(d) {
			return d, nil
		}
		return "", fmt.Errorf("%s did not say which image it has", img.name())
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", refused(img, login)
	case http.StatusNotFound:
		return "", fmt.Errorf("%s does not have this tag", img.name())
	case http.StatusTooManyRequests:
		return "", fmt.Errorf("%s is limiting requests from here", img.name())
	default:
		return "", fmt.Errorf("%s answered with error %d", img.name(), code)
	}
}

func refused(img image, l login) error {
	switch {
	case l.hidden:
		return fmt.Errorf("Stackyard cannot read the login for %s from a credential helper", img.name())
	case l.user != "":
		return fmt.Errorf("%s refused the login", img.name())
	}
	return fmt.Errorf("%s needs a login or does not have this image", img.name())
}

// head asks for every kind of manifest, since an engine files an image under
// the digest of its index when there is one. Docker Hub does not count HEAD
// as a pull.
func (c *Client) head(ctx context.Context, img image, auth string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodHead, img.url(), nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "stackyard")
	r.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	res, err := c.http.Do(r)
	if err != nil {
		return nil, err
	}
	res.Body.Close()
	return res, nil
}

// authorize answers a registry's challenge with a header for the next try, or
// "" when there is no way to answer it.
func (c *Client) authorize(ctx context.Context, img image, res *http.Response, l login) (string, error) {
	kind, params := challenge(res.Header.Values("WWW-Authenticate"))
	if kind == "basic" && l.user != "" {
		return "Basic " + l.basic(), nil
	}
	if kind != "bearer" {
		return "", nil
	}
	failed := fmt.Errorf("the login service of %s could not be reached", img.name())
	u, err := url.Parse(params["realm"])
	if err != nil || !safe(u, res.Request.URL) {
		return "", failed
	}
	q := u.Query()
	q.Set("scope", "repository:"+img.path+":pull")
	if s := params["service"]; s != "" {
		q.Set("service", s)
	}
	u.RawQuery, u.User = q.Encode(), nil
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", failed
	}
	r.Header.Set("User-Agent", "stackyard")
	if l.user != "" {
		r.Header.Set("Authorization", "Basic "+l.basic())
	}
	tok, err := c.http.Do(r)
	if err != nil {
		return "", failed
	}
	defer tok.Body.Close()
	switch code := tok.StatusCode; {
	case code == http.StatusTooManyRequests:
		return "", fmt.Errorf("%s is limiting requests from here", img.name())
	case code >= 500:
		return "", failed
	case code != http.StatusOK:
		return "", refused(img, l)
	}
	var body struct {
		Token  string
		Access string `json:"access_token"`
	}
	if json.NewDecoder(io.LimitReader(tok.Body, 1<<20)).Decode(&body) != nil || body.Token+body.Access == "" {
		return "", failed
	}
	if body.Token == "" {
		body.Token = body.Access
	}
	return "Bearer " + body.Token, nil
}

// challenge reads WWW-Authenticate headers, preferring the token kind.
func challenge(headers []string) (kind string, params map[string]string) {
	for _, h := range headers {
		k, rest, _ := strings.Cut(h, " ")
		k = strings.ToLower(k)
		if k != "bearer" && (k != "basic" || kind != "") {
			continue
		}
		kind, params = k, map[string]string{}
		for _, m := range paramRule.FindAllStringSubmatch(rest, -1) {
			params[strings.ToLower(m[1])] = m[2]
		}
		if k == "bearer" {
			break
		}
	}
	return kind, params
}

type login struct {
	user, pass string
	hidden     bool // there is one, but only a credential helper can read it
}

func (l login) basic() string {
	return base64.StdEncoding.EncodeToString([]byte(l.user + ":" + l.pass))
}

// login finds what "docker login" saved for the image's registry.
func (c *Client) login(img image) login {
	b, err := os.ReadFile(c.config)
	if err != nil {
		return login{}
	}
	var file struct {
		Auths map[string]struct {
			Auth          string
			IdentityToken string
		}
		CredHelpers map[string]string
	}
	if json.Unmarshal(b, &file) != nil {
		return login{}
	}
	for _, key := range slices.Sorted(maps.Keys(file.Auths)) {
		if !img.owns(key) {
			continue
		}
		a := file.Auths[key]
		// With a helper, Docker leaves an empty entry here.
		plain, _ := base64.StdEncoding.DecodeString(a.Auth)
		user, pass, ok := strings.Cut(strings.TrimRight(string(plain), "\x00"), ":")
		if !ok || user == "" || a.IdentityToken != "" {
			return login{hidden: true}
		}
		return login{user: user, pass: pass}
	}
	for key := range file.CredHelpers {
		if img.owns(key) {
			return login{hidden: true}
		}
	}
	return login{}
}

// owns reports whether a key of Docker's config file names the image's
// registry. Docker Hub's is https://index.docker.io/v1/.
func (i image) owns(key string) bool {
	_, after, ok := strings.Cut(key, "://")
	if !ok {
		after = key
	}
	host, _, _ := strings.Cut(after, "/")
	if i.hub() {
		return host == "docker.io" || host == "index.docker.io" || host == "registry-1.docker.io"
	}
	return host == i.host
}
