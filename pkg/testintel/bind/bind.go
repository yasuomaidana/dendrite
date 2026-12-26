// Package bind is Stage 2 of Test Intelligence (DEN-951): it binds each typed step to a test helper the project
// already has (REUSE) or proposes a new one (CREATE_NEW), through the dendrite-rag sidecar's `test_rag.bind`
// (DRAG-134). Ranking lives in Rust; this package composes the request, applies the threshold of the rung that
// answered, caches answers and writes the suggestion for a new helper.
package bind

import (
	"context"
	"strconv"
	"strings"

	"Dendrite/pkg/rag"
	"Dendrite/pkg/testintel/decompose"
	"Dendrite/pkg/testintel/models"
)

// Decisions, as the sidecar spells them.
const (
	Reuse     = "REUSE"
	CreateNew = "CREATE_NEW"
)

// Candidate is a helper a step might reuse.
type Candidate struct {
	Symbol     string  `json:"symbol"`
	Kind       string  `json:"kind"`
	Signature  string  `json:"signature"`
	ImportPath string  `json:"import_path"`
	File       string  `json:"file"`
	LineStart  int     `json:"line_start"`
	Namespace  string  `json:"namespace"`
	Score      float64 `json:"score"`
}

// Binding is the answer for one step.
type Binding struct {
	StepID         string      `json:"step_id"`
	Step           string      `json:"step"`
	NormalizedHash string      `json:"normalized_hash"`
	Candidates     []Candidate `json:"candidates"`
	Decision       string      `json:"decision"`
	Confidence     float64     `json:"confidence"`
	MatchedBy      string      `json:"matched_by"`
	// Suggestion is the helper to write when Decision is CREATE_NEW.
	Suggestion *Suggestion `json:"suggestion,omitempty"`
}

// Report is the binding of every step and how it was computed.
type Report struct {
	Bindings     []Binding   `json:"bindings"`
	EmbedderUsed string      `json:"embedder_used"`
	RerankerUsed string      `json:"reranker_used"`
	Rung         models.Rung `json:"rung"`
	Degraded     bool        `json:"degraded"`
	// Reason says why the answer is degraded, when it is.
	Reason string `json:"reason,omitempty"`
	// Cached counts the steps answered from the cache.
	Cached int `json:"cached"`
}

// Thresholds is the REUSE cutoff for each rung; DEN-957 calibrates them into thresholds.json.
type Thresholds map[models.Rung]float64

// DefaultThresholds are strict until calibrated: a wrong reuse costs more than a new helper, and a degraded
// answer (no vectors or no reranker) has to be surer still.
var DefaultThresholds = Thresholds{models.RungLocal: 0.8, models.RungGateway: 0.8, models.RungDegraded: 0.9}

// Options configure a binding run.
type Options struct {
	// Root is the project whose test namespaces are searched.
	Root string
	// Lang, when set, tells the suggester which language a new helper is written in.
	Lang string
	// TopK is how many candidates to recall per step (25 when 0).
	TopK int
	// Thresholds override DefaultThresholds.
	Thresholds Thresholds
	// Retriever talks to the sidecar (rag.NewRetriever() when nil).
	Retriever *rag.Retriever
	// Cache, when set, answers steps it has seen since the last index.
	Cache *Cache
}

// StepText is how a typed step is sent for binding: keyword, action and target, then what it checks. A check that
// only repeats the action and the target is left out: the rule splitter writes every check that way, and said twice
// its words would count twice in the search.
func StepText(s decompose.Step) string {
	said, check := squeeze(s.Action+" "+s.Target.Name), squeeze(s.ExpectedAssertion)
	if check != "" && sameWords(said, check+" "+check) {
		said = check // a check of one word is the splitter's action and its target
	}
	if sameWords(said, check) {
		check = ""
	}
	return squeeze(s.Keyword + " " + said + " " + check)
}

// sameWords compares without case. The rule splitter lowers the action, and a few letters lower to one that does
// not fold back (İ to i), so the lowered texts are compared as well.
func sameWords(a, b string) bool {
	return strings.EqualFold(a, b) || strings.ToLower(a) == strings.ToLower(b)
}

