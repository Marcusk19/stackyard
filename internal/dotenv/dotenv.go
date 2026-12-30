// Package dotenv reads single values from a stack's .env file.
package dotenv

import (
	"os"
	"path/filepath"
	"strings"
)

// Lookup returns the value of key in dir/.env.
func Lookup(dir, key string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		return "", false
	}
	return Value(string(b), key)
}

// Value returns the value of key in the text of a .env file.
func Value(text, key string) (string, bool) {
	value, found := "", false
	for line := range strings.Lines(text) {
		line = strings.TrimPrefix(strings.TrimSpace(line), "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) > 1 && (v[0] == '"' || v[0] == '\'') {
			if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
				v = v[1 : end+1]
			}
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		value, found = v, true // the last one wins
	}
	return value, found
}
