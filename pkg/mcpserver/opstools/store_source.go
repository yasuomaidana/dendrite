package opstools

import (
	"context"
	"fmt"
	"sync"

	. "Dendrite/pkg/mcpserver"
	"Dendrite/pkg/store/segmented"
)

// StoreSource opens the analysis store when it is first needed and keeps it. Callers that arrive during the open share
// its result. An open that fails is not kept: the next use tries again.
type StoreSource struct {
	dir     string
	mu      sync.Mutex // guards current only; it is never held during an open
	current *storeOpen
}

// storeOpen is one open of the store; store and err are set when done is closed.
type storeOpen struct {
	done  chan struct{}
	store *segmented.SegmentedStore
	err   error
}

// NewStoreSource is a source for the store in dir ("" is the user's store). It opens nothing.
func NewStoreSource(dir string) *StoreSource { return &StoreSource{dir: dir} }

// DefaultMCPStore is the store the tools use.
var DefaultMCPStore = NewStoreSource("")

// Store returns the store, opening it if no earlier call did. A caller whose context ends stops waiting for the open,
// which goes on for the others.
func (s *StoreSource) Store(ctx context.Context) (*segmented.SegmentedStore, error) {
	o := s.join()
	select {
	case <-o.done:
		return o.store, o.err
	default: // still opening
	}
	select {
	case <-o.done:
		return o.store, o.err
	case <-ctx.Done():
		return nil, fmt.Errorf("the store is still being opened: %w", ctx.Err())
	}
}

// join returns the current open, starting one when there is none.
func (s *StoreSource) join() *storeOpen {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		s.current = &storeOpen{done: make(chan struct{})}
		go s.open(s.current)
	}
	return s.current
}

// open opens the store for o, and forgets o when that fails.
func (s *StoreSource) open(o *storeOpen) {
	defer close(o.done)
	if o.store, o.err = segmented.NewSegmentedStore(s.dir); o.err != nil {
		s.mu.Lock()
		s.current = nil
		s.mu.Unlock()
	}
}

// GetCheckpoint reads a chunk checkpoint; with UpdateCheckpointState it makes the source a governor.CheckpointStore.
func (s *StoreSource) GetCheckpoint(ctx context.Context, chunkID string) (*segmented.ChunkCheckpoint, error) {
	st, err := s.Store(ctx)
	if err != nil {
		return nil, err
	}
	return st.GetCheckpoint(ctx, chunkID)
}

// UpdateCheckpointState changes the state of a chunk checkpoint.
func (s *StoreSource) UpdateCheckpointState(ctx context.Context, chunkID string, state segmented.ChunkState) (*segmented.ChunkCheckpoint, error) {
	st, err := s.Store(ctx)
	if err != nil {
		return nil, err
	}
	return st.UpdateCheckpointState(ctx, chunkID, state)
}

// withStore is a tool that needs the store: when it cannot be opened, the tool answers with the reason.
func withStore(run func(ctx context.Context, st *segmented.SegmentedStore, args map[string]interface{}) (*CallToolResult, error)) ToolHandler {
	return func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
		st, err := DefaultMCPStore.Store(ctx)
		if err != nil {
			return ErrorResult("[-] Cannot open the analysis store: %v", err), nil
		}
		return run(ctx, st, args)
	}
}