// squeeze makes every run of white space one space.
func squeeze(text string) string { return strings.Join(strings.Fields(text), " ") }

// sidecarReport is the `test_rag.bind` answer.
type sidecarReport struct {
	Results      []Binding `json:"results"`
	EmbedderUsed string    `json:"embedder_used"`
	RerankerUsed string    `json:"reranker_used"`
	Degraded     bool      `json:"degraded"`
}

// Bind binds steps to helpers. Without a sidecar every step is CREATE_NEW and the report says why, so a caller
// never mistakes "no binding service" for "no helper exists".
func Bind(ctx context.Context, steps []decompose.Step, opts Options) Report {
	opts = opts.withDefaults()
	report := Report{Rung: models.RungLocal}
	texts := make([]string, len(steps))
	var todo []map[string]string
	for i, s := range steps {
		texts[i] = StepText(s)
		if _, ok := opts.Cache.Get(opts.Root, texts[i]); !ok {
			todo = append(todo, map[string]string{"id": stepID(i), "text": texts[i]})
		}
	}
	fresh := map[string]Binding{}
	if len(todo) > 0 {
		answer, err := opts.call(ctx, todo)
		if err != nil {
			return unavailable(steps, texts, opts, err)
		}
		report.EmbedderUsed, report.RerankerUsed, report.Degraded = answer.EmbedderUsed, answer.RerankerUsed, answer.Degraded
		for _, b := range answer.Results {
			fresh[b.StepID] = b
		}
	}
	if report.Degraded {
		report.Rung, report.Reason = models.RungDegraded, "the sidecar ranked without vectors or without a reranker"
	}
	for i, s := range steps {
		b, cached := opts.Cache.Get(opts.Root, texts[i])
		if !cached {
			b = fresh[stepID(i)]
			b = decide(b, opts.Thresholds[report.Rung])
			opts.Cache.Put(opts.Root, texts[i], b)
		} else {
			report.Cached++
		}
		b.StepID, b.Step = stepID(i), texts[i]
		b.Suggestion = suggestFor(b, s, opts.Lang)
		report.Bindings = append(report.Bindings, b)
	}
	return report
}

func (o Options) withDefaults() Options {
	if o.TopK <= 0 {
		o.TopK = 25
	}
	merged := Thresholds{}
	for r, v := range DefaultThresholds {
		merged[r] = v
	}
	for r, v := range o.Thresholds {
		merged[r] = v
	}
	o.Thresholds = merged
	if o.Retriever == nil {
		o.Retriever = rag.NewRetriever()
	}
	return o
}

func (o Options) call(ctx context.Context, steps []map[string]string) (sidecarReport, error) {
	var out sidecarReport
	params := map[string]interface{}{"steps": steps, "top_k": o.TopK, "thresholds": map[string]float64{"reuse": o.Thresholds[models.RungLocal]}}
	err := o.Retriever.TestRAG(ctx, o.Root, "test_rag.bind", params, &out)
	return out, err
}

// decide applies the rung's threshold; the sidecar decided with the local one.
func decide(b Binding, threshold float64) Binding {
	b.Decision = CreateNew
	if len(b.Candidates) > 0 && b.Confidence >= threshold {
		b.Decision = Reuse
	}
	return b
}

// unavailable is the answer without a sidecar: every step CREATE_NEW, degraded, with the reason.
func unavailable(steps []decompose.Step, texts []string, opts Options, err error) Report {
	r := Report{Rung: models.RungDegraded, Degraded: true, EmbedderUsed: "none", RerankerUsed: "none",
		Reason: "no binding: " + err.Error()}
	for i, s := range steps {
		b := Binding{StepID: stepID(i), Step: texts[i], Decision: CreateNew, MatchedBy: "none"}
		b.Suggestion = suggestFor(b, s, opts.Lang)
		r.Bindings = append(r.Bindings, b)
	}
	return r
}

func stepID(i int) string {
	return "s" + strconv.Itoa(i+1)
}
