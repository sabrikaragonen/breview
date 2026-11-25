package ai

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// Caps on what is taken from a model answer, so that a runaway answer cannot
// flood the UI.
const (
	maxRisks     = 8
	maxSteps     = 50
	maxQuestions = 12
	maxText      = 2000
	maxTitle     = 200
	maxRaw       = 30_000
)

type rawSummary struct {
	Overview    string            `json:"overview"`
	RiskLevel   string            `json:"riskLevel"`
	Risks       []rawRisk         `json:"risks"`
	ReviewOrder []rawStep         `json:"reviewOrder"`
	Questions   []json.RawMessage `json:"questions"`
	PerNode     map[string]string `json:"perNode"`
}

type rawRisk struct {
	Title   string   `json:"title"`
	Detail  string   `json:"detail"`
	NodeIDs []string `json:"nodeIds"`
}

type rawStep struct {
	NodeID string `json:"nodeId"`
	Why    string `json:"why"`
}

type rawQuestion struct {
	Text   string `json:"text"`
	NodeID string `json:"nodeId"`
}

var fenceRe = regexp.MustCompile("(?s)```(?:json|JSON)?\\s*\n(.*?)```")

// ParseSummary turns the model's text into a summary. valid is the set of node
// ids of the review: references to any other id are dropped. When no JSON
// object with at least an overview or a risk can be found, the text itself is
// returned in Raw so that it can still be shown.
func ParseSummary(text string, valid map[string]bool) model.AISummary {
	empty := func() model.AISummary {
		return model.AISummary{Risks: []model.AIRisk{}, ReviewOrder: []model.AIStep{}, Questions: []model.AIQuestion{}, Omitted: []string{}}
	}
	raw, ok := extractObject(text)
	if !ok || (strings.TrimSpace(raw.Overview) == "" && len(raw.Risks) == 0) {
		s := empty()
		s.Raw = clipBytes(strings.TrimSpace(text), maxRaw)
		return s
	}
	s := empty()
	s.Overview = clip(strings.TrimSpace(raw.Overview), maxText)
	switch lv := strings.ToLower(strings.TrimSpace(raw.RiskLevel)); lv {
	case "low", "medium", "high":
		s.RiskLevel = lv
	}
	known := func(ids []string) []string {
		out := []string{}
		seen := map[string]bool{}
		for _, id := range ids {
			if valid[id] && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return out
	}
	for _, r := range raw.Risks {
		if len(s.Risks) >= maxRisks {
			break
		}
		title, detail := clip(strings.TrimSpace(r.Title), maxTitle), clip(strings.TrimSpace(r.Detail), maxText)
		if title == "" && detail == "" {
			continue
		}
		if title == "" {
			title = clip(detail, 80)
		}
		s.Risks = append(s.Risks, model.AIRisk{Title: title, Detail: detail, NodeIDs: known(r.NodeIDs)})
	}
	seenStep := map[string]bool{}
	for _, st := range raw.ReviewOrder {
		if len(s.ReviewOrder) >= maxSteps {
			break
		}
		if !valid[st.NodeID] || seenStep[st.NodeID] {
			continue
		}
		seenStep[st.NodeID] = true
		s.ReviewOrder = append(s.ReviewOrder, model.AIStep{NodeID: st.NodeID, Why: clip(strings.TrimSpace(st.Why), 500)})
	}
	for _, q := range raw.Questions {
		if len(s.Questions) >= maxQuestions {
			break
		}
		var rq rawQuestion
		if err := json.Unmarshal(q, &rq); err != nil {
			var str string // tolerate a bare string
			if json.Unmarshal(q, &str) != nil {
				continue
			}
			rq.Text = str
		}
		text := clip(strings.TrimSpace(rq.Text), maxText)
		if text == "" {
			continue
		}
		id := rq.NodeID
		if !valid[id] {
			id = ""
		}
		s.Questions = append(s.Questions, model.AIQuestion{Text: text, NodeID: id})
	}
	for id, v := range raw.PerNode {
		if valid[id] && strings.TrimSpace(v) != "" {
			if s.PerNode == nil {
				s.PerNode = map[string]string{}
			}
			s.PerNode[id] = clip(strings.TrimSpace(v), 600)
		}
	}
	return s
}

// extractObject finds the JSON object in a model answer: the whole text, a
// fenced block, or the first balanced {...} that decodes as a summary.
func extractObject(text string) (rawSummary, bool) {
	text = strings.TrimSpace(text)
	var candidates []string
	candidates = append(candidates, text)
	for _, m := range fenceRe.FindAllStringSubmatch(text, -1) {
		candidates = append(candidates, strings.TrimSpace(m[1]))
	}
	for _, c := range candidates {
		if r, ok := decode(c); ok {
			return r, true
		}
	}
	// scan for a balanced object starting at any '{'
	for i := 0; i < len(text); i++ {
		if text[i] != '{' {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader([]byte(text[i:])))
		var r rawSummary
		if err := dec.Decode(&r); err == nil && (r.Overview != "" || len(r.Risks) > 0) {
			return r, true
		}
	}
	return rawSummary{}, false
}

func decode(s string) (rawSummary, bool) {
	if !strings.HasPrefix(s, "{") {
		return rawSummary{}, false
	}
	var r rawSummary
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		return rawSummary{}, false
	}
	return r, true
}
