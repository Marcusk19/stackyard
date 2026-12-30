package server

import (
	"context"
	"net/http"
	"sync"

	"github.com/Marcusk19/stackyard/internal/compose"
)

type imagesView struct {
	Engine string              `json:"engine"`
	Label  string              `json:"label"`
	Usage  *compose.ImageUsage `json:"usage"`
	Error  string              `json:"error"`
}

// listImages measures the images of each CLI, since engines with the same CLI share them.
func (s *Server) listImages(w http.ResponseWriter, r *http.Request) error {
	out := []*imagesView{}
	seen := map[string]bool{}
	var wg sync.WaitGroup
	for _, e := range s.engines {
		if seen[e.CLI()] {
			continue
		}
		seen[e.CLI()] = true
		v := &imagesView{Engine: e.ID, Label: e.Label}
		out = append(out, v)
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, err := e.ImageUsage(r.Context())
			if err != nil {
				v.Error = err.Error()
				return
			}
			v.Usage = &u
		}()
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, out)
	return nil
}

// pruneImages goes on when the browser leaves, so that a stack job never starts
// halfway through.
func (s *Server) pruneImages(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Engine string
		Images []string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	e, ok := s.engine(in.Engine)
	if !ok {
		return bad("%q is not an installed engine", in.Engine)
	}
	var done compose.Pruned
	err := s.jobs.Alone(func(ctx context.Context) (err error) {
		done, err = e.PruneImages(ctx, in.Images)
		return err
	})
	s.feed.publish()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, done)
	return nil
}
