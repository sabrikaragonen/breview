package render

import (
	"fmt"
	"strings"
)

const (
	diffContext = 3
	// maxLCSCells bounds the dynamic-programming table of the line diff. Beyond
	// it (after trimming the common prefix and suffix) the middle is shown as
	// one removal and one addition.
	maxLCSCells = 16_000_000
)

type opKind byte

const (
	opEqual opKind = ' '
	opDel   opKind = '-'
	opAdd   opKind = '+'
)

type op struct {
	kind opKind
	text string
}

// splitLines splits text into lines; the empty text has none and a trailing
// newline does not start another line.
func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// diffLines returns the edit script turning a into b.
func diffLines(a, b []string) []op {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]

	ops := make([]op, 0, len(a)+len(b))
	for _, l := range a[:pre] {
		ops = append(ops, op{opEqual, l})
	}
	ops = append(ops, middleDiff(ma, mb)...)
	for _, l := range a[len(a)-suf:] {
		ops = append(ops, op{opEqual, l})
	}
	return ops
}

func middleDiff(a, b []string) []op {
	if len(a) == 0 || len(b) == 0 || (len(a)+1)*(len(b)+1) > maxLCSCells {
		var ops []op
		for _, l := range a {
			ops = append(ops, op{opDel, l})
		}
		for _, l := range b {
			ops = append(ops, op{opAdd, l})
		}
		return ops
	}
	// lcs[i][j] is the LCS length of a[i:] and b[j:].
	w := len(b) + 1
	lcs := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				lcs[i*w+j] = lcs[(i+1)*w+j+1] + 1
			case lcs[(i+1)*w+j] >= lcs[i*w+j+1]:
				lcs[i*w+j] = lcs[(i+1)*w+j]
			default:
				lcs[i*w+j] = lcs[i*w+j+1]
			}
		}
	}
	var ops []op
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			ops = append(ops, op{opEqual, a[i]})
			i++
			j++
		case lcs[(i+1)*w+j] >= lcs[i*w+j+1]:
			ops = append(ops, op{opDel, a[i]})
			i++
		default:
			ops = append(ops, op{opAdd, b[j]})
			j++
		}
	}
	for ; i < len(a); i++ {
		ops = append(ops, op{opDel, a[i]})
	}
	for ; j < len(b); j++ {
		ops = append(ops, op{opAdd, b[j]})
	}
	return ops
}

// Patch is a unified diff plus its line counts.
type Patch struct {
	Text                 string
	Additions, Deletions int
}

// UnifiedPatch returns the unified diff base to head of two texts for the file
// path, in the format `git diff` prints (so diff2html renders it): a
// "diff --git" header, 3 lines of context, and /dev/null for a side that does
// not exist (hasBase / hasHead false). Identical sides give an empty Patch.
func UnifiedPatch(path, base, head string, hasBase, hasHead bool) Patch {
	a, b := splitLines(base), splitLines(head)
	ops := diffLines(a, b)
	var p Patch
	for _, o := range ops {
		switch o.kind {
		case opAdd:
			p.Additions++
		case opDel:
			p.Deletions++
		}
	}
	if p.Additions == 0 && p.Deletions == 0 {
		return p
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "diff --git a/%s b/%s\n", path, path)
	oldName, newName := "a/"+path, "b/"+path
	switch {
	case !hasBase:
		sb.WriteString("new file mode 100644\n")
		oldName = "/dev/null"
	case !hasHead:
		sb.WriteString("deleted file mode 100644\n")
		newName = "/dev/null"
	}
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", oldName, newName)

	// Hunks: changes whose gap of equal lines is at most 2*diffContext share one.
	n := len(ops)
	i := 0
	for i < n {
		if ops[i].kind == opEqual {
			i++
			continue
		}
		first, last := i, i // last is the final changed op of the hunk
		for j := i + 1; j < n; j++ {
			if ops[j].kind != opEqual {
				last = j
			} else if j-last > 2*diffContext {
				break
			}
		}
		writeHunk(&sb, ops, max(0, first-diffContext), min(n, last+1+diffContext))
		i = last + 1
	}
	p.Text = sb.String()
	return p
}

func writeHunk(sb *strings.Builder, ops []op, start, end int) {
	oldStart, newStart := 1, 1
	for _, o := range ops[:start] {
		if o.kind != opAdd {
			oldStart++
		}
		if o.kind != opDel {
			newStart++
		}
	}
	oldLen, newLen := 0, 0
	for _, o := range ops[start:end] {
		if o.kind != opAdd {
			oldLen++
		}
		if o.kind != opDel {
			newLen++
		}
	}
	// git prints the line before an empty range
	if oldLen == 0 {
		oldStart--
	}
	if newLen == 0 {
		newStart--
	}
	fmt.Fprintf(sb, "@@ -%s +%s @@\n", rng(oldStart, oldLen), rng(newStart, newLen))
	for _, o := range ops[start:end] {
		sb.WriteByte(byte(o.kind))
		sb.WriteString(o.text)
		sb.WriteByte('\n')
	}
}

func rng(start, n int) string {
	if n == 1 {
		return fmt.Sprint(start)
	}
	return fmt.Sprintf("%d,%d", start, n)
}
