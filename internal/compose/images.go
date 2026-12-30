package compose

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Origin says whether an image can be downloaded again.
type Origin string

const (
	OriginRegistry Origin = "registry"
	OriginLocal    Origin = "local" // built or loaded here
	OriginUnknown  Origin = "unknown"
)

// Image is an image on this machine.
type Image struct {
	ID         string     `json:"id"`
	Names      []string   `json:"names"`      // empty when untagged
	Size       int64      `json:"size"`       // includes layers that other images share
	Created    *time.Time `json:"created"`    // nil when the tool does not say
	Containers int        `json:"containers"` // that use it, running or not
	Origin     Origin     `json:"origin"`

	shared, unique int64 // 0 when the tool does not say
}

// ImageUsage is what the images of one engine take up, in bytes.
type ImageUsage struct {
	Images []Image `json:"images"` // largest first
	Total  int64   `json:"total"`  // on disk, with shared layers counted once
	Unused int64   `json:"unused"` // the most that removing every unused image can free
}

// Adding up sizes makes the engine look at every layer, container and volume.
const usageTimeout = 2 * time.Minute

// ImageUsage measures the engine's images. It can be slow, so only call it when asked to.
func (e Engine) ImageUsage(ctx context.Context) (ImageUsage, error) {
	ctx, cancel := context.WithTimeout(ctx, usageTimeout)
	defer cancel()
	out, err := outputUntilDone(ctx, "", nil, e.cli, "system", "df", "--format", "{{json .}}")
	if err != nil {
		if strings.Contains(err.Error(), "unknown subcommand") {
			err = fmt.Errorf("This version of %s cannot tell how much space images take up. Update it to see them here.", e.cli)
		}
		return ImageUsage{}, err
	}
	total, freeable, err := parseImageTotal(out)
	if err != nil {
		return ImageUsage{}, fmt.Errorf("read %s system df: %w", e.cli, err)
	}
	// Podman tells its unused bytes, but not image by image. "docker" can be Podman
	// too, so what it printed decides, not its name.
	if freeable != nil {
		out, err := outputUntilDone(ctx, "", nil, e.cli, "images", "--format", "json")
		if err != nil {
			return ImageUsage{}, err
		}
		images, err := parsePodmanImages(out)
		if err != nil {
			return ImageUsage{}, fmt.Errorf("read %s images: %w", e.cli, err)
		}
		return newImageUsage(images, total, total-*freeable), nil
	}
	out, err = outputUntilDone(ctx, "", nil, e.cli, "system", "df", "-v", "--format", "{{json .Images}}")
	if err != nil {
		return ImageUsage{}, err
	}
	images, err := parseUsedImages(out)
	if err != nil {
		return ImageUsage{}, fmt.Errorf("read %s system df: %w", e.cli, err)
	}
	if len(images) > 0 {
		args := []string{e.cli, "image", "inspect"}
		for _, i := range images {
			args = append(args, i.ID)
		}
		// An image can vanish meanwhile. The others are still printed.
		out, _ = outputUntilDone(ctx, "", nil, args...)
		addDetails(images, out)
	}
	return newImageUsage(images, total, 0), nil
}

// newImageUsage works out the most that removing the unused images can free.
// Layers that only unused images share are freed too, and engines leave those out
// of what they call reclaimable, or print no such number per image. So count from
// the other side: the images in use keep at least used bytes, their own layers and
// the largest shared part among them.
func newImageUsage(images []Image, total, used int64) ImageUsage {
	var own, shared, largest, unusedOwn, unusedSizes int64
	for _, i := range images {
		if i.Containers > 0 {
			own += i.unique
			shared = max(shared, i.shared)
			largest = max(largest, i.Size)
		} else {
			unusedOwn += i.unique
			unusedSizes += i.Size
		}
	}
	used = max(used, own+shared, largest)
	slices.SortFunc(images, func(a, b Image) int {
		return cmp.Or(cmp.Compare(b.Size, a.Size), slices.Compare(a.Names, b.Names), strings.Compare(a.ID, b.ID))
	})
	return ImageUsage{Images: images, Total: total, Unused: max(min(unusedSizes, total-used), unusedOwn)}
}

