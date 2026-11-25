package render

import (
	"path"
	"strings"
)

var includeExts = map[string]bool{".sql": true, ".jinja": true, ".j2": true, ".jinja2": true, ".tpl": true}

// IsSQLAsset reports whether an asset of the given type is rendered from SQL:
// "<platform>.sql" types ("bq.sql", "pg.sql", ...). Sensors ("bq.sensor.query"),
// Python, R, ingestr, seeds and the like are not.
func IsSQLAsset(assetType string) bool {
	t := strings.ToLower(assetType)
	return strings.HasSuffix(t, ".sql") && !strings.Contains(t, "sensor")
}

// AffectsRendering reports whether a changed file that is not an asset file can
// change how the assets of the pipeline in pipelineDir render:
//
//   - the pipeline definition (pipeline.yml / pipeline.yaml in the directory:
//     variables, default connections),
//   - anything under a "macros" directory inside the pipeline,
//   - .bruin.yml and glossary.yml / glossary.yaml in the pipeline directory or
//     any parent of it,
//   - SQL / Jinja files inside the pipeline directory (candidates for
//     {% include %}): .sql, .jinja, .j2, .jinja2, .tpl.
//
// Paths are repo-relative with slashes; pipelineDir is "." for the repo root.
// Files that belong to an asset must be excluded by the caller.
func AffectsRendering(file, pipelineDir string) bool {
	dir, name := path.Split(file)
	dir = strings.TrimSuffix(dir, "/")
	if dir == "" {
		dir = "."
	}
	switch name {
	case ".bruin.yml", ".bruin.yaml", "glossary.yml", "glossary.yaml":
		return isAncestorOrSame(dir, pipelineDir)
	}
	rel, ok := under(file, pipelineDir)
	if !ok {
		return false
	}
	if rel == "pipeline.yml" || rel == "pipeline.yaml" {
		return true
	}
	for _, seg := range strings.Split(path.Dir(rel), "/") {
		if seg == "macros" {
			return true
		}
	}
	return includeExts[strings.ToLower(path.Ext(rel))]
}

func under(file, dir string) (string, bool) {
	if dir == "." || dir == "" {
		return file, true
	}
	if strings.HasPrefix(file, dir+"/") {
		return strings.TrimPrefix(file, dir+"/"), true
	}
	return "", false
}

func isAncestorOrSame(dir, of string) bool {
	return dir == "." || dir == of || strings.HasPrefix(of, dir+"/")
}
