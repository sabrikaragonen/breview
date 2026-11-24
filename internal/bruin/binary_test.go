package bruin

import (
	"errors"
	"strings"
	"testing"
)

func TestResolveBinary(t *testing.T) {
	look := func(ok ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			for _, o := range ok {
				if o == n {
					return "/abs/" + n, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == EnvPath {
				return v
			}
			return ""
		}
	}
	if p, err := ResolveBinary(env(""), look("bruin")); err != nil || p != "/abs/bruin" {
		t.Errorf("default: %q %v", p, err)
	}
	if p, err := ResolveBinary(env("/opt/b"), look("/opt/b")); err != nil || p != "/abs//opt/b" {
		t.Errorf("override: %q %v", p, err)
	}
	// An override that does not work must not silently fall back to PATH.
	if _, err := ResolveBinary(env("/nope"), look("bruin")); err == nil || !strings.Contains(err.Error(), EnvPath) {
		t.Errorf("bad override: %v", err)
	}
	if _, err := ResolveBinary(env(""), look()); err == nil || !strings.Contains(err.Error(), "install it") || !strings.Contains(err.Error(), EnvPath) {
		t.Errorf("missing: %v", err)
	}
}
