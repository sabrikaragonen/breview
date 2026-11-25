package render

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The patch must be accepted by `git apply` and turn base into head.
func TestUnifiedPatchAppliesWithGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	rng := rand.New(rand.NewSource(7))
	for iter := 0; iter < 40; iter++ {
		var base []string
		for i := 0; i < 5+rng.Intn(40); i++ {
			base = append(base, fmt.Sprintf("line %d", rng.Intn(15)))
		}
		head := append([]string(nil), base...)
		for k := 0; k < 1+rng.Intn(6) && len(head) > 0; k++ {
			i := rng.Intn(len(head))
			switch rng.Intn(3) {
			case 0:
				head[i] = fmt.Sprintf("changed %d", rng.Intn(100))
			case 1:
				head = append(head[:i], head[i+1:]...)
			default:
				head = append(head[:i], append([]string{fmt.Sprintf("new %d", rng.Intn(100))}, head[i:]...)...)
			}
		}
		b, h := strings.Join(base, "\n"), strings.Join(head, "\n")
		p := UnifiedPatch("f.sql", b, h, true, true)
		if p.Text == "" {
			if b != h {
				t.Fatalf("empty patch for different texts")
			}
			continue
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "f.sql"), []byte(b+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "p.patch"), []byte(p.Text), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("git", "apply", "p.patch")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("iter %d: git apply: %v\n%s\n%s", iter, err, out, p.Text)
		}
		got, _ := os.ReadFile(filepath.Join(dir, "f.sql"))
		if string(got) != h+"\n" {
			t.Fatalf("iter %d: applied result differs\n%s", iter, p.Text)
		}
	}
}
