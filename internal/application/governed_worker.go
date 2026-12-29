package application

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/identity"
	"github.com/bdobrica/ThinkPixelAG/internal/policy"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
)

const governedWorkerLease = time.Minute

type GovernedWorker struct {
	Store        ports.WorkerMutationStore
	Policy       policy.Evaluator
	Clock        domain.Clock
	ActivePolicy func() (string, int64, bool)
}

type WorkerMutation struct {
	Caller                                 identity.Principal
	TenantID, WorkerID, RunID, LeaseID     domain.ID
	RequestID, Key, RequestHash, Operation string
	Fence                                  int64
}

func (s GovernedWorker) Mutate(ctx context.Context, c WorkerMutation) (ports.IdempotencyResponse, error) {
	if c.Caller.ID != c.WorkerID.String() || c.Caller.TenantID != c.TenantID.String() || !slices.Contains(c.Caller.Roles, "trusted-workload") {
		return ports.IdempotencyResponse{}, domain.NewError(domain.CodeForbidden, "worker role is required")
	}
	state, err := s.Store.WorkerRunAuthority(ctx, c.TenantID, c.RunID)
	if err != nil {
		return ports.IdempotencyResponse{}, err
	}
	in, err := runWorkloadPolicy(c.Caller, state, c.RequestID, "runs."+c.Operation, s.Clock.Now())
	if err != nil {
		return ports.IdempotencyResponse{}, err
	}
	digest, activation, fresh := s.ActivePolicy()
	if !fresh {
		return ports.IdempotencyResponse{}, domain.NewError(domain.CodeUnavailable, "worker policy is unavailable").WithRetryable()
	}
	in.Resource.Attributes["policy_version"] = policyVersions(state, digest, activation)
	result, err := s.Policy.Decide(ctx, in)
	if err != nil {
		return ports.IdempotencyResponse{}, domain.WrapError(domain.CodeUnavailable, "worker policy is unavailable", err).WithRetryable()
	}
	if !result.Decision.Allow {
		return ports.IdempotencyResponse{}, domain.NewError(domain.CodeForbidden, "worker operation is denied")
	}
	if result.Metadata.PolicyDigest != digest || result.Metadata.PolicyVersion != activation {
		return ports.IdempotencyResponse{}, domain.NewError(domain.CodeConflict, "worker policy changed")
	}
	request := ports.IdempotencyRequest{
		PrincipalID: c.WorkerID, Route: "worker." + c.Operation, Key: c.Key, RequestHash: c.RequestHash,
		Lease: time.Minute, TTL: 24 * time.Hour,
	}
	return s.Store.WithWorkerReplay(ctx, c.TenantID, request, s.Clock.Now(), func(repo ports.WorkerMutationRepository) (ports.IdempotencyResponse, error) {
		return s.mutate(ctx, repo, c, in, result.Metadata)
	})
}

