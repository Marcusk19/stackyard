package server

import (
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
