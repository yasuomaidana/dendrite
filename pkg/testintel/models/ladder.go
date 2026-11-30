package models

import (
	"context"
	"sort"
	"strings"
	"time"

	"Dendrite/pkg/inference"
	"Dendrite/pkg/rag"
)

// probeBudget bounds how long Resolve waits for the gateway's model list.
const probeBudget = 3 * time.Second

// gatewayMode is the LiteLLM mode a gateway model needs to serve a capability: reranking uses a
// chat model as a listwise judge.
var gatewayMode = map[Capability]string{Generate: "chat", Embed: "embedding", Rerank: "chat"}

// degradedModel names what the degraded rung does instead of calling a model.
var degradedModel = map[Capability]string{Generate: "rule-splitter", Embed: "bm25-only", Rerank: "no-rerank"}

// Resolve lists the candidates for capability c in the order they are tried: local, gateway
// (cheapest first, skipping providers cooling down), then degraded, which is always present.
func Resolve(ctx context.Context, c Capability, opts Options) []Candidate {
	var served []rag.GatewayModel
	if !opts.Offline || !opts.NoLocal {
		probe, cancel := context.WithTimeout(ctx, probeBudget)
		served, _ = rag.GatewayModels(probe, opts.Key)
		cancel()
	}
	var out []Candidate
	if !opts.NoLocal {
		out = append(out, local(ctx, c, opts, served)...)
	}
	if !opts.Offline {
		out = append(out, gateway(c, opts, served)...)
	}
	return append(out, Candidate{Kind: c, Model: degradedModel[c], Engine: "builtin", CostClass: CostNone, Rung: RungDegraded})
}

// local is the local rung: the gateway's preferred local chat model for Generate (the
// testintel tier's model when the gateway serves it), the rag-rs sidecar for Embed and Rerank.
func local(ctx context.Context, c Capability, opts Options, served []rag.GatewayModel) []Candidate {
	if c != Generate {
		if _, err := opts.locate(SidecarBinary); err != nil {
			return nil
		}
		return []Candidate{{Kind: c, Model: "auto", Engine: SidecarBinary, CostClass: CostFree, Rung: RungLocal}}
	}
	choice, ok := rag.PreferLocalModel(ctx, opts.Key)
	if !ok {
		return nil
	}
	model := choice.Model
	if alias := servedAs(served, inference.ChatModel(TierTestIntel)); alias != "" {
		model = alias
	}
	return []Candidate{{Kind: c, Model: model, Engine: string(choice.Engine), CostClass: CostFree, Rung: RungLocal}}
}

// servedAs returns the gateway alias of the free model named want ("qwen3:4b" or its alias).
func servedAs(served []rag.GatewayModel, want string) string {
	for _, m := range served {
		if cost(m) == 0 && (m.ModelName == want || strings.HasSuffix(m.LiteLLMParams.Model, "/"+want)) {
			return m.ModelName
		}
	}
	return ""
}

// gateway is the paid rung: models with a positive price in the capability's mode, cheapest first.
func gateway(c Capability, opts Options, served []rag.GatewayModel) []Candidate {
	var paid []rag.GatewayModel
	for _, m := range served {
		mode := m.ModelInfo.Mode
		if mode == "" {
			mode = "chat"
		}
		if cost(m) > 0 && mode == gatewayMode[c] && !coolingDown(m, opts) {
			paid = append(paid, m)
		}
	}
	sort.SliceStable(paid, func(i, j int) bool {
		if cost(paid[i]) != cost(paid[j]) {
			return cost(paid[i]) < cost(paid[j])
		}
		return paid[i].ModelName < paid[j].ModelName
	})
	out := make([]Candidate, 0, len(paid))
	for _, m := range paid {
		out = append(out, Candidate{Kind: c, Model: m.ModelName, Engine: "litellm", CostClass: CostPaid, Rung: RungGateway})
	}
	return out
}

// cost is a model's input price per token; an unpriced model counts as free.
func cost(m rag.GatewayModel) float64 {
	if m.ModelInfo.InputCostPerToken == nil {
		return 0
	}
	return *m.ModelInfo.InputCostPerToken
}

// coolingDown reports whether the model's quota bucket is cooling down in the agent jobs'
// shared cooldowns. Only Copilot shares a bucket with the agent jobs.
func coolingDown(m rag.GatewayModel, opts Options) bool {
	if !strings.Contains(strings.ToLower(m.ModelName+" "+m.LiteLLMParams.Model), copilotBucket) {
		return false
	}
	return bucketCoolingDown(opts.sharedDir(), copilotBucket, opts.now())
}
