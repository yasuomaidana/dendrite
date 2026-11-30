package models

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"Dendrite/pkg/inference"
)

// TierTestIntel is the local chat model tier of Stage 1: DENDRITE_LOCAL_CHAT_MODEL_TESTINTEL
// overrides it, otherwise inference.ChatModel falls back to the ask model.
const TierTestIntel inference.Tier = "testintel"

// copilotBucket is the agent jobs' quota bucket that gateway Copilot models share.
const copilotBucket = "copilot"

// sharedDir is where the agent jobs keep their machine-wide provider cooldowns
// ($DENDRITE_SHARED_STATE_DIR, else ~/.dendrite/agentjobs).
func (o Options) sharedDir() string {
	if o.SharedDir != "" {
		return o.SharedDir
	}
	if dir := os.Getenv("DENDRITE_SHARED_STATE_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".dendrite", "agentjobs")
}

// bucketCoolingDown reports whether the agent jobs marked bucket as out of quota until after now
// (their _providers.json). A missing or unreadable file means nothing is cooling down.
func bucketCoolingDown(dir, bucket string, now time.Time) bool {
	data, err := os.ReadFile(filepath.Join(dir, "_providers.json"))
	if err != nil {
		return false
	}
	var until map[string]time.Time
	if json.Unmarshal(data, &until) != nil {
		return false
	}
	return until[bucket].After(now)
}
