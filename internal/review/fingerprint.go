package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// fingerprintLen is the number of hex characters kept: 64 bits, plenty to tell
// two states of one item apart.
const fingerprintLen = 16

func hashParts(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		// length-prefix so that ("ab","c") and ("a","bc") differ
		_, _ = h.Write([]byte{byte(len(p) >> 24), byte(len(p) >> 16), byte(len(p) >> 8), byte(len(p))})
		_, _ = h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))[:fingerprintLen]
}

// patchFingerprintInput reduces a unified patch to what a reviewer actually
// reads: the changed lines. It drops everything that moves when the PR is
// rebased or unrelated parts of the repo change without the change itself
// changing: the `index` line (blob ids depend on the whole file and on the
// base), hunk offsets and function-context text after the @@, and unchanged
// context lines. Hunk boundaries and the order of changed lines are kept.
func patchFingerprintInput(patch string) string {
	var b strings.Builder
	inHunk := false
	for _, line := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			inHunk = true
			b.WriteString("@@\n")
		case !inHunk:
			// file header: keep renames, mode changes and the like; paths are hashed separately
			if strings.HasPrefix(line, "index ") || strings.HasPrefix(line, "diff --git ") {
				continue
			}
			b.WriteString(line)
			b.WriteByte('\n')
		case strings.HasPrefix(line, "+"), strings.HasPrefix(line, "-"), strings.HasPrefix(line, "\\"):
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// FileFingerprint hashes one file's change: path, old path, status and the
// normalised patch. A binary file has no patch to read, so the blob ids on its
// `index` line stand in for the content.
func FileFingerprint(f model.FileDiff) string {
	body := patchFingerprintInput(f.Patch)
	if f.Binary {
		body = "binary " + f.BlobIDs
	}
	return hashParts("file", f.Path, f.OldPath, f.Status, body)
}

// withFingerprints returns a copy of files with Fingerprint set.
func withFingerprints(files []model.FileDiff) []model.FileDiff {
	out := make([]model.FileDiff, len(files))
	for i, f := range files {
		f.Fingerprint = FileFingerprint(f)
		out[i] = f
	}
	return out
}

// assignNodeFingerprints sets Fingerprint on every node a reviewer can mark as
// reviewed:
//   - changed assets: status, the fingerprints of their files and the
//     structured metadata changes;
//   - unchanged but impacted assets: the set of changed assets upstream of them
//     (by id), so the item reads as updated when the cause changes shape;
//   - everything else (external, unaffected) has none.
func assignNodeFingerprints(rev *model.Review) {
	up := map[string][]string{}
	for _, e := range rev.Edges {
		up[e.Target] = append(up[e.Target], e.Source)
	}
	changed := map[string]bool{}
	for _, n := range rev.Nodes {
		if !n.External && (n.Status != model.Unchanged || n.RenderedOnly) {
			changed[n.ID] = true
		}
	}
	ancestors := func(id string) []string {
		seen := map[string]bool{id: true}
		queue := []string{id}
		var out []string
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, s := range up[cur] {
				if seen[s] {
					continue
				}
				seen[s] = true
				if changed[s] {
					out = append(out, s)
				}
				queue = append(queue, s)
			}
		}
		sort.Strings(out)
		return out
	}
	for i := range rev.Nodes {
		n := &rev.Nodes[i]
		switch {
		case n.External:
		case n.Status != model.Unchanged:
			parts := []string{"asset", n.ID, string(n.Status)}
			files := append([]model.FileDiff(nil), n.Files...)
			sort.Slice(files, func(a, b int) bool { return files[a].Path < files[b].Path })
			for _, f := range files {
				fp := f.Fingerprint
				if fp == "" {
					fp = FileFingerprint(f)
				}
				parts = append(parts, fp)
			}
			meta, _ := json.Marshal(n.Changes) // map keys are sorted: deterministic
			parts = append(parts, string(meta))
			parts = append(parts, renderedFingerprintParts(n.Rendered)...)
			parts = append(parts, columnFingerprintParts(rev, n)...)
			n.Fingerprint = hashParts(parts...)
		case n.RenderedOnly:
			// no source diff to read: what changed is the rendered query
			n.Fingerprint = hashParts(append(append([]string{"rendered-only", n.ID}, renderedFingerprintParts(n.Rendered)...), columnFingerprintParts(rev, n)...)...)
		case n.Impacted:
			n.Fingerprint = hashParts(append(append([]string{"impacted", n.ID}, ancestors(n.ID)...), columnFingerprintParts(rev, n)...)...)
		}
	}
}

// renderedFingerprintParts is what a reviewer reads in the rendered view: the
// status, the changed lines of the rendered query and final statement, and the
// render errors. Nil when there is no rendered result.
func renderedFingerprintParts(r *model.Rendered) []string {
	if r == nil {
		return nil
	}
	parts := []string{"rendered", r.Status, patchFingerprintInput(r.Patch)}
	if r.Statement != nil {
		parts = append(parts, "statement", patchFingerprintInput(r.Statement.Patch))
	}
	if r.Error != nil {
		parts = append(parts, "error", r.Error.Base, r.Error.Head)
	}
	return parts
}
