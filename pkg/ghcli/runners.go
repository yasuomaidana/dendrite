package ghcli

import (
	"context"
	"errors"
	"strconv"
)

// Runner is one self-hosted runner registered on a repository.
type Runner struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Busy   bool     `json:"busy"`
	Labels []string `json:"-"`
}

// Online reports whether GitHub sees the runner connected.
func (r Runner) Online() bool { return r.Status == "online" }

// HasLabel reports whether the runner carries the label.
func (r Runner) HasLabel(label string) bool {
	for _, l := range r.Labels {
		if l == label {
			return true
		}
	}
	return false
}

type runnersReply struct {
	Runners []struct {
		Runner
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	} `json:"runners"`
}

// Runners lists the self-hosted runners registered on the repository.
func (c *Client) Runners(ctx context.Context) ([]Runner, error) {
	var reply runnersReply
	if err := c.api(ctx, &reply, "GET", "actions/runners?per_page=100"); err != nil {
		return nil, err
	}
	out := make([]Runner, 0, len(reply.Runners))
	for _, raw := range reply.Runners {
		r := raw.Runner
		for _, l := range raw.Labels {
			r.Labels = append(r.Labels, l.Name)
		}
		out = append(out, r)
	}
	return out, nil
}

// DeleteRunner removes a runner registration by id.
func (c *Client) DeleteRunner(ctx context.Context, id int64) error {
	return c.api(ctx, nil, "DELETE", "actions/runners/"+strconv.FormatInt(id, 10))
}

// ErrEmptyToken is returned when GitHub answers a token request without a token.
var ErrEmptyToken = errors.New("ghcli: GitHub returned an empty runner token")

type tokenReply struct {
	Token string `json:"token"`
}

// RegistrationToken mints a one-hour token for `config.sh`. The caller uses it once and
// never stores it.
func (c *Client) RegistrationToken(ctx context.Context) (string, error) {
	return c.token(ctx, "actions/runners/registration-token")
}

// RemoveToken mints a one-hour token for `config.sh remove`.
func (c *Client) RemoveToken(ctx context.Context) (string, error) {
	return c.token(ctx, "actions/runners/remove-token")
}

func (c *Client) token(ctx context.Context, path string) (string, error) {
	var reply tokenReply
	if err := c.api(ctx, &reply, "POST", path); err != nil {
		return "", err
	}
	if reply.Token == "" {
		return "", ErrEmptyToken
	}
	return reply.Token, nil
}
