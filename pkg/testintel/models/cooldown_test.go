package models

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBucketCoolingDown(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	file := `{"copilot":"2026-11-30T13:00:00Z","local":"2026-11-30T11:00:00Z"}`
	tests := []struct {
		name, content, bucket string
		want                  bool
	}{
		{"cooling down", file, "copilot", true},
		{"cooldown over", file, "local", false},
		{"unknown bucket", file, "llamacpp", false},
		{"no file", "", "copilot", false},
		{"unreadable", "{", "copilot", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.content != "" {
				if err := os.WriteFile(filepath.Join(dir, "_providers.json"), []byte(tt.content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := bucketCoolingDown(dir, tt.bucket, now); got != tt.want {
				t.Errorf("bucketCoolingDown(%q) = %v, want %v", tt.bucket, got, tt.want)
			}
		})
	}
}

func TestSharedDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	tests := []struct {
		name, option, env, want string
	}{
		{"option wins", "/opt/shared", "/env/shared", "/opt/shared"},
		{"environment", "", "/env/shared", "/env/shared"},
		{"home default", "", "", filepath.Join(home, ".dendrite", "agentjobs")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DENDRITE_SHARED_STATE_DIR", tt.env)
			if got := (Options{SharedDir: tt.option}).sharedDir(); got != tt.want {
				t.Errorf("sharedDir() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSharedDirWithoutHome(t *testing.T) {
	t.Setenv("DENDRITE_SHARED_STATE_DIR", "")
	t.Setenv("HOME", "")
	if got := (Options{}).sharedDir(); got != "" {
		t.Errorf("sharedDir() without a home = %q, want empty", got)
	}
}
