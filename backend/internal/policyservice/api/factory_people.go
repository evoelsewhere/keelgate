package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/bundle"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/grants"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/vocabulary"
)

// The people of a factory.
//
// Access to a factory is an ordinary grant of its scopes, factories:<id>:<right>. What a person is given here is a grant of
// those alone, so it can be changed and taken away without a look at what else they hold. keelgate-agents declares the scopes,
// and what they carry.

// factoryPerson is somebody with access to a factory.
type factoryPerson struct {
	PrincipalID string `json:"principal_id"`
	Role        string `json:"role"`
}

// factoryGroup is a role of the tenant whose members have access.
type factoryGroup struct {
	Name string `json:"name"`
	Role string `json:"role"`
	// Reserved marks a role that comes with the platform.
	Reserved bool `json:"reserved,omitempty"`
}

// factoryPeople says who has which access to a factory.
type factoryPeople struct {
	// People have a grant of this factory alone, which can be changed here.
	People []factoryPerson `json:"people"`
	// Wider are people whose access comes from another grant and is more than that of People, if they are there too.
	Wider  []factoryPerson `json:"wider"`
	Groups []factoryGroup  `json:"groups"`
}

// roleIn is the most that the scopes make somebody in the factory, -1 for nothing.
func roleIn(factoryID string, scopes []string, vocab []*vocabulary.ScopeEntry) int {
	held := bundle.ExpandRequires(scopes, vocab)
	for i, r := range slices.Backward(policy.FactoryRoles) {
		if len(policy.Uncovered(held, r.Scopes(factoryID))) == 0 || len(policy.Uncovered(held, r.Wide)) == 0 {
			return i
		}
	}
	return -1
}

// ofFactoryAlone reports whether the grant is one that is given here.
func ofFactoryAlone(g *grants.Grant, factoryID string) bool {
	return g.Budget == nil && len(g.Scopes) > 0 &&
		!slices.ContainsFunc(g.Scopes, func(sc string) bool { return !strings.HasPrefix(sc, "factories:"+factoryID+":") })
}

// FactoryPeople returns who has access to the factory.
func (s *Service) FactoryPeople(ctx context.Context, tenantID, factoryID string) (*factoryPeople, error) {
	vocab, err := s.vocabRepo.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list vocabulary: %w", err)
	}
	held, _, err := s.grantRepo.List(ctx, tenantID, grants.PrincipalTypeHuman, "", 0, 0)
	if err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	here, all := map[string][]string{}, map[string][]string{}
	for _, g := range held {
		all[g.PrincipalID] = append(all[g.PrincipalID], g.Scopes...)
		if ofFactoryAlone(g, factoryID) {
			here[g.PrincipalID] = append(here[g.PrincipalID], g.Scopes...)
		}
	}
	out := &factoryPeople{People: []factoryPerson{}, Wider: []factoryPerson{}, Groups: []factoryGroup{}}
	for id, scopes := range all {
		given := -1
		if len(here[id]) > 0 {
			if given = roleIn(factoryID, here[id], vocab); given >= 0 {
				out.People = append(out.People, factoryPerson{PrincipalID: id, Role: policy.FactoryRoles[given].Name})
			}
		}
		if most := roleIn(factoryID, scopes, vocab); most > given {
			out.Wider = append(out.Wider, factoryPerson{PrincipalID: id, Role: policy.FactoryRoles[most].Name})
		}
	}
	entries, err := s.ListRoles(ctx, tenantID, 0, 0)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if role := roleIn(factoryID, e.Scopes, vocab); role >= 0 {
			out.Groups = append(out.Groups, factoryGroup{Name: e.Role, Role: policy.FactoryRoles[role].Name, Reserved: e.Reserved})
		}
	}
	byID := func(a, b factoryPerson) int { return cmp.Compare(a.PrincipalID, b.PrincipalID) }
	slices.SortFunc(out.People, byID)
	slices.SortFunc(out.Wider, byID)
	return out, nil
}

// SetFactoryRole gives the person exactly this role in the factory, nil for none. Their other grants stay. It is one
// transaction, so nobody is without access between the old role and the new one.
func (s *Service) SetFactoryRole(ctx context.Context, tenantID, factoryID, principalID string, role *policy.FactoryRole) error {
	held, _, err := s.grantRepo.List(ctx, tenantID, grants.PrincipalTypeHuman, principalID, 0, 0)
	if err != nil {
		return fmt.Errorf("list grants: %w", err)
	}
	if err = s.vocabRepo.WhileScopesStay(ctx, func(ctx context.Context) error {
		if role != nil {
			if giveErr := s.giveFactoryRole(ctx, tenantID, factoryID, principalID, *role); giveErr != nil {
				return giveErr
			}
		}
		for _, g := range held {
			if !ofFactoryAlone(g, factoryID) {
				continue
			}
			if deleteErr := s.grantRepo.Delete(ctx, g.ID, tenantID); deleteErr != nil {
				return fmt.Errorf("delete grant: %w", deleteErr)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	s.rebuild.Kick()
	return nil
}

func (s *Service) giveFactoryRole(ctx context.Context, tenantID, factoryID, principalID string, role policy.FactoryRole) error {
	scopes := role.Scopes(factoryID)
	if err := validateScopes(ctx, s.vocabRepo.Exists, scopes, true); err != nil {
		return err
	}
	if err := s.grantRepo.Create(ctx, &grants.Grant{TenantID: tenantID, PrincipalType: grants.PrincipalTypeHuman, PrincipalID: principalID, Scopes: scopes}); err != nil {
		return fmt.Errorf("create grant: %w", err)
	}
	return nil
}
