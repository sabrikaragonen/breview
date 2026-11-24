package review

import (
	"reflect"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

func TestSelectPipelines(t *testing.T) {
	baseDefs := []string{"a/pipeline.yml", "b/pipeline.yml", "old/pipeline.yml", "ab/pipeline.yaml"}
	headDefs := []string{"a/pipeline.yml", "b/pipeline.yml", "new/pipeline.yml", "ab/pipeline.yaml"}
	files := []model.FileDiff{
		{Path: "a/assets/x.sql", Status: "modified"},
		{Path: "new/assets/y.sql", OldPath: "old/assets/y.sql", Status: "renamed"},
		{Path: "README.md", Status: "modified"},
	}
	bs, hs, dirs := selectPipelines(baseDefs, headDefs, files)
	if !reflect.DeepEqual(bs, []string{"a/pipeline.yml", "old/pipeline.yml"}) {
		t.Errorf("base = %v", bs)
	}
	if !reflect.DeepEqual(hs, []string{"a/pipeline.yml", "new/pipeline.yml"}) {
		t.Errorf("head = %v", hs)
	}
	if !reflect.DeepEqual(dirs, []string{"a", "new", "old"}) { // "ab" is not a prefix match of "a/..."
		t.Errorf("dirs = %v", dirs)
	}
	if bs, hs, dirs = selectPipelines(baseDefs, headDefs, []model.FileDiff{{Path: "README.md"}}); len(bs)+len(hs)+len(dirs) != 0 {
		t.Errorf("unexpected selection %v %v %v", bs, hs, dirs)
	}
	// A pipeline at the repo root is touched by any change.
	if bs, _, _ = selectPipelines([]string{"pipeline.yml"}, nil, []model.FileDiff{{Path: "x.md"}}); len(bs) != 1 {
		t.Errorf("root pipeline not selected: %v", bs)
	}
}
