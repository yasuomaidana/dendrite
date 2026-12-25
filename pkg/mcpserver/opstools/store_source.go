package opstools

import (
	"context"
	"sync"

	. "Dendrite/pkg/mcpserver"
	"Dendrite/pkg/store/segmented"
)

// StoreSource opens the analysis store when it is first needed and keeps it. An open that fails is not kept: the next
// use tries again.
type StoreSource struct {
	dir   string
	mu    sync.Mutex
	store *segmented.SegmentedStore
}

// NewStoreSource is a source for the store in dir ("" is the user's store). It opens nothing.
func NewStoreSource(dir string) *StoreSource { return &StoreSource{dir: dir} }

// DefaultMCPStore is the store the tools use.
var DefaultMCPStore = NewStoreSource("")

// Store returns the store, opening it if no earlier call did.
func (s *StoreSource) Store() (*segmented.SegmentedStore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		st, err := segmented.NewSegmentedStore(s.dir)
		if err != nil {
			return nil, err
		}
		s.store = st
	}
	return s.store, nil
}

// GetCheckpoint reads a chunk checkpoint; with UpdateCheckpointState it makes the source a governor.CheckpointStore.
func (s *StoreSource) GetCheckpoint(ctx context.Context, chunkID string) (*segmented.ChunkCheckpoint, error) {
	st, err := s.Store()
	if err != nil {
		return nil, err
	}
	return st.GetCheckpoint(ctx, chunkID)
}

// UpdateCheckpointState changes the state of a chunk checkpoint.
func (s *StoreSource) UpdateCheckpointState(ctx context.Context, chunkID string, state segmented.ChunkState) (*segmented.ChunkCheckpoint, error) {
	st, err := s.Store()
	if err != nil {
		return nil, err
	}
	return st.UpdateCheckpointState(ctx, chunkID, state)
}

// withStore is a tool that needs the store: when it cannot be opened, the tool answers with the reason.
func withStore(run func(ctx context.Context, st *segmented.SegmentedStore, args map[string]interface{}) (*CallToolResult, error)) ToolHandler {
	return func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
		st, err := DefaultMCPStore.Store()
		if err != nil {
			return ErrorResult("[-] Cannot open the analysis store: %v", err), nil
		}
		return run(ctx, st, args)
	}
}
