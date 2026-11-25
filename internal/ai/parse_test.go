package ai

import (
	"strings"
	"testing"
)

var validIDs = map[string]bool{"n_orders": true, "n_cust": true, "n_rev": true}

func TestParseSummary(t *testing.T) {
	t.Run("valid, unknown ids dropped", func(t *testing.T) {
		s := ParseSummary(goodAnswer, validIDs)
		if s.Raw != "" || s.Overview != "Changes the join key." || s.RiskLevel != "medium" {
			t.Fatalf("%+v", s)
		}
		if len(s.Risks) != 1 || len(s.Risks[0].NodeIDs) != 1 || s.Risks[0].NodeIDs[0] != "n_orders" {
			t.Errorf("risk ids = %+v", s.Risks)
		}
		if len(s.ReviewOrder) != 1 || s.ReviewOrder[0].NodeID != "n_cust" {
			t.Errorf("order = %+v", s.ReviewOrder)
		}
		if len(s.Questions) != 1 || s.Questions[0].NodeID != "n_orders" {
			t.Errorf("questions = %+v", s.Questions)
		}
		if s.PerNode["n_orders"] != "Now a table." {
			t.Errorf("perNode = %v", s.PerNode)
		}
	})
	t.Run("fenced", func(t *testing.T) {
		s := ParseSummary("Here you go:\n```json\n"+goodAnswer+"\n```\nHope it helps", validIDs)
		if s.Raw != "" || s.Overview == "" {
			t.Fatalf("%+v", s)
		}
	})
	t.Run("prose around a bare object", func(t *testing.T) {
		s := ParseSummary("Sure! "+goodAnswer+" Done.", validIDs)
		if s.Raw != "" || s.Overview == "" {
			t.Fatalf("%+v", s)
		}
	})
	t.Run("garbage falls back to raw", func(t *testing.T) {
		s := ParseSummary("I could not summarise this.\n\n- it is big", validIDs)
		if s.Raw == "" || s.Overview != "" || s.Risks == nil || s.Omitted == nil {
			t.Fatalf("%+v", s)
		}
	})
	t.Run("truncated json falls back to raw", func(t *testing.T) {
		s := ParseSummary(goodAnswer[:60], validIDs)
		if s.Raw == "" {
			t.Fatalf("%+v", s)
		}
	})
	t.Run("empty object is not a summary", func(t *testing.T) {
		if s := ParseSummary("{}", validIDs); s.Raw != "{}" {
			t.Fatalf("%+v", s)
		}
	})
	t.Run("bad risk level, string questions, duplicates, caps", func(t *testing.T) {
		var risks []string
		for i := 0; i < 20; i++ {
			risks = append(risks, `{"title":"r","detail":"d"}`)
		}
		in := `{"overview":"o","riskLevel":"CRITICAL","risks":[` + strings.Join(risks, ",") + `],"reviewOrder":[{"nodeId":"n_cust","why":"a"},{"nodeId":"n_cust","why":"dup"}],"questions":["plain string question",{"text":""},{"text":"q","nodeId":"nope"}]}`
		s := ParseSummary(in, validIDs)
		if s.RiskLevel != "" {
			t.Errorf("unknown level must be dropped, got %q", s.RiskLevel)
		}
		if len(s.Risks) != maxRisks || len(s.ReviewOrder) != 1 {
			t.Errorf("risks=%d order=%d", len(s.Risks), len(s.ReviewOrder))
		}
		if len(s.Questions) != 2 || s.Questions[0].Text != "plain string question" || s.Questions[1].NodeID != "" {
			t.Errorf("questions = %+v", s.Questions)
		}
	})
	t.Run("html stays text, long strings clipped", func(t *testing.T) {
		in := `{"overview":"` + strings.Repeat("x", 5000) + `","risks":[]}`
		s := ParseSummary(in, validIDs)
		if n := len([]rune(s.Overview)); n > maxText+1 {
			t.Errorf("overview not clipped: %d", n)
		}
	})
}

func TestPartialText(t *testing.T) {
	for in, want := range map[string]string{
		`{"overview":"Chan`:                        "Chan",
		`{"overview": "Line one\nline \"two\" éé"`: "Line one\nline \"two\" éé",
		"```json\n{\"overview\":\"Hi\",\"risk":     "Hi",
		`{"riskLevel":"low",`:                      "",
		"plain prose answer":                       "plain prose answer",
		`{"overview":"a\`:                          "a",
	} {
		if got := PartialText(in); got != want {
			t.Errorf("PartialText(%q) = %q, want %q", in, got, want)
		}
	}
}
