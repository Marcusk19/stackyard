package compose

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/Marcusk19/stackyard/internal/dotenv"
)

var variable = regexp.MustCompile(`\$(?:\$|([A-Za-z_][A-Za-z0-9_]*)|\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-?+])([^{}$]*))?\})`)

// interpolate fills in variables, for tools whose config output leaves them in.
func interpolate(s, dir string) (string, error) {
	var failed error
	out := variable.ReplaceAllStringFunc(s, func(m string) string {
		if m == "$$" {
			return "\x00"
		}
		g := variable.FindStringSubmatch(m)
		name, op, arg := g[1]+g[2], g[3], g[4]
		v, set := os.LookupEnv(name)
		if !set {
			v, set = dotenv.Lookup(dir, name)
		}
		if strings.HasPrefix(op, ":") {
			set = set && v != ""
		}
		switch strings.TrimPrefix(op, ":") {
		case "-":
			if !set {
				return arg
			}
		case "+":
			if set {
				return arg
			}
			return ""
		case "?":
			if !set {
				failed = fmt.Errorf("%s is not set: %s", name, arg)
			}
		}
		return v
	})
	if failed == nil && strings.Contains(out, "$") {
		failed = fmt.Errorf("cannot work out %q", s)
	}
	return strings.ReplaceAll(out, "\x00", "$"), failed
}
