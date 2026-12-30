package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/identity"
	"github.com/bdobrica/ThinkPixelAG/internal/policy"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
)

type ToolAuthorizationStore interface {
	ports.WorkerAuthorityReader
	RevocationSnapshot(context.Context, domain.ID, time.Time) (ports.RevocationSnapshot, error)
	RecordToolAuthorization(context.Context, ports.ToolAuthorizationEvidence) error
}

type ToolAuthorization struct {
	Store           ToolAuthorizationStore
	Policy          policy.Evaluator
	Clock           domain.Clock
	Profile         string
	ActivePolicy    func() (string, int64, bool)
	ReadDecisionTTL time.Duration
	ApprovalWaitTTL time.Duration
}

type ToolAuthorizationRequest struct {
	Caller                                                         identity.Principal
	RequestID, ContextDigest                                       string
	TenantID, RunID                                                domain.ID
	Subject, Actor, AgentID, AgentVersion, WorkloadID              string
	ToolID, ToolVersion, Risk, SideEffect, ApprovalMode, RetryMode string
	ArgumentProfile, ArgumentDigest, ResourceDigest                string
	Resources, Actions                                             []string
	Operation, ConnectorType, PolicyProfile, PolicyVersion         string
	Deadline                                                       time.Duration
	ApprovalID                                                     string
	ReviewSummary                                                  json.RawMessage
}

type ToolAuthorizationDecision struct {
	ID, PolicyID, PolicyVersion, Reason, Checkpoint string
	IssuedAt, ExpiresAt                             time.Time
	Epoch                                           int64
	Allow                                           bool
	ApprovalID                                      string
	ApprovalStatus                                  string
	ApprovalExpiresAt                               *time.Time
}