// parseImageTotal reads the Images row of "system df". Only Podman says in bytes
// how much of it is unused.
func parseImageTotal(out []byte) (total int64, freeable *int64, err error) {
	for d := json.NewDecoder(bytes.NewReader(out)); ; {
		var row struct {
			Type, Size     string
			RawSize        *int64
			RawReclaimable *int64
		}
		if err := d.Decode(&row); err != nil {
			if err == io.EOF {
				err = errors.New("no total for images")
			}
			return 0, nil, err
		}
		if row.Type != "Images" {
			continue
		}
		if row.RawSize != nil && row.RawReclaimable != nil {
			return *row.RawSize, row.RawReclaimable, nil
		}
		total, err = parseSize(row.Size)
		return total, nil, err
	}
}

// parseUsedImages reads the images of "system df -v" from Docker and nerdctl.
func parseUsedImages(out []byte) ([]Image, error) {
	var rows []struct{ ID, Repository, Tag, CreatedAt, Size, SharedSize, UniqueSize, Containers string }
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, err
	}
	images := []Image{}
	for _, r := range rows {
		i := Image{ID: trimID(r.ID), Created: parseCreated(r.CreatedAt), Origin: OriginUnknown}
		if r.Repository != "" && r.Repository != "<none>" {
			i.Names = []string{r.Repository}
			if r.Tag != "" && r.Tag != "<none>" {
				i.Names[0] += ":" + r.Tag
			}
		}
		var err error
		if i.Containers, err = strconv.Atoi(r.Containers); err != nil {
			return nil, fmt.Errorf("containers of %s: %w", r.ID, err)
		}
		for _, s := range []struct {
			to   *int64
			text string
		}{{&i.Size, r.Size}, {&i.shared, r.SharedSize}, {&i.unique, r.UniqueSize}} {
			if *s.to, err = parseSize(s.text); err != nil {
				return nil, err
			}
		}
		images = mergeImage(images, i)
	}
	return images, nil
}

func parsePodmanImages(out []byte) ([]Image, error) {
	var rows []struct {
		ID          string `json:"Id"`
		Names       []string
		RepoDigests []string
		Labels      map[string]string
		Size        int64
		Created     int64
		Containers  int
	}
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, err
	}
	images := []Image{}
	for _, r := range rows {
		created := time.Unix(r.Created, 0)
		i := Image{ID: trimID(r.ID), Size: r.Size, Created: &created, Containers: r.Containers}
		i.Origin = podmanOrigin(r.RepoDigests, r.Labels)
		for _, n := range r.Names {
			name, _, _ := strings.Cut(n, "@")
			i.Names = append(i.Names, name)
		}
		images = mergeImage(images, i)
	}
	return images, nil
}

// mergeImage adds an image. Some tools print one again for each of its names.
func mergeImage(images []Image, i Image) []Image {
	at := slices.IndexFunc(images, func(o Image) bool { return o.ID == i.ID })
	if at < 0 {
		at = len(images)
		images = append(images, i)
	}
	names := append(slices.Clone(images[at].Names), i.Names...)
	slices.Sort(names)
	images[at].Names = append([]string{}, slices.Compact(names)...)
	images[at].Containers = max(images[at].Containers, i.Containers)
	return images
}

// podmanOrigin works from digests, which Podman makes up for images it builds too.
// A pulled one usually has two: of the image, and of its list of platforms.
func podmanOrigin(digests []string, labels map[string]string) Origin {
	digests = slices.DeleteFunc(slices.Clone(digests), func(d string) bool { return strings.HasPrefix(d, "localhost/") })
	switch {
	case len(digests) == 0:
		return OriginLocal
	case len(digests) == 1 && labels["io.buildah.version"] != "":
		return OriginUnknown
	}
	return OriginRegistry
}