func (s GovernedWorker) mutate(ctx context.Context, repo ports.WorkerMutationRepository, c WorkerMutation, in policy.Input, metadata policy.Metadata) (ports.IdempotencyResponse, error) {
	if err := repo.LockWorkerRun(ctx, c.TenantID, c.RunID); err != nil {
		return ports.IdempotencyResponse{}, err
	}
	state, err := repo.WorkerRunAuthority(ctx, c.TenantID, c.RunID)
	if err != nil {
		return ports.IdempotencyResponse{}, err
	}
	now := s.Clock.Now().UTC()
	revocations, err := repo.AuthoritativeRevocations(ctx, c.TenantID, state.Run.AgentID, now)
	if err != nil {
		return ports.IdempotencyResponse{}, domain.WrapError(domain.CodeUnavailable, "worker revocation authority is unavailable", err).WithRetryable()
	}
	if digest, version, fresh := s.ActivePolicy(); !fresh || digest != metadata.PolicyDigest || version != metadata.PolicyVersion {
		return ports.IdempotencyResponse{}, domain.NewError(domain.CodeConflict, "worker policy changed")
	}
	if policy.AnyRevocationMatches(revocations.Active, in) {
		return ports.IdempotencyResponse{}, domain.NewError(domain.CodeForbidden, "worker operation is revoked")
	}
	run := state.Run
	if run.DeadlineAt == nil || !run.DeadlineAt.After(now) ||
		run.State != domain.RunAdmitted && run.State != domain.RunRunning {
		return ports.IdempotencyResponse{}, domain.NewError(domain.CodeConflict, "run is inactive or its deadline elapsed")
	}
	worker, err := NewRunWorkerService(repo, s.Clock, governedWorkerLease)
	if err != nil {
		return ports.IdempotencyResponse{}, err
	}
	expires := now.Add(governedWorkerLease)
	if run.DeadlineAt.Before(expires) {
		expires = *run.DeadlineAt
	}
	lease := state.Lease
	output := workerMutationResponse{RunID: run.ID.String(), State: run.State, StateVersion: run.StateVersion}
	if c.Operation == "claim" {
		if run.State != domain.RunAdmitted || lease.ActiveAt(now) {
			return ports.IdempotencyResponse{}, domain.NewError(domain.CodeConflict, "run cannot be claimed")
		}
		id, err := domain.NewID()
		if err != nil {
			return ports.IdempotencyResponse{}, err
		}
		lease, err = repo.ClaimTargetRun(ctx, c.TenantID, c.WorkerID, id, run.ID, now, expires)
		if err != nil {
			return ports.IdempotencyResponse{}, err
		}
		grant, err := repo.WorkerGrant(ctx, c.TenantID, run.ID)
		if err != nil {
			return ports.IdempotencyResponse{}, err
		}
		output.Grant, output.AgentID, output.VersionDigest, output.DeadlineAt = &grant, run.AgentID.String(), run.VersionDigest, run.DeadlineAt
	} else {
		if !lease.ActiveAt(now) || lease.LeaseID != c.LeaseID || lease.FencingToken != c.Fence || lease.WorkerID != c.WorkerID {
			return ports.IdempotencyResponse{}, domain.NewError(domain.CodeConflict, "run lease is stale")
		}
		switch c.Operation {
		case "heartbeat":
			lease, err = worker.heartbeatAt(ctx, lease, now, expires)
		case "start", "complete", "fail":
			run, err = worker.Operate(ctx, lease, domain.WorkerRunOperation(strings.ToUpper(c.Operation)))
			output.State, output.StateVersion = run.State, run.StateVersion
		default:
			return ports.IdempotencyResponse{}, domain.NewError(domain.CodeInvalidArgument, "invalid worker operation")
		}
		if err != nil {
			return ports.IdempotencyResponse{}, err
		}
	}
	output.WorkerID = c.WorkerID.String()
	output.LeaseID, output.FencingToken = lease.LeaseID.String(), lease.FencingToken
	if !output.State.Terminal() {
		output.ExpiresAt = &lease.ExpiresAt
	}
	body, err := json.Marshal(output)
	return ports.IdempotencyResponse{Status: http.StatusOK, Headers: json.RawMessage(`{"Content-Type":["application/json"]}`), Body: body}, err
}

type workerMutationResponse struct {
	RunID         string             `json:"run_id"`
	State         domain.RunState    `json:"state"`
	StateVersion  int64              `json:"state_version"`
	WorkerID      string             `json:"worker_id"`
	LeaseID       string             `json:"lease_id"`
	FencingToken  int64              `json:"fencing_token"`
	ExpiresAt     *time.Time         `json:"expires_at,omitempty"`
	AgentID       string             `json:"agent_id,omitempty"`
	VersionDigest string             `json:"version_digest,omitempty"`
	DeadlineAt    *time.Time         `json:"deadline_at,omitempty"`
	Grant         *ports.WorkerGrant `json:"resource_envelope,omitempty"`
}

func runWorkloadPolicy(caller identity.Principal, state ports.WorkerRunAuthority, requestID, action string, now time.Time) (policy.Input, error) {
	id, err := domain.NewID()
	if err != nil {
		return policy.Input{}, err
	}
	run := state.Run
	return policy.Input{
		ContractVersion: policy.ContractVersion, DecisionID: id.String(), RequestTime: now,
		Subject: policy.Subject{PrincipalID: caller.ID, TenantID: caller.TenantID, PrincipalType: "workload", Roles: caller.Roles, Issuer: caller.Issuer, AuthenticationMethods: []string{"mtls"}},
		Action:  action, Resource: policy.Resource{Type: "run", ID: run.ID.String(), TenantID: run.TenantID.String(), Attributes: map[string]any{
			"run_subject": run.RequestedBy.String(),
		}},
		Agent:                &policy.Agent{ID: run.AgentID.String(), VersionDigest: run.VersionDigest, RiskClass: strings.ToLower(string(state.AgentRiskClass)), Owner: state.AgentOwnerID.String(), Approved: true},
		RequestedConstraints: map[string]any{}, AuthorityConstraints: map[string]any{},
		SecurityState: policy.SecurityState{Authoritative: true}, Context: policy.RequestContext{RequestID: requestID},
	}, nil
}

func policyVersions(state ports.WorkerRunAuthority, digest string, version int64) []string {
	return []string{state.AdmissionPolicyDigest, strconv.FormatInt(state.AdmissionPolicyVersion, 10), digest, strconv.FormatInt(version, 10)}
}
