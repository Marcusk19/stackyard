package compose

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"time"
)

const (
	labelProject = "com.docker.compose.project"
	labelService = "com.docker.compose.service"
	labelDir     = "com.docker.compose.project.working_dir"
	labelFiles   = "com.docker.compose.project.config_files"
	labelHash    = "com.docker.compose.config-hash"
	labelOneoff  = "com.docker.compose.oneoff"

	labelPodmanCompose = "io.podman.compose.version"
)

// Port is a published container port.
type Port struct {
	Host      string `json:"host"`
	Container string `json:"container"`
}

// Container is a container that belongs to some compose project.
type Container struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Service  string    `json:"service"`
	Image    string    `json:"image"`
	State    string    `json:"state"`
	Health   string    `json:"health"`
	ExitCode int       `json:"exitCode"`
	Restarts int       `json:"restarts"`
	Created  time.Time `json:"created"`
	Started  time.Time `json:"started"`
	Ports    []Port    `json:"ports"`

	// NewImage is true when the image tag now points at a different local image.
	NewImage bool `json:"newImage"`

	// Traefik is nil when the container has no Traefik labels.
	Traefik *Traefik `json:"traefik"`

	Project string   `json:"-"`
	Dir     string   `json:"-"`
	Files   []string `json:"-"`
	Hash    string   `json:"-"`

	// PodmanCompose is true when podman-compose made it. Compose v2 neither
	// replaces nor removes such a container, but starts a second one beside it.
	PodmanCompose bool `json:"-"`

	imageID string
	digests []string // of the local image under the same tag, as name@sha256:...
}

type inspected struct {
	ID           string `json:"Id"`
	Name         string
	Created      time.Time
	Image        string
	RestartCount int
	State        struct {
		Status    string
		ExitCode  int
		StartedAt time.Time
		Health    *struct{ Status string }
	}
	Config struct {
		Image  string
		Labels map[string]string
	}
	NetworkSettings struct {
		Ports map[string][]struct{ HostIp, HostPort string }
	}
}

// CLI names the tool that lists containers. Engines with the same CLI share containers.
func (e Engine) CLI() string { return e.cli }

// Containers lists every compose container the engine knows, running or not.
func (e Engine) Containers(ctx context.Context) ([]Container, error) {
	// A container can vanish between listing and inspecting. Docker then still
	// prints the others, but Podman prints nothing, so look again.
	for try := 1; ; try++ {
		list, err := e.containers(ctx)
		if err == nil || try == 4 || !strings.Contains(strings.ToLower(err.Error()), "no such") && !strings.Contains(err.Error(), "no container with") {
			return list, err
		}
	}
}

func (e Engine) containers(ctx context.Context) ([]Container, error) {
	ids, err := output(ctx, "", nil, e.cli, "ps", "-aq", "--no-trunc", "--filter", "label="+labelProject)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(ids))
	if len(fields) == 0 {
		return nil, nil
	}
	out, runErr := output(ctx, "", nil, append([]string{e.cli, "inspect", "--type", "container"}, fields...)...)
	var raw []inspected
	err = json.Unmarshal(out, &raw)
	if runErr != nil && len(raw) == 0 {
		return nil, runErr
	}
	if err != nil {
		return nil, fmt.Errorf("read %s inspect: %w", e.cli, err)
	}

	var list []Container
	var refs []string
	for _, r := range raw {
		l := r.Config.Labels
		if strings.EqualFold(l[labelOneoff], "true") {
			continue
		}
		c := Container{
			ID: r.ID, Name: strings.TrimPrefix(r.Name, "/"), Service: l[labelService], Image: r.Config.Image,
			State: r.State.Status, ExitCode: r.State.ExitCode, Restarts: r.RestartCount,
			Created: r.Created, Started: r.State.StartedAt, Ports: []Port{},
			Project: l[labelProject], Dir: l[labelDir], Hash: l[labelHash], imageID: trimID(r.Image),
			PodmanCompose: l[labelPodmanCompose] != "", Traefik: parseTraefik(l),
		}
		if l[labelFiles] != "" {
			c.Files = strings.Split(l[labelFiles], ",")
		}
		if h := r.State.Health; h != nil && h.Status != "none" {
			c.Health = h.Status
		}
		for port, binds := range r.NetworkSettings.Ports {
			for _, b := range binds {
				p := Port{Host: b.HostPort, Container: port}
				if !slices.Contains(c.Ports, p) {
					c.Ports = append(c.Ports, p)
				}
			}
		}
		slices.SortFunc(c.Ports, func(a, b Port) int {
			return strings.Compare(a.Container+a.Host, b.Container+b.Host)
		})
		list = append(list, c)
		if c.Image != "" && !slices.Contains(refs, c.Image) {
			refs = append(refs, c.Image)
		}
	}
	slices.SortFunc(list, func(a, b Container) int { return strings.Compare(a.Name, b.Name) })

	local := e.localImages(ctx, refs)
	for i := range list {
		img := local[fullRef(list[i].Image)]
		list[i].NewImage = img.id != "" && img.id != list[i].imageID
		list[i].digests = img.digests
	}
	return list, nil
}

