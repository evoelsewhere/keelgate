package skills

import (
	"context"
	"errors"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

var errNoCaller = errors.New("no verified caller")

// PolicyAccess checks the caller's connection scope with the policy evaluator.
type PolicyAccess struct {
	eval policy.Evaluator
}

// NewPolicyAccess returns a PolicyAccess on eval.
func NewPolicyAccess(eval policy.Evaluator) *PolicyAccess { return &PolicyAccess{eval: eval} }

// MayUse reports whether the caller holds connection:<name>:contents:read, and
// for a delegated call the delegator too.
func (a *PolicyAccess) MayUse(ctx context.Context, connection string) (bool, error) {
	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return false, errNoCaller
	}
	res, err := a.eval.Check(ctx, policy.CheckInput{
		Claims:       claims,
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "connection",
		PathSegments: []string{connection, "contents"},
		Action:       "read",
	})
	if err != nil {
		return false, err
	}
	return res.Allow, nil
}
