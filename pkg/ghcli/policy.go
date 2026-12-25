package ghcli

import "context"

// Fork pull request approval policies, from the least to the most strict.
const (
	ApprovalFirstTime = "first_time_contributors_new_to_github"
	ApprovalNewOnly   = "first_time_contributors"
	// ApprovalAllExternal makes every outside contributor's workflow wait for a maintainer.
	ApprovalAllExternal = "all_external_contributors"
)

const forkApprovalPath = "actions/permissions/fork-pr-contributor-approval"

type approvalReply struct {
	Policy string `json:"approval_policy"`
}

// ForkApproval returns the repository's fork pull request approval policy.
func (c *Client) ForkApproval(ctx context.Context) (string, error) {
	var reply approvalReply
	if err := c.api(ctx, &reply, "GET", forkApprovalPath); err != nil {
		return "", err
	}
	return reply.Policy, nil
}

// SetForkApproval sets the policy. Self-hosted runners on a public repository need
// ApprovalAllExternal so a fork's workflow never starts on them unreviewed.
func (c *Client) SetForkApproval(ctx context.Context, policy string) error {
	return c.api(ctx, nil, "PUT", forkApprovalPath, "approval_policy="+policy)
}

// EnsureStrictForkApproval raises the policy to ApprovalAllExternal when it is weaker and
// reports whether it changed anything.
func (c *Client) EnsureStrictForkApproval(ctx context.Context) (changed bool, err error) {
	current, err := c.ForkApproval(ctx)
	if err != nil {
		return false, err
	}
	if current == ApprovalAllExternal {
		return false, nil
	}
	return true, c.SetForkApproval(ctx, ApprovalAllExternal)
}