func (s ToolAuthorization) Authorize(ctx context.Context, c ToolAuthorizationRequest) (ToolAuthorizationDecision, error) {
	if !slices.Contains(c.Caller.Roles, "trusted-tool-authorizer") || c.Caller.TenantID != c.TenantID.String() {
		return ToolAuthorizationDecision{}, domain.NewError(domain.CodeForbidden, "tool authorization is outside workload authority")
	}
	state, err := s.Store.WorkerRunAuthority(ctx, c.TenantID, c.RunID)
	if err != nil {
		return ToolAuthorizationDecision{}, err
	}
	digest, version, ok := s.ActivePolicy()
	if !ok {
		return ToolAuthorizationDecision{}, domain.NewError(domain.CodeUnavailable, "tool policy is unavailable").WithRetryable()
	}
	activeVersionStr := strconv.FormatInt(version, 10)
	if c.PolicyProfile != s.Profile || (c.PolicyVersion != activeVersionStr && c.PolicyVersion != "current") {
		return ToolAuthorizationDecision{}, domain.NewError(domain.CodeConflict, "tool policy profile or version is stale")
	}
	now := s.Clock.Now().UTC()
	in, err := runWorkloadPolicy(c.Caller, state, c.RequestID, "tools.authorize", now)
	if err != nil {
		return ToolAuthorizationDecision{}, err
	}
	in.Resource.Attributes["policy_version"] = policyVersions(state, digest, version)
	in.Resource.Attributes["tool_id"] = c.ToolID
	in.Resource.Attributes["tool_version"] = c.ToolVersion
	in.Resource.Attributes["resource_projection"] = c.Resources
	in.Resource.Attributes["actions"] = c.Actions
	in.Resource.Attributes["operation"] = c.Operation
	in.Resource.Attributes["connector_type"] = c.ConnectorType
	in.Resource.Attributes["run_workload"] = c.WorkloadID
	in.Resource.Attributes["run_actor"] = c.Actor
	in.Resource.Attributes["risk"] = c.Risk
	in.Resource.Attributes["side_effect"] = c.SideEffect
	in.Resource.Attributes["approval_mode"] = c.ApprovalMode
	in.Resource.Attributes["retry_mode"] = c.RetryMode
	in.Resource.Attributes["argument_profile"] = c.ArgumentProfile
	in.Resource.Attributes["argument_digest"] = c.ArgumentDigest
	in.Resource.Attributes["resource_digest"] = c.ResourceDigest
	in.Resource.Attributes["requested_deadline_ms"] = c.Deadline.Milliseconds()

	snapshot, err := s.Store.RevocationSnapshot(ctx, c.TenantID, now)
	if err != nil {
		return ToolAuthorizationDecision{}, domain.WrapError(domain.CodeUnavailable, "tool revocation authority is unavailable", err).WithRetryable()
	}
	in.SecurityState.GlobalEpoch = snapshot.Epochs.Security
	in.SecurityState.TenantPolicyEpoch = snapshot.Epochs.TenantPolicy
	in.SecurityState.TenantRevocationEpoch = snapshot.Epochs.TenantRevocation
	in.SecurityState.AgentRevocationEpoch = snapshot.Epochs.AgentRevocation
	ttl := 5 * time.Second
	if c.Risk == "read" && c.SideEffect == "false" && s.ReadDecisionTTL > 0 {
		ttl = s.ReadDecisionTTL
	}
	out := ToolAuthorizationDecision{
		ID: in.DecisionID, PolicyID: digest, PolicyVersion: activeVersionStr, IssuedAt: now,
		ExpiresAt: now.Add(min(c.Deadline, ttl)), Epoch: snapshot.Epochs.Security,
		Checkpoint: fmt.Sprintf("ag:v1:%d:%d:%d:%d", snapshot.Sequence, snapshot.Epochs.Security, snapshot.Epochs.TenantPolicy, snapshot.Epochs.TenantRevocation),
	}

	decisionID, err := domain.ParseID(out.ID)
	if err != nil {
		return ToolAuthorizationDecision{}, err
	}
	principal, err := domain.ParseID(c.Caller.ID)
	if err != nil {
		return ToolAuthorizationDecision{}, domain.NewError(domain.CodeUnauthenticated, "invalid gateway principal")
	}

	// Fast path: TG is checking or consuming an existing interactive tool approval.
	if c.ApprovalID != "" {
		return s.authorizeWithApproval(ctx, c, state, in, snapshot, decisionID, principal, digest, version, now, out)
	}

	switch {
	case !activeToolRun(state, now):
		out.Reason = "run_inactive"
	case c.Subject != state.Run.RequestedBy.String() || c.WorkloadID != state.Lease.WorkerID.String():
		out.Reason = "policy_denied"
	case c.AgentID != state.Run.AgentID.String() || c.AgentVersion != state.Run.VersionDigest:
		out.Reason = "agent_version_denied"
	case policy.AnyRevocationMatches(snapshot.Active, in):
		out.Reason = "revoked"
	case c.ApprovalMode == "always":
		out.Reason = "approval_required"
	default:
		if err := s.evaluate(ctx, c, state, in, snapshot, &out); err != nil {
			return ToolAuthorizationDecision{}, err
		}
	}

	// When approval is required and the store supports interactive tool approvals,
	// create or retrieve the durable pending approval bound to this exact invocation.
	if !out.Allow && out.Reason == "approval_required" {
		if approvalStore, ok := s.Store.(ports.ToolApprovalStore); ok {
			waitTTL := s.ApprovalWaitTTL
			if waitTTL <= 0 {
				waitTTL = 5 * time.Minute
			}
			expiresAt := now.Add(waitTTL)
			if state.Run.DeadlineAt != nil && state.Run.DeadlineAt.Before(expiresAt) {
				expiresAt = state.Run.DeadlineAt.UTC()
			}
			if expiresAt.After(now) {
				approvalID, idErr := domain.NewID()
				eventID, evErr := domain.NewID()
				auditID, auErr := domain.NewID()
				outboxID, obErr := domain.NewID()
				if idErr != nil || evErr != nil || auErr != nil || obErr != nil {
					return ToolAuthorizationDecision{}, domain.NewError(domain.CodeInternal, "could not allocate tool approval identifiers")
				}
				agentID, _ := domain.ParseID(c.AgentID)
				workloadID, _ := domain.ParseID(c.WorkloadID)
				record, _, createErr := approvalStore.CreateOrGetToolApproval(ctx, ports.ToolApprovalCreate{
					ID: approvalID, EventID: eventID, AuditID: auditID, OutboxID: outboxID,
					TenantID: c.TenantID, RunID: c.RunID, InvocationID: c.RequestID,
					AgentID: agentID, AgentVersion: c.AgentVersion,
					ToolID: c.ToolID, ToolVersion: c.ToolVersion, Operation: c.Operation, ConnectorType: c.ConnectorType,
					ResourceProjection: c.Resources, ArgumentDigest: c.ArgumentDigest, ResourceDigest: c.ResourceDigest,
					ReviewSummary: c.ReviewSummary, RequestedByWorkloadID: workloadID, RunRequestedBy: state.Run.RequestedBy,
					ExpiresAt: expiresAt, CreatedAt: now,
				})
				if createErr != nil {
					return ToolAuthorizationDecision{}, domain.WrapError(domain.CodeUnavailable, "tool approval persistence is unavailable", createErr).WithRetryable()
				}
				out.ApprovalID = record.ID.String()
				out.ApprovalStatus = string(record.Status)
				exp := record.ExpiresAt
				out.ApprovalExpiresAt = &exp
			}
		}
	}

	err = s.Store.RecordToolAuthorization(ctx, ports.ToolAuthorizationEvidence{
		ID: decisionID, TenantID: c.TenantID, PrincipalID: principal, RunID: c.RunID, RequestID: c.RequestID,
		Reason: out.Reason, Allow: out.Allow, At: now, PolicyDigest: digest, PolicyVersion: version,
		ContextDigest: c.ContextDigest, ArgumentDigest: c.ArgumentDigest, ResourceDigest: c.ResourceDigest,
	})
	if err != nil {
		return ToolAuthorizationDecision{}, domain.WrapError(domain.CodeUnavailable, "tool authorization evidence is unavailable", err).WithRetryable()
	}
	if out.Allow && out.ExpiresAt.Sub(s.Clock.Now()) < time.Millisecond {
		return ToolAuthorizationDecision{}, domain.NewError(domain.CodeConflict, "tool decision expired")
	}
	return out, nil
}

