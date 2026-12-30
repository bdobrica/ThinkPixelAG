package application

import (
	"context"
	"strings"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/policy"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
)

type ToolApprovalService struct {
	Store  ports.ToolApprovalRepository
	Policy policy.Evaluator
	Clock  domain.Clock
}

type ToolApprovalCaller struct {
	TenantID    domain.ID
	PrincipalID domain.ID
	RequestID   domain.ID
	Issuer      string
	Roles       []string
}

func (s *ToolApprovalService) authorize(ctx context.Context, caller ToolApprovalCaller, action, resourceID string) (domain.ID, error) {
	decisionID, err := domain.NewID()
	if err != nil {
		return domain.ID{}, domain.NewError(domain.CodeInternal, "could not allocate policy decision identifier")
	}
	in := policy.Input{
		ContractVersion: policy.ContractVersion,
		DecisionID:      decisionID.String(),
		RequestTime:     s.Clock.Now().UTC(),
		Action:          action,
		Subject: policy.Subject{
			TenantID:      caller.TenantID.String(),
			PrincipalID:   caller.PrincipalID.String(),
			PrincipalType: "user",
			Issuer:        caller.Issuer,
			Roles:         caller.Roles,
		},
		Resource: policy.Resource{
			TenantID:   caller.TenantID.String(),
			Type:       "tool_approval",
			ID:         resourceID,
			Attributes: map[string]any{},
		},
		RequestedConstraints: map[string]any{},
		AuthorityConstraints: map[string]any{},
		SecurityState:        policy.SecurityState{Authoritative: true},
		Context:              policy.RequestContext{RequestID: caller.RequestID.String()},
	}
	result, err := s.Policy.Decide(ctx, in)
	if err != nil {
		return domain.ID{}, domain.WrapError(domain.CodeUnavailable, "policy evaluation unavailable", err).WithRetryable()
	}
	if !result.Decision.Allow {
		return domain.ID{}, domain.NewError(domain.CodeForbidden, "caller is not authorized for "+action)
	}
	return decisionID, nil
}

func (s *ToolApprovalService) List(ctx context.Context, caller ToolApprovalCaller, filter ports.ToolApprovalFilter) ([]ports.ToolApproval, error) {
	if _, err := s.authorize(ctx, caller, "tool_approvals.read", "tool_approvals"); err != nil {
		return nil, err
	}
	return s.Store.ListToolApprovals(ctx, filter, s.Clock.Now().UTC())
}

func (s *ToolApprovalService) Get(ctx context.Context, caller ToolApprovalCaller, approvalID domain.ID) (ports.ToolApproval, error) {
	if _, err := s.authorize(ctx, caller, "tool_approvals.read", approvalID.String()); err != nil {
		return ports.ToolApproval{}, err
	}
	return s.Store.GetToolApproval(ctx, approvalID, s.Clock.Now().UTC())
}

func (s *ToolApprovalService) Decide(ctx context.Context, caller ToolApprovalCaller, approvalID domain.ID, decision, reason string) (ports.ToolApproval, error) {
	normalized := strings.ToUpper(strings.TrimSpace(decision))
	if normalized != "APPROVED" && normalized != "REJECTED" {
		return ports.ToolApproval{}, domain.NewError(domain.CodeInvalidArgument, "decision must be approved or rejected")
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 1024 {
		return ports.ToolApproval{}, domain.NewError(domain.CodeInvalidArgument, "reason exceeds 1024 characters")
	}
	policyDecisionID, err := s.authorize(ctx, caller, "tool_approvals.decide", approvalID.String())
	if err != nil {
		return ports.ToolApproval{}, err
	}
	decID, e1 := domain.NewID()
	evID, e2 := domain.NewID()
	auID, e3 := domain.NewID()
	obID, e4 := domain.NewID()
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
		return ports.ToolApproval{}, domain.NewError(domain.CodeInternal, "could not allocate approval decision identifiers")
	}
	return s.Store.DecideToolApproval(ctx, ports.ToolApprovalDecisionCommand{
		ApprovalID:       approvalID,
		ActorPrincipalID: caller.PrincipalID,
		Decision:         normalized,
		Reason:           reason,
		DecisionID:       decID,
		EventID:          evID,
		AuditID:          auID,
		OutboxID:         obID,
		PolicyDecisionID: policyDecisionID,
		RequestID:        caller.RequestID,
		OccurredAt:       s.Clock.Now().UTC(),
	})
}
