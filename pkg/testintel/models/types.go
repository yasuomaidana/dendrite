// Package models resolves which model serves each Test Intelligence capability, as one ordered
// ladder: a local model (free), then the paid models the LiteLLM gateway serves, cheapest first,
// then a degraded mode that needs no model at all. Every stage of the pipeline (DEN-951) goes
// through it, so the feature works on a machine without a local LLM and never fails silently.
package models

import (
	"time"

	"Dendrite/pkg/sidecar"
)

// Capability is a job the pipeline gives a model.
type Capability string

const (
	// Generate turns a test description into typed steps (Stage 1).
	Generate Capability = "generate"
	// Embed turns steps and helpers into vectors for recall (Stage 2A).
	Embed Capability = "embed"
	// Rerank orders the recalled helpers for one step (Stage 2B).
	Rerank Capability = "rerank"
)

// Capabilities lists every capability in pipeline order.
var Capabilities = []Capability{Generate, Embed, Rerank}

// Rung is a step of the ladder.
type Rung string

const (
	// RungLocal is a model on this machine.
	RungLocal Rung = "local"
	// RungGateway is a paid model the LiteLLM gateway serves.
	RungGateway Rung = "gateway"
	// RungDegraded needs no model: rule splitter, BM25 only, no rerank.
	RungDegraded Rung = "degraded"
)

// CostClass says what a candidate costs to call.
type CostClass string

const (
	// CostFree is a local model.
	CostFree CostClass = "free"
	// CostPaid is a budgeted gateway model.
	CostPaid CostClass = "paid"
	// CostNone is the degraded mode, which calls no model.
	CostNone CostClass = "none"
)

// SidecarBinary is the rag-rs sidecar that embeds and reranks locally (fastembed, then candle).
const SidecarBinary = "dendrite-rag"

// Candidate is one way to serve a capability.
type Candidate struct {
	Kind      Capability `json:"kind"`
	Model     string     `json:"model"`
	Engine    string     `json:"engine"`
	CostClass CostClass  `json:"cost_class"`
	Rung      Rung       `json:"rung"`
}

// Options narrow the ladder.
type Options struct {
	// Offline forbids the gateway rung (--offline).
	Offline bool
	// NoLocal skips the local rung (--no-local).
	NoLocal bool
	// Key is the LiteLLM gateway key ("" sends none).
	Key string
	// SharedDir holds the agent jobs' provider cooldowns ("" = $DENDRITE_SHARED_STATE_DIR, else
	// ~/.dendrite/agentjobs).
	SharedDir string
	// Locator finds the rag-rs sidecar (sidecar.DefaultLocator when zero).
	Locator *sidecar.Locator
	// Now is the clock for cooldowns (time.Now when nil).
	Now func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

func (o Options) locate(name string) (string, error) {
	if o.Locator != nil {
		return o.Locator.Locate(name)
	}
	return sidecar.DefaultLocator().Locate(name)
}

// Result records which candidate answered; every pipeline output carries it.
type Result struct {
	ModelUsed string `json:"model_used"`
	Rung      Rung   `json:"rung"`
	Degraded  bool   `json:"degraded"`
}