func (s ToolAuthorization) authorizeWithApproval(
	ctx context.Context,
	c ToolAuthorizationRequest,
	state ports.WorkerRunAuthority,
	in policy.Input,
	snapshot ports.RevocationSnapshot,
	decisionID, principal domain.ID,
	digest string,
	version int64,
	now time.Time,
	out ToolAuthorizationDecision,
) (ToolAuthorizationDecision, error) {
	approvalStore, ok := s.Store.(ports.ToolApprovalStore)
	if !ok {
		return ToolAuthorizationDecision{}, domain.NewError(domain.CodeUnavailable, "tool approvals are not enabled")
	}
	approvalID, err := domain.ParseID(c.ApprovalID)
	if err != nil {
		return ToolAuthorizationDecision{}, domain.NewError(domain.CodeInvalidArgument, "invalid approval identifier")
	}

	// Always re-verify run, identity, agent version, and revocations before consuming.
	switch {
	case !activeToolRun(state, now):
		out.Reason = "run_inactive"
	case c.Subject != state.Run.RequestedBy.String() || c.WorkloadID != state.Lease.WorkerID.String():
		out.Reason = "policy_denied"
	case c.AgentID != state.Run.AgentID.String() || c.AgentVersion != state.Run.VersionDigest:
		out.Reason = "agent_version_denied"
	case policy.AnyRevocationMatches(snapshot.Active, in):
		out.Reason = "revoked"
	}
	if out.Reason != "" {
		if recErr := s.Store.RecordToolAuthorization(ctx, ports.ToolAuthorizationEvidence{
			ID: decisionID, TenantID: c.TenantID, PrincipalID: principal, RunID: c.RunID, RequestID: c.RequestID,
			Reason: out.Reason, Allow: false, At: now, PolicyDigest: digest, PolicyVersion: version,
			ContextDigest: c.ContextDigest, ArgumentDigest: c.ArgumentDigest, ResourceDigest: c.ResourceDigest,
		}); recErr != nil {
			return ToolAuthorizationDecision{}, domain.WrapError(domain.CodeUnavailable, "tool authorization evidence is unavailable", recErr).WithRetryable()
		}
		return out, nil
	}

	eventID, evErr := domain.NewID()
	consumptionID, coErr := domain.NewID()
	if evErr != nil || coErr != nil {
		return ToolAuthorizationDecision{}, domain.NewError(domain.CodeInternal, "could not allocate consumption identifiers")
	}
	consumedNow, status, record, err := approvalStore.ConsumeToolApproval(ctx, ports.ToolApprovalConsume{
		TenantID: c.TenantID, RunID: c.RunID, ApprovalID: approvalID, InvocationID: c.RequestID,
		ToolID: c.ToolID, ToolVersion: c.ToolVersion, ArgumentDigest: c.ArgumentDigest, ResourceDigest: c.ResourceDigest,
		EventID: eventID, ConsumptionID: consumptionID,
		Evidence: ports.ToolAuthorizationEvidence{
			ID: decisionID, TenantID: c.TenantID, PrincipalID: principal, RunID: c.RunID, RequestID: c.RequestID,
			Reason: "approval_granted", Allow: true, At: now, PolicyDigest: digest, PolicyVersion: version,
			ContextDigest: c.ContextDigest, ArgumentDigest: c.ArgumentDigest, ResourceDigest: c.ResourceDigest,
		},
	})
	if err != nil {
		var domainErr *domain.Error
		if errors.As(err, &domainErr) && (domainErr.Code() == domain.CodeNotFound || domainErr.Code() == domain.CodeConflict) {
			out.Reason = "approval_invalid"
			out.ApprovalID = c.ApprovalID
			return out, nil
		}
		return ToolAuthorizationDecision{}, domain.WrapError(domain.CodeUnavailable, "tool approval verification is unavailable", err).WithRetryable()
	}

	out.ApprovalID = record.ID.String()
	out.ApprovalStatus = string(status)
	exp := record.ExpiresAt
	out.ApprovalExpiresAt = &exp

	if consumedNow {
		// Consumed atomically with audit/outbox inside ConsumeToolApproval.
		if state.Lease.ExpiresAt.Before(out.ExpiresAt) {
			out.ExpiresAt = state.Lease.ExpiresAt
		}
		if state.Run.DeadlineAt != nil && state.Run.DeadlineAt.Before(out.ExpiresAt) {
			out.ExpiresAt = *state.Run.DeadlineAt
		}
		out.Allow = true
		out.Reason = "approval_granted"
		return out, nil
	}

	switch status {
	case ports.ToolApprovalPending:
		// Avoid writing redundant audit rows while TG polls a pending approval.
		out.Allow = false
		out.Reason = "approval_pending"
		return out, nil
	case ports.ToolApprovalRejected:
		out.Allow = false
		out.Reason = "approval_rejected"
	case ports.ToolApprovalExpired:
		out.Allow = false
		out.Reason = "approval_expired"
	default:
		out.Allow = false
		out.Reason = "approval_invalid"
	}

	if recErr := s.Store.RecordToolAuthorization(ctx, ports.ToolAuthorizationEvidence{
		ID: decisionID, TenantID: c.TenantID, PrincipalID: principal, RunID: c.RunID, RequestID: c.RequestID,
		Reason: out.Reason, Allow: false, At: now, PolicyDigest: digest, PolicyVersion: version,
		ContextDigest: c.ContextDigest, ArgumentDigest: c.ArgumentDigest, ResourceDigest: c.ResourceDigest,
	}); recErr != nil {
		return ToolAuthorizationDecision{}, domain.WrapError(domain.CodeUnavailable, "tool authorization evidence is unavailable", recErr).WithRetryable()
	}
	return out, nil
}

