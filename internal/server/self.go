package server

import (
	"os"
	"regexp"

	"github.com/Marcusk19/stackyard/internal/compose"
)

var containerMount = regexp.MustCompile(`/containers/(?:overlay-containers/)?([0-9a-f]{64})/`)

// ownContainer returns the ID of the container this server runs in, or "".
// Engines mount files such as /etc/hostname from a folder named after it.
func ownContainer(mountinfo string) string {
	b, err := os.ReadFile(mountinfo)
	if err != nil {
		return ""
	}
	if m := containerMount.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

// inContainer reports whether folders on the host may be invisible to us.
func inContainer() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return false
}

// hostsUs reports whether an action on the project would stop this server
// halfway through its own job.
func (s *Server) hostsUs(m compose.Model, a compose.Action, services []string, list []compose.Container) bool {
	if s.self == "" || a == compose.Pull {
		return false
	}
	for _, c := range list {
		if c.ID != s.self || c.Project != m.Name {
			continue
		}
		if len(services) == 0 {
			return true
		}
		for _, name := range services {
			if name == c.Service {
				return true
			}
		}
	}
	return false
}
