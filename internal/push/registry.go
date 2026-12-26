package push

import (
	"context"

	"github.com/w4jnl/doma/internal/service"
)

// ServiceRegistry is the Registry over the service.
type ServiceRegistry struct {
	Svc *service.Service
}

func (r ServiceRegistry) PushTargets(ctx context.Context, householdID string, notBefore int64) ([]Target, error) {
	rows, err := r.Svc.PushTargets(ctx, householdID, notBefore)
	if err != nil {
		return nil, err
	}
	out := make([]Target, 0, len(rows))
	for _, t := range rows {
		out = append(out, Target{CredentialID: t.CredentialID, Token: t.Token, PersonID: t.PersonID, LastSeq: t.LastSeq, LastUsedAt: t.LastUsedAt, Sandbox: t.Sandbox,
			MutedLists: t.MutedLists, NotifyClears: t.NotifyClears, SpokenAt: t.SpokenAt, SpokenSeq: t.SpokenSeq})
	}
	return out, nil
}

func (r ServiceRegistry) RecordPush(ctx context.Context, householdID, credentialID string, seq int64) error {
	return r.Svc.RecordPush(ctx, householdID, credentialID, seq)
}

func (r ServiceRegistry) ClearPushToken(ctx context.Context, credentialID string) error {
	return r.Svc.ClearPushToken(ctx, credentialID)
}

func (r ServiceRegistry) Changes(ctx context.Context, householdID string, after, upTo int64) ([]Change, error) {
	rows, err := r.Svc.Changes(ctx, householdID, after, upTo)
	if err != nil {
		return nil, err
	}
	out := make([]Change, 0, len(rows))
	for _, c := range rows {
		out = append(out, Change{PersonID: c.PersonID, Person: c.Person, ListID: c.ListID, List: c.List, ListOwner: c.ListOwner, Item: c.Item, Cleared: c.Cleared})
	}
	return out, nil
}

func (r ServiceRegistry) Unseen(ctx context.Context, householdID, personID string, sinceMs int64) (int, error) {
	return r.Svc.AddedByOthersSince(ctx, householdID, personID, sinceMs)
}

func (r ServiceRegistry) RecordSpoken(ctx context.Context, householdID, credentialID string, seq int64) error {
	return r.Svc.RecordSpoken(ctx, householdID, credentialID, seq)
}

var _ Registry = ServiceRegistry{}
