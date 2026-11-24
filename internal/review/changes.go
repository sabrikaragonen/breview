package review

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

// Top-level asset keys that are handled separately or are noise (ids, absolute paths).
var ignoredAssetKeys = []string{
	"id", "name", "executable_file", "definition_file", "upstreams", "columns", "custom_checks",
}

func diffAssets(b, a bruin.Asset) *model.AssetChanges {
	ch := &model.AssetChanges{
		Fields: diffMaps(without(b.Raw, ignoredAssetKeys...), without(a.Raw, ignoredAssetKeys...)),
		Columns: model.ColumnChanges{
			Added: []model.ColumnInfo{}, Removed: []model.ColumnInfo{}, Modified: []model.ColumnChange{},
		},
		CustomChecks: model.CheckChanges{Added: []string{}, Removed: []string{}, Modified: []string{}},
		Upstreams:    model.UpstreamChanges{Added: []string{}, Removed: []string{}},
	}
	diffColumns(b, a, &ch.Columns)
	diffCustomChecks(b, a, &ch.CustomChecks)
	ch.Upstreams.Added, ch.Upstreams.Removed = setDiff(upstreamNames(b), upstreamNames(a))
	return ch
}

func diffColumns(b, a bruin.Asset, out *model.ColumnChanges) {
	bc, ac := objects(b.Raw["columns"]), objects(a.Raw["columns"])
	bIdx, aIdx := byName(bc), byName(ac)
	for _, c := range ac {
		name := str(c["name"])
		old, ok := bIdx[name]
		if !ok {
			out.Added = append(out.Added, columnInfo(c))
			continue
		}
		fields := diffMaps(without(old, "id", "name", "checks"), without(c, "id", "name", "checks"))
		oc, nc := checkList(old), checkList(c)
		if !reflect.DeepEqual(oc.normalized, nc.normalized) {
			fields = append(fields, model.FieldChange{Field: "checks", Before: oc.labels, After: nc.labels})
		}
		if len(fields) > 0 {
			out.Modified = append(out.Modified, model.ColumnChange{Name: name, Fields: fields})
		}
	}
	for _, c := range bc {
		if _, ok := aIdx[str(c["name"])]; !ok {
			out.Removed = append(out.Removed, columnInfo(c))
		}
	}
}

func diffCustomChecks(b, a bruin.Asset, out *model.CheckChanges) {
	bc, ac := objects(b.Raw["custom_checks"]), objects(a.Raw["custom_checks"])
	bIdx, aIdx := byName(bc), byName(ac)
	for _, c := range ac {
		name := str(c["name"])
		old, ok := bIdx[name]
		switch {
		case !ok:
			out.Added = append(out.Added, name)
		case len(diffMaps(without(old, "id"), without(c, "id"))) > 0:
			out.Modified = append(out.Modified, name)
		}
	}
	for _, c := range bc {
		if _, ok := aIdx[str(c["name"])]; !ok {
			out.Removed = append(out.Removed, str(c["name"]))
		}
	}
}

type checks struct {
	labels     []string
	normalized []map[string]any
}

func checkList(col map[string]any) checks {
	c := checks{labels: []string{}, normalized: []map[string]any{}}
	for _, ck := range objects(col["checks"]) {
		c.labels = append(c.labels, checkLabel(ck))
		c.normalized = append(c.normalized, without(ck, "id"))
	}
	return c
}

func checkLabel(ck map[string]any) string {
	label := str(ck["name"])
	if v := ck["value"]; !isEmpty(v) {
		raw, _ := json.Marshal(v)
		label += "(" + string(raw) + ")"
	}
	if blocking, ok := ck["blocking"].(bool); ok && !blocking {
		label += " [non-blocking]"
	}
	return label
}

func columnInfo(c map[string]any) model.ColumnInfo {
	return model.ColumnInfo{
		Name: str(c["name"]), Type: str(c["type"]), Description: str(c["description"]),
		Checks: checkList(c).labels,
	}
}

func assetInfo(a bruin.Asset) *model.AssetInfo {
	cols := objects(a.Raw["columns"])
	n := len(objects(a.Raw["custom_checks"]))
	for _, c := range cols {
		n += len(objects(c["checks"]))
	}
	var mat []string
	for _, s := range []string{a.Materialization.Type, a.Materialization.Strategy} {
		if s != "" {
			mat = append(mat, s)
		}
	}
	return &model.AssetInfo{
		Description: a.Description, Connection: a.Connection, Owner: a.Owner,
		Materialization: strings.Join(mat, " / "),
		Columns:         len(cols), Checks: n, Upstreams: upstreamNames(a),
	}
}

func upstreamNames(a bruin.Asset) []string {
	out := []string{}
	for _, u := range a.Upstreams {
		out = append(out, u.Value)
	}
	return out
}

// setDiff returns the elements added to and removed from before, preserving order.
func setDiff(before, after []string) (added, removed []string) {
	added, removed = []string{}, []string{}
	in := func(xs []string, x string) bool {
		for _, y := range xs {
			if x == y {
				return true
			}
		}
		return false
	}
	for _, x := range after {
		if !in(before, x) && !in(added, x) {
			added = append(added, x)
		}
	}
	for _, x := range before {
		if !in(after, x) && !in(removed, x) {
			removed = append(removed, x)
		}
	}
	return added, removed
}

// diffMaps compares two JSON objects field by field, flattening nested objects
// into dotted paths ("materialization.strategy"). Nil, "", [] and {} are equal.
func diffMaps(b, a map[string]any) []model.FieldChange {
	bf, af := map[string]any{}, map[string]any{}
	flatten("", b, bf)
	flatten("", a, af)
	keys := map[string]struct{}{}
	for k := range bf {
		keys[k] = struct{}{}
	}
	for k := range af {
		keys[k] = struct{}{}
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	out := []model.FieldChange{}
	for _, k := range sorted {
		bv, av := bf[k], af[k]
		if isEmpty(bv) && isEmpty(av) || reflect.DeepEqual(bv, av) {
			continue
		}
		out = append(out, model.FieldChange{Field: k, Before: bv, After: av})
	}
	return out
}

func flatten(prefix string, v any, out map[string]any) {
	if m, ok := v.(map[string]any); ok && (len(m) > 0 || prefix == "") {
		for k, val := range m {
			key := k
			if prefix != "" {
				key = prefix + "." + k
			}
			flatten(key, val, out)
		}
		return
	}
	out[prefix] = v
}

func isEmpty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

func without(m map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

func objects(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func byName(list []map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(list))
	for _, m := range list {
		if _, dup := out[str(m["name"])]; !dup {
			out[str(m["name"])] = m
		}
	}
	return out
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}
