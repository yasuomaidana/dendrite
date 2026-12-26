package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"Dendrite/pkg/inference"
)

// DefaultLocalModel is the gateway alias the sidecar answers with when none is chosen.
const DefaultLocalModel = "local-coder"

// LocalChoice is the local model an answer uses and the engine serving it.
type LocalChoice struct {
	Model  string               `json:"model"`
	Engine inference.EngineType `json:"engine"`
}

// GatewayModel is one entry of LiteLLM's /v1/model/info.
type GatewayModel struct {
	ModelName     string `json:"model_name"`
	LiteLLMParams struct {
		Model   string `json:"model"`
		APIBase string `json:"api_base"`
	} `json:"litellm_params"`
	ModelInfo struct {
		Mode               string   `json:"mode"`
		InputCostPerToken  *float64 `json:"input_cost_per_token"`
		OutputCostPerToken *float64 `json:"output_cost_per_token"`
	} `json:"model_info"`
}

// gatewayURL is the LiteLLM gateway the sidecar calls (LITELLM_PROXY_URL, else localhost:4000).
func gatewayURL() string {
	base := os.Getenv("LITELLM_PROXY_URL")
	if base == "" {
		base = "http://localhost:4000"
	}
	return strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")
}

// PreferLocalModel picks the gateway's local chat model on the most preferred reachable
// engine (inference.EnginePreference). Among equals it keeps the
// sidecar's default alias, then coder models. ok is false when the gateway cannot be asked
// or serves no such model; the sidecar's default applies then.
func PreferLocalModel(ctx context.Context, key string) (LocalChoice, bool) {
	cacheKey := gatewayURL() + "\x00" + key
	localChoiceMu.Lock()
	if c, ok := localChoices[cacheKey]; ok && time.Since(c.at) < localChoiceTTL {
		localChoiceMu.Unlock()
		return c.choice, c.ok
	}
	localChoiceMu.Unlock()

	choice, ok := preferLocalModel(ctx, key)
	localChoiceMu.Lock()
	localChoices[cacheKey] = cachedChoice{choice: choice, ok: ok, at: time.Now()}
	localChoiceMu.Unlock()
	return choice, ok
}

// localChoiceTTL is how long a gateway answer is reused. Each lookup asks the gateway for its model
// list and probes engines over TCP (up to 3 s); a process that asks several questions, such as an MCP
// server, should not repeat that for every one.
const localChoiceTTL = time.Minute

type cachedChoice struct {
	choice LocalChoice
	ok     bool
	at     time.Time
}

var (
	localChoiceMu sync.Mutex
	localChoices  = map[string]cachedChoice{}
)

func preferLocalModel(ctx context.Context, key string) (LocalChoice, bool) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	models, err := GatewayModels(ctx, key)
	if err != nil {
		return LocalChoice{}, false
	}
	return pickLocal(models, reachable)
}

// GatewayModels lists what the LiteLLM gateway serves (/v1/model/info), with each model's mode and
// cost; key is the gateway key ("" sends none). The caller bounds the wait through ctx.
func GatewayModels(ctx context.Context, key string) ([]GatewayModel, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gatewayURL()+"/v1/model/info", nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gateway model info: HTTP %d", resp.StatusCode)
	}
	var info struct {
		Data []GatewayModel `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, fmt.Errorf("gateway model info: %w", err)
	}
	return info.Data, nil
}

// localCandidate is a free local chat model and the engine address that must answer for it.
type localCandidate struct {
	LocalChoice
	addr string
}

// pickLocal ranks the zero-cost chat models served by GPU-accelerated engines that up
// reports reachable.
func pickLocal(models []GatewayModel, up func(addr string) bool) (LocalChoice, bool) {
	cands := localCandidates(models)
	sort.SliceStable(cands, func(i, j int) bool { return lessLocal(cands[i], cands[j]) })
	checked := map[string]bool{}
	for _, c := range cands {
		ok, seen := checked[c.addr]
		if !seen {
			ok = c.addr == "" || up(c.addr)
			checked[c.addr] = ok
		}
		if ok {
			return c.LocalChoice, true
		}
	}
	return LocalChoice{}, false
}

// localCandidates keeps the free chat models that a known local engine serves.
func localCandidates(models []GatewayModel) []localCandidate {
	var cands []localCandidate
	for _, m := range models {
		if !freeChat(m) {
			continue
		}
		if engine, ok := localEngine(m); ok {
			cands = append(cands, localCandidate{LocalChoice{m.ModelName, engine}, inference.HostAddress(m.LiteLLMParams.APIBase)})
		}
	}
	return cands
}

// freeChat reports whether m is a zero-cost chat model (embedding models excluded).
func freeChat(m GatewayModel) bool {
	cost := m.ModelInfo.InputCostPerToken
	if cost == nil || *cost != 0 || (m.ModelInfo.Mode != "" && m.ModelInfo.Mode != "chat") {
		return false
	}
	return !strings.Contains(strings.ToLower(m.ModelName+m.LiteLLMParams.Model), "embed")
}

// FreeLocal reports whether m is a zero-cost chat model on a known local engine, so asking it costs nothing.
func (m GatewayModel) FreeLocal() bool {
	_, local := localEngine(m)
	return local && freeChat(m)
}

// localEngine names the local engine serving m: from its api_base, else Ollama for ollama/ models.
func localEngine(m GatewayModel) (inference.EngineType, bool) {
	if engine, ok := inference.EngineAt(m.LiteLLMParams.APIBase); ok {
		return engine, true
	}
	if strings.HasPrefix(m.LiteLLMParams.Model, "ollama") {
		return inference.EngineOllama, true
	}
	return "", false
}

// lessLocal orders by engine preference, then the sidecar's default alias, coder models and the
// rest, then by name.
func lessLocal(a, b localCandidate) bool {
	if ea, eb := inference.EnginePreference(a.Engine), inference.EnginePreference(b.Engine); ea != eb {
		return ea < eb
	}
	if ta, tb := modelTier(a.Model), modelTier(b.Model); ta != tb {
		return ta < tb
	}
	return a.Model < b.Model
}

// modelTier ranks the default alias first, then coder models.
func modelTier(model string) int {
	switch {
	case model == DefaultLocalModel:
		return 0
	case strings.Contains(model, "coder"):
		return 1
	}
	return 2
}

// reachable reports whether a TCP connection to addr opens quickly.
func reachable(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// String names the choice for the terminal.
func (c LocalChoice) String() string {
	return fmt.Sprintf("%s (%s, GPU)", c.Model, c.Engine)
}
