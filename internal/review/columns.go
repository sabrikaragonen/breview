package review

import (
	"sort"
	"strings"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

// columnPair ties an asset pair of a pipeline pair to its graph node.
type columnPair struct {
	nodeID string
	pair   pair
	ap     assetPair
}

// colRec is one column of one side of an asset.
type colRec struct {
	name     string
	typ      string
	desc     string
	pk       bool
	checks   []string
	declared bool
	produced bool
	inferred string
	sources  []bruin.ColumnRef
}

// colSide is the column picture of one side (base or head) of an asset.
type colSide struct {
	cols []*colRec
	idx  map[string]*colRec // by lower-cased name
	// used: upstream asset (lower-cased) -> lower-cased columns referenced anywhere in the query.
	used map[string]map[string]bool
	// known: the asset is a SQL asset for which lineage returned something.
	known bool
}

func lower(s string) string { return strings.ToLower(s) }

func isSQLType(t string) bool { return strings.HasSuffix(t, ".sql") }

// buildSide merges the declared columns of the plain parse with the lineage
// parse (lc, may be nil). bruin copies type/description from upstream columns
// into its lineage output, so those fields are taken from the plain parse for
// declared columns and only the inferred type of produced columns is kept.
func buildSide(plain, lc *bruin.Asset) *colSide {
	s := &colSide{idx: map[string]*colRec{}, used: map[string]map[string]bool{}}
	if plain == nil {
		return s
	}
	add := func(r *colRec) {
		if r.name == "" || s.idx[lower(r.name)] != nil {
			return
		}
		s.idx[lower(r.name)] = r
		s.cols = append(s.cols, r)
	}
	for _, c := range objects(plain.Raw["columns"]) {
		pk, _ := c["primary_key"].(bool)
		add(&colRec{
			name: str(c["name"]), typ: str(c["type"]), desc: str(c["description"]), pk: pk,
			checks: checkList(c).labels, declared: true,
		})
	}
	if lc == nil {
		return s
	}
	for _, c := range lc.ColumnLineage() {
		r := s.idx[lower(c.Name)]
		if r == nil {
			r = &colRec{name: c.Name, inferred: c.Type, checks: []string{}, produced: true}
			add(r)
		}
		r.sources = c.Sources
		if len(c.Sources) > 0 {
			r.produced = true
		}
	}
	for up, cols := range lc.UsedColumns() {
		m := map[string]bool{}
		for _, c := range cols {
			m[lower(c)] = true
		}
		s.used[lower(up)] = m
	}
	if isSQLType(plain.Type) {
		for _, r := range s.cols {
			if len(r.sources) > 0 || (r.produced && !r.declared) {
				s.known = true
			}
		}
	}
	return s
}

// onlyDeclared drops the columns that are known only from lineage.
func (s *colSide) onlyDeclared() *colSide {
	out := &colSide{idx: map[string]*colRec{}, used: s.used, known: false}
	for _, r := range s.cols {
		if r.declared {
			out.cols = append(out.cols, r)
			out.idx[lower(r.name)] = r
		}
	}
	return out
}

func sourceKey(r bruin.ColumnRef) string { return lower(r.Table) + "." + lower(r.Column) }

func sourceKeys(r *colRec) []string {
	out := make([]string, 0, len(r.sources))
	for _, s := range r.sources {
		out = append(out, sourceKey(s))
	}
	sort.Strings(out)
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// diffColumnSides compares the two sides and returns the column views, head columns
// first (in their order), then removed ones. base or head nil means the asset
// was added or removed.
func diffColumnSides(base, head *colSide) []model.ColumnView {
	if base != nil && head != nil && base.known != head.known {
		// Lineage exists on one side only: lineage-only columns are not
		// comparable, so compare what both sides declare.
		base, head = base.onlyDeclared(), head.onlyDeclared()
	}
	var out []model.ColumnView
	if head != nil {
		for _, r := range head.cols {
			var old *colRec
			if base != nil {
				old = base.idx[lower(r.name)]
			}
			v := view(r, head.known)
			switch {
			case base == nil || old == nil:
				v.Status = "added"
			default:
				v.Changes = colChanges(old, r, base.known && head.known)
				v.Status = "unchanged"
				if len(v.Changes) > 0 {
					v.Status = "modified"
				}
			}
			out = append(out, v)
		}
	}
	if base != nil {
		for _, r := range base.cols {
			if head != nil && head.idx[lower(r.name)] != nil {
				continue
			}
			v := view(r, base.known)
			v.Status = "removed"
			out = append(out, v)
		}
	}
	return out
}

func view(r *colRec, known bool) model.ColumnView {
	v := model.ColumnView{
		Name: r.name, Type: r.typ, Description: r.desc, PrimaryKey: r.pk,
		Checks: append([]string{}, r.checks...), Declared: r.declared,
	}
	if r.produced {
		t := true
		v.Produced = &t
	}
	if r.typ == "" {
		v.InferredType = r.inferred
	}
	for _, s := range r.sources {
		v.Sources = append(v.Sources, model.ColumnSource{Asset: s.Table, Column: s.Column})
	}
	if known {
		pt := len(r.sources) == 1 && strings.EqualFold(r.sources[0].Column, r.name)
		v.Passthrough = &pt
	}
	return v
}

func colChanges(old, cur *colRec, compareSources bool) []model.ColumnFieldChange {
	var ch []model.ColumnFieldChange
	if !strings.EqualFold(old.typ, cur.typ) {
		ch = append(ch, model.ColumnFieldChange{Field: "type", Before: old.typ, After: cur.typ})
	}
	if old.desc != cur.desc {
		ch = append(ch, model.ColumnFieldChange{Field: "description", Before: old.desc, After: cur.desc})
	}
	if old.pk != cur.pk {
		ch = append(ch, model.ColumnFieldChange{Field: "primaryKey", Before: old.pk, After: cur.pk})
	}
	if !sameStrings(sortedCopy(old.checks), sortedCopy(cur.checks)) {
		ch = append(ch, model.ColumnFieldChange{Field: "checks", Before: old.checks, After: cur.checks})
	}
	if old.declared != cur.declared {
		ch = append(ch, model.ColumnFieldChange{Field: "declared", Before: old.declared, After: cur.declared})
	}
	if compareSources {
		if bk, ck := sourceKeys(old), sourceKeys(cur); !sameStrings(bk, ck) {
			ch = append(ch, model.ColumnFieldChange{
				Field: "sources", Before: strings.Join(bk, ", "), After: strings.Join(ck, ", "),
			})
		}
	}
	return ch
}

func sortedCopy(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}

// renamePair is a probable rename of a removed column to an added one.
type renamePair struct{ from, to string }

// detectRenames pairs removed with added columns that carry identical,
// non-empty sources (the same upstream expression inputs) and compatible
// types, or, without lineage, an identical non-empty description and type.
// Only unambiguous 1:1 matches are paired.
func detectRenames(views []model.ColumnView) []renamePair {
	var removed, added []int
	for i, v := range views {
		switch v.Status {
		case "removed":
			removed = append(removed, i)
		case "added":
			added = append(added, i)
		}
	}
	srcKey := func(v model.ColumnView) string {
		keys := make([]string, 0, len(v.Sources))
		for _, s := range v.Sources {
			keys = append(keys, lower(s.Asset)+"."+lower(s.Column))
		}
		sort.Strings(keys)
		return strings.Join(keys, ",")
	}
	typesOK := func(a, b model.ColumnView) bool {
		return a.Type == "" || b.Type == "" || strings.EqualFold(a.Type, b.Type)
	}
	key := func(v model.ColumnView) string {
		if k := srcKey(v); k != "" {
			return "src:" + k
		}
		if v.Description != "" && v.Type != "" {
			return "doc:" + lower(v.Type) + "|" + v.Description
		}
		return ""
	}
	groupR, groupA := map[string][]int{}, map[string][]int{}
	for _, i := range removed {
		if k := key(views[i]); k != "" {
			groupR[k] = append(groupR[k], i)
		}
	}
	for _, i := range added {
		if k := key(views[i]); k != "" {
			groupA[k] = append(groupA[k], i)
		}
	}
	var out []renamePair
	for k, rs := range groupR {
		as := groupA[k]
		if len(rs) != 1 || len(as) != 1 || !typesOK(views[rs[0]], views[as[0]]) {
			continue
		}
		views[rs[0]].RenamedTo = views[as[0]].Name
		views[as[0]].RenamedFrom = views[rs[0]].Name
		out = append(out, renamePair{from: views[rs[0]].Name, to: views[as[0]].Name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].from < out[j].from })
	return out
}
