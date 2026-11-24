package review

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// Section kinds of a split asset diff.
const (
	SectionCode       = "code"
	SectionDefinition = "definition"
)

const sectionContext = 3

var (
	blockOpenRe  = regexp.MustCompile(`(/\*+|"""|''')\s*@bruin\b`)
	blockCloseRe = regexp.MustCompile(`@bruin\s*(\*/|"""|''')`)
	hunkHeaderRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)
)

// lineRange is an inclusive 1-based range of lines; start == 0 means empty.
type lineRange struct{ start, end int }

func (r lineRange) has(n int) bool { return r.start > 0 && n >= r.start && n <= r.end }

// definitionRange returns the lines of the embedded `@bruin ... @bruin`
// definition block: from the line holding the opening comment marker through
// the line holding the closing marker. It is empty when there is no block.
func definitionRange(content string) lineRange {
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		loc := blockOpenRe.FindStringIndex(l)
		if loc == nil {
			continue
		}
		if blockCloseRe.MatchString(l[loc[1]:]) {
			return lineRange{i + 1, i + 1}
		}
		for j := i + 1; j < len(lines); j++ {
			if blockCloseRe.MatchString(lines[j]) {
				return lineRange{i + 1, j + 1}
			}
		}
		return lineRange{} // unterminated block
	}
	return lineRange{}
}

// pEntry is one line of a parsed hunk.
type pEntry struct {
	kind   byte   // ' ', '-' or '+'
	text   string // line content without the kind prefix
	marker string // following "\ No newline at end of file" line, if any
	oldPos int    // old lines consumed before this entry
	newPos int    // new lines consumed before this entry
}

// SplitSections splits the unified diff of a single file into a code part and
// a definition part, given the file content on both sides (empty when the side
// does not exist). It returns nil when neither side has an embedded @bruin
// block or the patch has no hunks. Sections are ordered code, definition and
// only present when they contain at least one added or removed line.
//
// Each section patch keeps the real old and new line numbers of the whole-file
// diff; the other section's changes are left out.
func SplitSections(patch, baseContent, headContent string) []model.DiffSection {
	baseRange, headRange := definitionRange(baseContent), definitionRange(headContent)
	if baseRange.start == 0 && headRange.start == 0 {
		return nil
	}
	header, hunks := parsePatch(patch)
	if len(hunks) == 0 {
		return nil
	}
	isDefinition := func(e pEntry) bool {
		switch e.kind {
		case '-':
			return baseRange.has(e.oldPos + 1)
		case '+':
			return headRange.has(e.newPos + 1)
		}
		return false
	}
	var out []model.DiffSection
	for _, kind := range []string{SectionCode, SectionDefinition} {
		sec := buildSection(kind, header, hunks, func(e pEntry) bool { return isDefinition(e) == (kind == SectionDefinition) })
		if sec.Additions+sec.Deletions > 0 {
			out = append(out, sec)
		}
	}
	return out
}

func parsePatch(patch string) (header []string, hunks [][]pEntry) {
	lines := strings.Split(strings.TrimSuffix(patch, "\n"), "\n")
	i := 0
	for ; i < len(lines) && !strings.HasPrefix(lines[i], "@@ "); i++ {
		header = append(header, lines[i])
	}
	var cur []pEntry
	var oldPos, newPos int
	for ; i < len(lines); i++ {
		l := lines[i]
		if m := hunkHeaderRe.FindStringSubmatch(l); m != nil {
			if cur != nil {
				hunks = append(hunks, cur)
			}
			cur = []pEntry{}
			a, _ := strconv.Atoi(m[1])
			c, _ := strconv.Atoi(m[3])
			oldPos, newPos = a-1, c-1
			if m[2] == "0" {
				oldPos = a
			}
			if m[4] == "0" {
				newPos = c
			}
			continue
		}
		if cur == nil || l == "" {
			continue
		}
		switch l[0] {
		case ' ', '-', '+':
			cur = append(cur, pEntry{kind: l[0], text: l[1:], oldPos: oldPos, newPos: newPos})
			if l[0] != '+' {
				oldPos++
			}
			if l[0] != '-' {
				newPos++
			}
		case '\\':
			if n := len(cur); n > 0 {
				cur[n-1].marker = l
			}
		}
	}
	if cur != nil {
		hunks = append(hunks, cur)
	}
	return header, hunks
}

// buildSection renders the patch with only the changes selected by own. Line
// numbers in the hunk headers are the real ones of the whole-file diff on both
// sides, so a row of a section can be addressed (for example to comment on it)
// without translating it back. Changes of the other section are cut out: a
// hunk is split around them rather than rewritten.
func buildSection(kind string, header []string, hunks [][]pEntry, own func(pEntry) bool) model.DiffSection {
	sec := model.DiffSection{Kind: kind}
	var b strings.Builder
	for _, h := range header {
		b.WriteString(h + "\n")
	}
	for _, hunk := range hunks {
		for _, es := range ownSegments(hunk, own) {
			for _, g := range groupChanges(es) {
				ge := es[g[0]:g[1]]
				oldN, newN := 0, 0
				for _, e := range ge {
					switch e.kind {
					case '+':
						newN++
						sec.Additions++
					case '-':
						oldN++
						sec.Deletions++
					default:
						oldN++
						newN++
					}
				}
				oldStart, newStart := ge[0].oldPos, ge[0].newPos
				if oldN > 0 {
					oldStart++
				}
				if newN > 0 {
					newStart++
				}
				fmt.Fprintf(&b, "@@ -%s +%s @@\n", rangeStr(oldStart, oldN), rangeStr(newStart, newN))
				for _, e := range ge {
					b.WriteString(string(e.kind) + e.text + "\n")
					if e.marker != "" {
						b.WriteString(e.marker + "\n")
					}
				}
			}
		}
	}
	sec.Patch = b.String()
	return sec
}

// ownSegments splits a hunk into the runs of entries that contain no change of
// the other section.
func ownSegments(hunk []pEntry, own func(pEntry) bool) [][]pEntry {
	var segs [][]pEntry
	var cur []pEntry
	for _, e := range hunk {
		if e.kind != ' ' && !own(e) {
			if len(cur) > 0 {
				segs = append(segs, cur)
			}
			cur = nil
			continue
		}
		cur = append(cur, e)
	}
	if len(cur) > 0 {
		segs = append(segs, cur)
	}
	return segs
}

func rangeStr(start, n int) string {
	if n == 1 {
		return strconv.Itoa(start)
	}
	return fmt.Sprintf("%d,%d", start, n)
}

// groupChanges returns [from,to) index ranges of es: each holds a run of
// changed entries plus up to sectionContext context lines on both sides, with
// runs closer than twice that merged.
func groupChanges(es []pEntry) [][2]int {
	var groups [][2]int
	lastChange := -1
	for i, e := range es {
		if e.kind == ' ' {
			continue
		}
		from, to := max(i-sectionContext, 0), min(i+sectionContext+1, len(es))
		if n := len(groups); n > 0 && lastChange >= 0 && i-lastChange-1 <= 2*sectionContext {
			groups[n-1][1] = to
		} else {
			groups = append(groups, [2]int{from, to})
		}
		lastChange = i
	}
	return groups
}