type localImage struct {
	id      string
	digests []string
}

// localImages maps full image references to local images. Missing images are left out.
func (e Engine) localImages(ctx context.Context, refs []string) map[string]localImage {
	images := map[string]localImage{}
	if len(refs) == 0 {
		return images
	}
	out, _ := output(ctx, "", nil, append([]string{e.cli, "image", "inspect"}, refs...)...)
	var raw []struct {
		ID          string `json:"Id"`
		RepoTags    []string
		RepoDigests []string
	}
	if json.Unmarshal(out, &raw) != nil {
		return images
	}
	for _, r := range raw {
		for _, t := range r.RepoTags {
			images[fullRef(t)] = localImage{trimID(r.ID), r.RepoDigests}
		}
	}
	// Podman files images built here under localhost/, but finds them without it.
	for ref, img := range images {
		if short, ok := strings.CutPrefix(ref, "localhost/"); ok && images[fullRef(short)].id == "" {
			images[fullRef(short)] = img
		}
	}
	return images
}

// Tag returns the image tag, in full, that a pull would fetch again for a
// deployed service, and the digests its registry had for the image that is on
// this machine under that tag. The tag is "" when a pull would fetch nothing.
func (s Service) Tag(containers []Container) (ref string, digests []string) {
	ref = fullRef(s.Image)
	if s.Image == "" || s.Build || s.noPull || s.keeps || strings.Contains(ref, "@") || strings.HasPrefix(ref, "localhost/") {
		return "", nil
	}
	i := slices.IndexFunc(containers, func(c Container) bool { return fullRef(c.Image) == ref })
	if i < 0 {
		return "", nil // deploying comes first
	}
	repo := ref[:strings.LastIndex(ref, ":")]
	for _, d := range containers[i].digests {
		if name, digest, ok := strings.Cut(fullRef(d), "@"); ok && name == repo {
			digests = append(digests, digest)
		}
	}
	slices.Sort(digests)
	return ref, digests
}

func trimID(id string) string { return strings.TrimPrefix(id, "sha256:") }

// fullRef expands "nginx" to "docker.io/library/nginx:latest", since engines
// disagree on how much of a name they print.
func fullRef(ref string) string {
	first, rest, slash := strings.Cut(ref, "/")
	switch {
	case !slash:
		ref = "docker.io/library/" + ref
	case !strings.ContainsAny(first, ".:") && first != "localhost":
		ref = "docker.io/" + ref
	case first == "docker.io" && !strings.Contains(rest, "/"):
		ref = "docker.io/library/" + rest
	}
	if !strings.Contains(ref, "@") && !strings.Contains(ref[strings.LastIndex(ref, "/"):], ":") {
		ref += ":latest"
	}
	return ref
}

// Logs streams a container's recent and new log lines to w until ctx ends.
func (e Engine) Logs(ctx context.Context, containerID string, w io.Writer) error {
	return Run(ctx, "", w, []string{e.cli, "logs", "-f", "--tail", "300", containerID})
}

var (
	ErrNoFolder = errors.New("this folder is not in the container, or cannot be opened")
	ErrNoShell  = errors.New("this container has no shell, so its folders cannot be listed")
)

// The folder arrives as an argument, so nothing in it is read as shell code.
const listFolders = `cd "$1" 2>/dev/null || exit 3
for d in */; do [ -d "$d" ] && printf '%s\0' "${d%/}"; done
exit 0`

// Folders lists the visible folders inside a folder of a running container.
func (e Engine) Folders(ctx context.Context, containerID, dir string) ([]string, error) {
	out, err := output(ctx, "", nil, e.cli, "exec", containerID, "sh", "-c", listFolders, "sh", dir)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 3:
			return nil, ErrNoFolder
		case 126, 127:
			return nil, ErrNoShell
		}
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// Events calls onEvent for each container event until ctx ends or the engine goes away.
func (e Engine) Events(ctx context.Context, onEvent func()) error {
	pr, pw := io.Pipe()
	go func() {
		format := "{{json .}}"
		if e.cli == "podman" {
			format = "json"
		}
		pw.CloseWithError(Run(ctx, "", pw, []string{e.cli, "events", "--format", format}))
	}()
	defer pr.Close()
	r := bufio.NewReader(pr)
	for {
		line, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return err
		}
		if len(line) > 1 {
			onEvent()
		}
	}
}
