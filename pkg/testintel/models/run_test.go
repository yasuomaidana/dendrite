package models

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestTry(t *testing.T) {
	ladder := []Candidate{
		{Kind: Generate, Model: "local-coder", Rung: RungLocal},
		{Kind: Generate, Model: "gemini-flash", Rung: RungGateway},
		{Kind: Generate, Model: "rule-splitter", Rung: RungDegraded},
	}
	tests := []struct {
		name    string
		cands   []Candidate
		fails   map[string]bool // models whose call fails
		cancel  bool
		want    Result
		value   string
		wantErr []string // substrings of the error
	}{
		{name: "first rung answers", cands: ladder, want: Result{ModelUsed: "local-coder", Rung: RungLocal}, value: "local-coder"},
		{name: "local fails, gateway answers", cands: ladder, fails: map[string]bool{"local-coder": true},
			want: Result{ModelUsed: "gemini-flash", Rung: RungGateway}, value: "gemini-flash"},
		{name: "only degraded answers", cands: ladder, fails: map[string]bool{"local-coder": true, "gemini-flash": true},
			want: Result{ModelUsed: "rule-splitter", Rung: RungDegraded, Degraded: true}, value: "rule-splitter"},
		{name: "every rung fails", cands: ladder, fails: map[string]bool{"local-coder": true, "gemini-flash": true, "rule-splitter": true},
			wantErr: []string{"local local-coder: HTTP 429", "gateway gemini-flash: HTTP 429", "degraded rule-splitter: HTTP 429"}},
		{name: "context ended", cands: ladder, cancel: true, wantErr: []string{context.Canceled.Error()}},
		{name: "empty ladder", wantErr: []string{ErrNoCandidate.Error()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { checkTry(t, tt.cands, tt.fails, tt.cancel, tt.want, tt.value, tt.wantErr) })
	}
}

// checkTry runs Try over cands, failing the calls to the models in fails, and checks its answer.
func checkTry(t *testing.T, cands []Candidate, fails map[string]bool, cancelled bool, want Result, value string, wantErr []string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if cancelled {
		cancel()
	}
	v, res, err := Try(ctx, cands, func(_ context.Context, c Candidate) (string, error) {
		if fails[c.Model] {
			return "", errors.New("HTTP 429 budget exceeded")
		}
		return c.Model, nil
	})
	got := tryAnswer{v, res, err}
	if len(wantErr) == 0 {
		got.requireSuccess(t, value, want)
		return
	}
	got.requireFailure(t, wantErr)
}

// tryAnswer is what one Try call returned.
type tryAnswer struct {
	value string
	res   Result
	err   error
}

func (a tryAnswer) requireSuccess(t *testing.T, value string, want Result) {
	t.Helper()
	if a != (tryAnswer{value: value, res: want}) {
		t.Errorf("Try = %q, %+v, %v; want %q, %+v", a.value, a.res, a.err, value, want)
	}
}

func (a tryAnswer) requireFailure(t *testing.T, wantErr []string) {
	t.Helper()
	if a.err == nil {
		t.Fatalf("Try = %q, %+v; want a failure", a.value, a.res)
	}
	if a.value != "" || a.res != (Result{}) {
		t.Errorf("a failed Try returned %q, %+v", a.value, a.res)
	}
	for _, w := range wantErr {
		if !strings.Contains(a.err.Error(), w) {
			t.Errorf("error %q does not mention %q", a.err, w)
		}
	}
}
