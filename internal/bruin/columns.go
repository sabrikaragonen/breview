package bruin

// ColumnRef is a column of an upstream table.
type ColumnRef struct {
	Table  string
	Column string
}

// LineageColumn is one column of `parse-pipeline --column-lineage` output.
// bruin lists the declared columns first and then the columns the query
// produces; it copies type and description from upstream columns, so those two
// fields are NOT reliable evidence of what the asset itself declares (compare
// with the plain parse for that).
type LineageColumn struct {
	Name        string
	Type        string // declared or inferred, indistinguishable here
	Description string // may be inherited from an upstream column
	Sources     []ColumnRef
}

// ColumnLineage returns the columns of an asset parsed with --column-lineage.
func (a *Asset) ColumnLineage() []LineageColumn {
	var out []LineageColumn
	for _, c := range rawObjects(a.Raw["columns"]) {
		lc := LineageColumn{Name: rawStr(c["name"]), Type: rawStr(c["type"]), Description: rawStr(c["description"])}
		for _, u := range rawObjects(c["upstreams"]) {
			lc.Sources = append(lc.Sources, ColumnRef{Table: rawStr(u["table"]), Column: rawStr(u["column"])})
		}
		out = append(out, lc)
	}
	return out
}

// UsedColumns returns, per upstream asset name, the upstream columns the query
// references anywhere (select list, filters, joins), as reported with
// --column-lineage. Empty for a plain parse.
func (a *Asset) UsedColumns() map[string][]string {
	out := map[string][]string{}
	for _, u := range rawObjects(a.Raw["upstreams"]) {
		for _, c := range rawObjects(u["columns"]) {
			if n := rawStr(c["name"]); n != "" {
				out[rawStr(u["value"])] = append(out[rawStr(u["value"])], n)
			}
		}
	}
	return out
}

func rawObjects(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func rawStr(v any) string {
	s, _ := v.(string)
	return s
}