func (s ToolAuthorization) evaluate(ctx context.Context, c ToolAuthorizationRequest, state ports.WorkerRunAuthority, in policy.Input, before ports.RevocationSnapshot, out *ToolAuthorizationDecision) error {
	result, err := s.Policy.Decide(ctx, in)
	if err != nil {
		return domain.WrapError(domain.CodeUnavailable, "tool policy is unavailable", err).WithRetryable()
	}
	if result.Metadata.PolicyDigest != out.PolicyID || strconv.FormatInt(result.Metadata.PolicyVersion, 10) != out.PolicyVersion {
		return domain.NewError(domain.CodeConflict, "tool policy changed")
	}
	if !result.Decision.Allow {
		out.Reason = "policy_denied"
		if slices.Contains(result.Decision.ReasonCodes, "approval.required") {
			out.Reason = "approval_required"
		}
		return nil
	}
	// The initial profile permits or denies the complete operation tuple.
	// An ALLOW with extra constraints or obligations needs a richer profile.
	if len(result.Decision.ResolvedConstraints) != 0 || len(result.Decision.Obligations) != 0 {
		return domain.NewError(domain.CodeUnavailable, "tool policy returned unsupported constraints or obligations")
	}
	current, err := s.Store.WorkerRunAuthority(ctx, c.TenantID, c.RunID)
	if err != nil {
		return err
	}
	now := s.Clock.Now().UTC()
	after, err := s.Store.RevocationSnapshot(ctx, c.TenantID, now)
	if err != nil {
		return domain.WrapError(domain.CodeUnavailable, "tool revocation authority is unavailable", err).WithRetryable()
	}
	digest, version, ok := s.ActivePolicy()
	if !ok || digest != out.PolicyID || strconv.FormatInt(version, 10) != out.PolicyVersion ||
		before.Sequence != after.Sequence || before.Epochs != after.Epochs {
		return domain.NewError(domain.CodeConflict, "tool authorization authority changed")
	}
	if !activeToolRun(current, now) || current.Run.StateVersion != state.Run.StateVersion ||
		current.Lease.LeaseID != state.Lease.LeaseID || current.Lease.FencingToken != state.Lease.FencingToken {
		out.Reason = "run_inactive"
		return nil
	}
	if policy.AnyRevocationMatches(after.Active, in) {
		out.Reason = "revoked"
		return nil
	}
	if current.Lease.ExpiresAt.Before(out.ExpiresAt) {
		out.ExpiresAt = current.Lease.ExpiresAt
	}
	if current.Run.DeadlineAt.Before(out.ExpiresAt) {
		out.ExpiresAt = *current.Run.DeadlineAt
	}
	out.Allow, out.Reason = true, "allowed"
	return nil
}

func activeToolRun(state ports.WorkerRunAuthority, now time.Time) bool {
	return state.Run.State == domain.RunRunning && state.Run.DeadlineAt != nil &&
		state.Run.DeadlineAt.After(now) && state.Lease.ActiveAt(now)
}