// addDetails fills in what only "image inspect" tells: every tag, and the origin.
func addDetails(images []Image, out []byte) {
	var raw []struct {
		ID          string `json:"Id"`
		RepoTags    []string
		RepoDigests []string
		Identity    *struct{ Pull []struct{ Repository string } }
	}
	if json.Unmarshal(out, &raw) != nil {
		return
	}
	for _, r := range raw {
		for n := range images {
			i := &images[n]
			if i.ID != trimID(r.ID) {
				continue
			}
			if len(r.RepoTags) > 0 {
				i.Names = slices.Sorted(slices.Values(r.RepoTags))
			}
			switch {
			case r.Identity != nil && len(r.Identity.Pull) > 0:
				i.Origin = OriginRegistry
			case r.Identity != nil || len(r.RepoDigests) == 0:
				i.Origin = OriginLocal
			// With containerd's image store even images built here have a digest, which is their ID.
			case !slices.ContainsFunc(r.RepoDigests, func(d string) bool { return strings.HasSuffix(d, "@"+r.ID) }):
				i.Origin = OriginRegistry
			}
		}
	}
}

// parseCreated reads "2026-12-30 16:44:56 +0000 UTC".
func parseCreated(s string) *time.Time {
	f := strings.Fields(s)
	if len(f) < 3 {
		return nil
	}
	t, err := time.Parse("2006-01-02 15:04:05 -0700", strings.Join(f[:3], " "))
	if err != nil {
		return nil
	}
	return &t
}

// ErrMoreUnused means a prune would remove images the user has not seen in the list.
var ErrMoreUnused = errors.New("More images became unused since this list was made. Check the new list, then try again.")

// Pruned is the result of PruneImages.
type Pruned struct {
	Removed int        `json:"removed"`
	Freed   int64      `json:"freed"`
	Usage   ImageUsage `json:"usage"` // what is left
}

// PruneImages removes every image that no container uses, running or not. It leaves
// containers, networks and volumes alone. shown are the IDs the user agreed to.
func (e Engine) PruneImages(ctx context.Context, shown []string) (Pruned, error) {
	before, err := e.ImageUsage(ctx)
	if err != nil {
		return Pruned{}, err
	}
	unused := map[string]bool{}
	for _, i := range before.Images {
		if i.Containers > 0 {
			continue
		}
		if !slices.Contains(shown, i.ID) {
			return Pruned{}, ErrMoreUnused
		}
		unused[i.ID] = true
	}
	if len(unused) == 0 {
		return Pruned{Usage: before}, nil
	}
	out, err := outputUntilDone(ctx, "", nil, e.pruneCommand()...)
	if err != nil {
		return Pruned{}, err
	}
	after, err := e.ImageUsage(ctx)
	if err != nil {
		return Pruned{}, fmt.Errorf("The unused images were removed, but %s could not list what is left: %w", e.cli, err)
	}
	for _, i := range after.Images {
		delete(unused, i.ID)
	}
	freed, ok := parseReclaimed(out)
	if !ok {
		freed = max(before.Total-after.Total, 0)
	}
	return Pruned{Removed: len(unused), Freed: freed, Usage: after}, nil
}

func (e Engine) pruneCommand() []string {
	return []string{e.cli, "image", "prune", "--all", "--force"}
}

// parseReclaimed finds the space Docker says it freed. Podman and nerdctl do not say.
func parseReclaimed(out []byte) (int64, bool) {
	for line := range strings.Lines(string(out)) {
		if size, ok := strings.CutPrefix(line, "Total reclaimed space:"); ok {
			n, err := parseSize(size)
			return n, err == nil
		}
	}
	return 0, false
}

var sizeUnits = map[string]float64{
	"B": 1, "kB": 1e3, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "PB": 1e15,
	"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40, "PiB": 1 << 50,
}

// parseSize reads a size such as "184MB" as bytes. Tools round these to 3 or 4 digits.
func parseSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	i := strings.LastIndexAny(s, "0123456789.") + 1
	n, err := strconv.ParseFloat(s[:i], 64)
	unit, ok := sizeUnits[strings.TrimSpace(s[i:])]
	if err != nil || !ok || n < 0 || n*unit >= 1<<63 {
		return 0, fmt.Errorf("%q is not a size", s)
	}
	return int64(n*unit + .5), nil
}
