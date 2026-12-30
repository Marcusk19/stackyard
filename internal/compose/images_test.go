package compose

import (
	"slices"
	"testing"
	"time"
)

func TestParseSize(t *testing.T) {
	for s, want := range map[string]int64{
		"0B": 0, "184MB": 184e6, "88.14kB": 88140, "8.028GB": 8028e6, "1.2TB": 12e11, " 13.74 MB ": 13740000, "1.5KiB": 1536, "2GiB": 2 << 30,
	} {
		if got, err := parseSize(s); err != nil || got != want {
			t.Errorf("%q: got %d, %v, want %d", s, got, err, want)
		}
	}
	for _, s := range []string{"", "N/A", "MB", "12", "-1MB", "1.2.3MB", "3 apples", "1e9PB", "99999999PB"} {
		if got, err := parseSize(s); err == nil {
			t.Errorf("%q was read as %d", s, got)
		}
	}
}

func TestParseImageTotal(t *testing.T) {
	docker := `{"Active":"3","Reclaimable":"24.1MB (7%)","Size":"338MB","TotalCount":"6","Type":"Images"}
{"Active":"2","Reclaimable":"0B (0%)","Size":"8.192kB","TotalCount":"3","Type":"Containers"}`
	if total, freeable, err := parseImageTotal([]byte(docker)); total != 338e6 || freeable != nil || err != nil {
		t.Errorf("docker: got %d %v %v", total, freeable, err)
	}
	podman := `{"Type":"Images","Total":78,"Active":2,"RawSize":8028109751,"RawReclaimable":6994134358,"TotalCount":78,"Size":"8.028GB","Reclaimable":"6.994GB (87%)"}`
	if total, freeable, err := parseImageTotal([]byte(podman)); total != 8028109751 || freeable == nil || *freeable != 6994134358 || err != nil {
		t.Errorf("podman: got %d %v %v", total, freeable, err)
	}
	for _, s := range []string{"", "Usage: tool system", `{"Type":"Containers","Size":"1MB"}`, `{"Type":"Images","Size":"N/A"}`} {
		if _, _, err := parseImageTotal([]byte(s)); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}

// Taken from Docker 29. Three unused images share the 13.74MB of alpine.
const dockerImages = `[
{"Containers":"0","CreatedAt":"2026-12-30 16:45:08 +0000 UTC","ID":"sha256:4a95","Repository":"<none>","SharedSize":"13.74MB","Size":"19.7MB","Tag":"<none>","UniqueSize":"6.004MB"},
{"Containers":"0","CreatedAt":"2026-12-30 16:44:56 +0000 UTC","ID":"sha256:6de9","Repository":"backup-job","SharedSize":"13.74MB","Size":"31.7MB","Tag":"latest","UniqueSize":"18.01MB"},
{"Containers":"1","CreatedAt":"2026-12-16 02:16:45 +0000 UTC","ID":"sha256:6cdd","Repository":"memcached","SharedSize":"0B","Size":"21.5MB","Tag":"1.6-alpine","UniqueSize":"21.46MB"},
{"Containers":"1","CreatedAt":"2026-12-08 18:21:30 +0000 UTC","ID":"sha256:7c00","Repository":"redis","SharedSize":"0B","Size":"184MB","Tag":"8-alpine","UniqueSize":"183.9MB"},
{"Containers":"0","CreatedAt":"2026-11-05 18:01:05 +0000 UTC","ID":"sha256:4934","Repository":"alpine","SharedSize":"13.74MB","Size":"13.8MB","Tag":"3.22","UniqueSize":"88.14kB"},
{"Containers":"1","CreatedAt":"2026-04-15 21:19:04 +0000 UTC","ID":"sha256:5616","Repository":"nginx","SharedSize":"0B","Size":"94.8MB","Tag":"1.29-alpine","UniqueSize":"94.82MB"}]`

func TestDockerImageUsage(t *testing.T) {
	images, err := parseUsedImages([]byte(dockerImages))
	if err != nil {
		t.Fatal(err)
	}
	addDetails(images, []byte(`[{"Id":"sha256:6de9","RepoTags":["backup-job:v2","backup-job:latest"]},{"Id":"sha256:4a95","RepoTags":[]}]`))
	u := newImageUsage(images, 338e6, 0)
	// 24.1MB would leave out the layer only the unused images share.
	if want := int64(338e6 - 94.82e6 - 183.9e6 - 21.46e6); u.Total != 338e6 || u.Unused != want {
		t.Errorf("got %d unused of %d, want %d", u.Unused, u.Total, want)
	}
	if got := u.Images[0]; got.Names[0] != "redis:8-alpine" || got.Containers != 1 || !got.Created.Equal(time.Date(2026, 12, 8, 18, 21, 30, 0, time.UTC)) {
		t.Errorf("largest: got %+v", got)
	}
	if got := u.Images[2].Names; !slices.Equal(got, []string{"backup-job:latest", "backup-job:v2"}) {
		t.Errorf("tags: got %q", got)
	}
	if got := u.Images[4]; got.Names == nil || len(got.Names) != 0 || got.Size != 19.7e6 {
		t.Errorf("untagged: got %+v", got)
	}
}

func TestNerdctlImages(t *testing.T) {
	images, err := parseUsedImages([]byte(`[
{"Repository":"app","Tag":"1","ID":"sha256:aa","CreatedSince":"7 weeks ago","Size":"2MB","SharedSize":"2MB","UniqueSize":"0B","Containers":"0"},
{"Repository":"app","Tag":"2","ID":"sha256:aa","CreatedSince":"7 weeks ago","Size":"2MB","SharedSize":"2MB","UniqueSize":"0B","Containers":"1"},
{"Repository":"import","Tag":"<none>","ID":"sha256:bb","CreatedSince":"7 weeks ago","Size":"1MB","SharedSize":"0B","UniqueSize":"1MB","Containers":"0"}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 || !slices.Equal(images[0].Names, []string{"app:1", "app:2"}) || images[0].Containers != 1 || images[0].Created != nil || images[1].Names[0] != "import" {
		t.Errorf("got %+v", images)
	}
	if images, err := parseUsedImages([]byte("null\n")); err != nil || images == nil || len(images) != 0 {
		t.Errorf("no images: got %v %v", images, err)
	}
	if _, err := parseUsedImages([]byte(`[{"ID":"x","Size":"N/A","SharedSize":"N/A","UniqueSize":"N/A","Containers":"0"}]`)); err == nil {
		t.Error("a size the tool did not work out was accepted")
	}
}

func TestPodmanImageUsage(t *testing.T) {
	// Podman prints an image once per name. Its reclaimable size counts a layer
	// that the image in use needs too.
	images, err := parsePodmanImages([]byte(`[
{"Id":"bb25","Names":["localhost/held:latest"],"Size":103657,"Containers":1,"Created":1798645599},
{"Id":"a838","Names":["docker.io/library/base@sha256:dffe"],"Size":3003626,"Containers":0,"Created":1798645599},
{"Id":"b4c1","Names":["localhost/app:2","localhost/app:1"],"Size":5108757,"Containers":0,"Created":1798645599},
{"Id":"b4c1","Names":["localhost/app:2","localhost/app:1"],"Size":5108757,"Containers":0,"Created":1798645599},
{"Id":"9673","Names":null,"Size":3106289,"Containers":0,"Dangling":true,"Created":1798645599}]`))
	if err != nil {
		t.Fatal(err)
	}
	u := newImageUsage(images, 5324475, 5324475-5322706)
	if len(u.Images) != 4 || u.Unused != 5324475-103657 {
		t.Errorf("got %d images, %d unused", len(u.Images), u.Unused)
	}
	if got := u.Images[0].Names; !slices.Equal(got, []string{"localhost/app:1", "localhost/app:2"}) {
		t.Errorf("got %q", got)
	}
	if got := u.Images[2].Names; !slices.Equal(got, []string{"docker.io/library/base"}) {
		t.Errorf("got %q", got)
	}
}

func TestUnusedIsNeverMoreThanTheUnusedImages(t *testing.T) {
	for name, tc := range map[string]struct {
		images      []Image
		total, want int64
	}{
		"nothing":     {nil, 0, 0},
		"all in use":  {[]Image{{Size: 10, unique: 9, shared: 1, Containers: 1}}, 12, 0},
		"none in use": {[]Image{{Size: 10, unique: 4, shared: 6}, {Size: 8, unique: 2, shared: 6}}, 12, 12},
		// Rounded totals can come out below the sum of the parts.
		"rounding": {[]Image{{Size: 100, unique: 100, Containers: 1}, {Size: 5, unique: 5}}, 103, 5},
	} {
		if got := newImageUsage(tc.images, tc.total, 0).Unused; got != tc.want {
			t.Errorf("%s: got %d, want %d", name, got, tc.want)
		}
	}
}

func TestOriginFromDocker(t *testing.T) {
	images := []Image{}
	for _, id := range []string{"pulled", "built", "loaded", "old-pulled", "old-built", "missing"} {
		images = append(images, Image{ID: id, Origin: OriginUnknown})
	}
	addDetails(images, []byte(`[
{"Id":"sha256:pulled","RepoDigests":["alpine@sha256:pulled"],"Identity":{"Pull":[{"Repository":"docker.io/library/alpine"}]}},
{"Id":"sha256:built","RepoDigests":["backup-job@sha256:built"],"Identity":{"Build":[{"Ref":"x"}]}},
{"Id":"sha256:loaded","RepoDigests":["busybox@sha256:loaded"]},
{"Id":"sha256:old-pulled","RepoDigests":["alpine@sha256:other"]},
{"Id":"sha256:old-built","RepoDigests":[]}]`))
	want := []Origin{OriginRegistry, OriginLocal, OriginUnknown, OriginRegistry, OriginLocal, OriginUnknown}
	for n, i := range images {
		if i.Origin != want[n] {
			t.Errorf("%s: got %s, want %s", i.ID, i.Origin, want[n])
		}
	}
}

func TestOriginFromPodman(t *testing.T) {
	built := map[string]string{"io.buildah.version": "1.46.0"}
	for _, tc := range []struct {
		digests []string
		labels  map[string]string
		want    Origin
	}{
		{nil, built, OriginLocal},
		{[]string{"localhost/app@sha256:1"}, built, OriginLocal},
		{[]string{"ghcr.io/me/app@sha256:1"}, built, OriginUnknown},
		{[]string{"docker.io/library/alpine@sha256:1"}, nil, OriginRegistry},
		{[]string{"docker.io/curlimages/curl@sha256:1", "docker.io/curlimages/curl@sha256:2"}, built, OriginRegistry},
	} {
		if got := podmanOrigin(tc.digests, tc.labels); got != tc.want {
			t.Errorf("%q: got %s, want %s", tc.digests, got, tc.want)
		}
	}
}

func TestPruneOnlyRemovesImages(t *testing.T) {
	for _, cli := range []string{"docker", "podman", "nerdctl"} {
		if got := (Engine{cli: cli}).pruneCommand(); !slices.Equal(got, []string{cli, "image", "prune", "--all", "--force"}) {
			t.Errorf("got %q", got)
		}
	}
}

func TestParseReclaimed(t *testing.T) {
	if n, ok := parseReclaimed([]byte("Deleted Images:\nuntagged: alpine:3.22\ndeleted: sha256:aa\n\nTotal reclaimed space: 57.1MB\n")); n != 57.1e6 || !ok {
		t.Errorf("docker: got %d %v", n, ok)
	}
	for _, s := range []string{"", "1d86076b16b6\na838ec173aa4\n", "Total reclaimed space: lots\n"} {
		if n, ok := parseReclaimed([]byte(s)); ok {
			t.Errorf("%q: got %d", s, n)
		}
	}
}
