package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ ports.WorkerMutationStore = (*Repositories)(nil)
var _ ports.WorkerMutationRepository = (*Repositories)(nil)

func (r *Repositories) WithWorkerReplay(ctx context.Context, tenant domain.ID, request ports.IdempotencyRequest, now time.Time, mutate func(ports.WorkerMutationRepository) (ports.IdempotencyResponse, error)) (response ports.IdempotencyResponse, err error) {
	pool, ok := r.db.(*pgxpool.Pool)
	if !ok {
		return response, domain.NewError(domain.CodeUnavailable, "worker replay requires a transaction-owning repository")
	}
	tx, err := NewTransactor(pool)
	if err != nil {
		return response, err
	}
	err = tx.WithinTransaction(ctx, pgx.TxOptions{}, func(ctx context.Context, db DBTX) error {
		repositories := &Repositories{db: db}
		repo, err := repositories.ForTenant(tenant)
		if err != nil {
			return err
		}
		acquired, err := repo.AcquireIdempotency(ctx, request, now)
		switch {
		case errors.Is(err, ErrIdempotencyConflict):
			return domain.NewError(domain.CodeConflict, "idempotency_key_reused")
		case errors.Is(err, ErrIdempotencyInFlight):
			return domain.NewError(domain.CodeConflict, "idempotent request is in progress").WithRetryable()
		case err != nil:
			return err
		case acquired.Outcome == ports.IdempotencyReplay:
			response = *acquired.Response
			return nil
		}
		response, err = mutate(repositories)
		if err != nil {
			return err
		}
		return repo.CompleteIdempotency(ctx, acquired, response, now)
	})
	return response, err
}

func (r *Repositories) LockWorkerRun(ctx context.Context, tenant, run domain.ID) error {
	var id string
	err := r.db.QueryRow(ctx, `SELECT id::text FROM runs WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant.String(), run.String()).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NewError(domain.CodeNotFound, "run not found")
	}
	return err
}

func (r *Repositories) WorkerRunAuthority(ctx context.Context, tenant, run domain.ID) (ports.WorkerRunAuthority, error) {
	var out ports.WorkerRunAuthority
	repo, err := r.ForTenant(tenant)
	if err != nil {
		return out, err
	}
	out.RunAccessRecord, err = repo.GetRun(ctx, run)
	if err != nil {
		return out, err
	}
	var leaseID, workerID *string
	var expires *time.Time
	err = r.db.QueryRow(ctx, `SELECT r.lease_id::text,r.fencing_token,r.lease_expires_at,claim.actor_id::text,
rv.policy_bundle_digest,rv.policy_activation_version
FROM runs r JOIN run_version_resolutions rv ON rv.tenant_id=r.tenant_id AND rv.run_id=r.id
LEFT JOIN LATERAL (
    SELECT actor_id,payload FROM run_events
    WHERE tenant_id=r.tenant_id AND run_id=r.id AND event_type='run.claimed'
    ORDER BY sequence DESC LIMIT 1
) claim ON r.lease_id IS NOT NULL AND claim.payload->>'fencing_token'=r.fencing_token::text
WHERE r.tenant_id=$1 AND r.id=$2 AND r.state_version=$3`, tenant.String(), run.String(), out.Run.StateVersion).
		Scan(&leaseID, &out.Lease.FencingToken, &expires, &workerID, &out.AdmissionPolicyDigest, &out.AdmissionPolicyVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, domain.NewError(domain.CodeConflict, "run state changed")
	}
	if err != nil || leaseID == nil {
		return out, err
	}
	if workerID == nil || expires == nil {
		return out, errors.New("run lease is missing ownership evidence")
	}
	out.Lease.RunID, out.Lease.TenantID, out.Lease.ExpiresAt = run, tenant, expires.UTC()
	out.Lease.LeaseID, err = domain.ParseID(*leaseID)
	if err != nil {
		return out, err
	}
	out.Lease.WorkerID, err = domain.ParseID(*workerID)
	return out, err
}

func (r *Repositories) WorkerGrant(ctx context.Context, tenant, run domain.ID) (ports.WorkerGrant, error) {
	var grant ports.WorkerGrant
	err := r.db.QueryRow(ctx, `SELECT e.id::text,e.version,rv.resolution->'resolved_constraints',av.image_digest,
rv.approval_id::text,rv.policy_bundle_digest,rv.policy_activation_version,rv.resolution->>'invocation_decision_id'
FROM run_version_resolutions rv
JOIN agent_versions av ON av.tenant_id=rv.tenant_id AND av.id=rv.agent_version_id
JOIN resource_envelopes e ON e.tenant_id=rv.tenant_id AND e.run_id=rv.run_id
WHERE rv.tenant_id=$1 AND rv.run_id=$2`, tenant.String(), run.String()).Scan(&grant.EnvelopeID, &grant.EnvelopeVersion, &grant.ResolvedConstraints, &grant.ImageDigest, &grant.ApprovalID, &grant.PolicyDigest, &grant.PolicyVersion, &grant.PolicyDecisionID)
	if err != nil {
		return grant, err
	}
	rows, err := r.db.Query(ctx, `SELECT d.name,g.unit,g.granted_value,g.scale
FROM resource_envelope_grants g JOIN resource_dimensions d ON d.tenant_id=g.tenant_id AND d.id=g.dimension_id
WHERE g.tenant_id=$1 AND g.envelope_id=$2 ORDER BY d.name`, tenant.String(), grant.EnvelopeID)
	if err != nil {
		return grant, err
	}
	defer rows.Close()
	grant.Resources = []ports.WorkerEnvelopeResource{}
	for rows.Next() {
		var resource ports.WorkerEnvelopeResource
		var amount int64
		var scale uint8
		if err := rows.Scan(&resource.Name, &resource.Unit, &amount, &scale); err != nil {
			return grant, err
		}
		decimal, err := domain.NewDecimal(amount, scale)
		if err != nil {
			return grant, fmt.Errorf("decode worker grant amount: %w", err)
		}
		resource.Granted = decimal.String()
		grant.Resources = append(grant.Resources, resource)
	}
	return grant, rows.Err()
}
