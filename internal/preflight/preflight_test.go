package preflight

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func env(present map[string]bool, authErr error, bruinPath string) Env {
	return Env{
		LookPath: func(n string) (string, error) {
			if present[n] {
				return "/bin/" + n, nil
			}
			return "", errors.New("not found")
		},
		Getenv: func(k string) string {
			if k == "BREVIEW_BRUIN_PATH" {
				return bruinPath
			}
			return ""
		},
		GHAuth: func(context.Context) error { return authErr },
	}
}

func TestCheck(t *testing.T) {
	all := map[string]bool{"git": true, "gh": true, "bruin": true}
	tests := []struct {
		name   string
		env    Env
		needGH bool
		want   []string // substrings, one per expected problem, in order
	}{
		{"all good", env(all, nil, ""), true, nil},
		{"nothing installed", env(nil, nil, ""), true, []string{"git was not found", "gh (GitHub CLI) was not found", "bruin CLI was not found"}},
		{"gh not logged in", env(all, errors.New("x"), ""), true, []string{"gh auth login"}},
		{"local mode skips gh entirely", env(map[string]bool{"git": true, "bruin": true}, errors.New("x"), ""), false, nil},
		{"local mode still needs git and bruin", env(nil, nil, ""), false, []string{"git was not found", "bruin CLI was not found"}},
		{"bruin override found", env(map[string]bool{"git": true, "gh": true, "/opt/bruin": true}, nil, "/opt/bruin"), true, nil},
		{"bruin override broken", env(all, nil, "/nope"), true, []string{"BREVIEW_BRUIN_PATH"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Check(context.Background(), tc.env, tc.needGH)
			if len(got) != len(tc.want) {
				t.Fatalf("got %q, want %d problems %q", got, len(tc.want), tc.want)
			}
			for i := range got {
				if !strings.Contains(got[i], tc.want[i]) {
					t.Errorf("problem %d = %q, want it to contain %q", i, got[i], tc.want[i])
				}
			}
			if (Error(got) == nil) != (len(got) == 0) {
				t.Error("Error() disagrees with the problem list")
			}
		})
	}
}
