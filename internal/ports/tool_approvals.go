package ports

import (
	"context"
	"encoding/json"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
)

type ToolApprovalStatus string

const (
	ToolApprovalPending  ToolApprovalStatus = "pending"
	ToolApprovalApproved ToolApprovalStatus = "approved"
	ToolApprovalRejected ToolApprovalStatus = "rejected"
	ToolApprovalExpired  ToolApprovalStatus = "expired"
	ToolApprovalConsumed ToolApprovalStatus = "consumed"
)

type ToolApproval struct {
	ID                    domain.ID          `json:"id"`
	TenantID              domain.ID          `json:"tenant_id"`
	RunID                 domain.ID          `json:"run_id"`
	InvocationID          string             `json:"invocation_id"`
	AgentID               domain.ID          `json:"agent_id"`
	AgentVersion          string             `json:"agent_version"`
	ToolID                string             `json:"tool_id"`
	ToolVersion           string             `json:"tool_version"`
	Operation             string             `json:"operation"`
	ConnectorType         string             `json:"connector_type"`
	ResourceProjection    []string           `json:"resource_projection"`
	ArgumentDigest        string             `json:"argument_digest"`
	ResourceDigest        string             `json:"resource_digest"`
	ReviewSummary         json.RawMessage    `json:"review_summary"`
	RequestedByWorkloadID domain.ID          `json:"requested_by_workload_id"`
	RunRequestedBy        domain.ID          `json:"run_requested_by"`
	Status                ToolApprovalStatus `json:"status"`
	Decision              string             `json:"decision,omitempty"`
	DecisionReason        string             `json:"decision_reason,omitempty"`
	DecidedBy             *domain.ID         `json:"decided_by,omitempty"`
	DecidedAt             *time.Time         `json:"decided_at,omitempty"`
	ConsumedAt            *time.Time         `json:"consumed_at,omitempty"`
	ExpiresAt             time.Time          `json:"expires_at"`
	CreatedAt             time.Time          `json:"created_at"`
}

type ToolApprovalCreate struct {
	ID                    domain.ID
	EventID               domain.ID
	AuditID               domain.ID
	OutboxID              domain.ID
	TenantID              domain.ID
	RunID                 domain.ID
	InvocationID          string
	AgentID               domain.ID
	AgentVersion          string
	ToolID                string
	ToolVersion           string
	Operation             string
	ConnectorType         string
	ResourceProjection    []string
	ArgumentDigest        string
	ResourceDigest        string
	ReviewSummary         json.RawMessage
	RequestedByWorkloadID domain.ID
	RunRequestedBy        domain.ID
	ExpiresAt             time.Time
	CreatedAt             time.Time
}

type ToolApprovalConsume struct {
	TenantID       domain.ID
	RunID          domain.ID
	ApprovalID     domain.ID
	InvocationID   string
	ToolID         string
	ToolVersion    string
	ArgumentDigest string
	ResourceDigest string
	EventID        domain.ID
	ConsumptionID  domain.ID
	Evidence       ToolAuthorizationEvidence
}

type ToolApprovalFilter struct {
	Status ToolApprovalStatus
	RunID  *domain.ID
	Limit  int
}

type ToolApprovalDecisionCommand struct {
	ApprovalID       domain.ID
	ActorPrincipalID domain.ID
	Decision         string // APPROVED or REJECTED
	Reason           string
	DecisionID       domain.ID
	EventID          domain.ID
	AuditID          domain.ID
	OutboxID         domain.ID
	PolicyDecisionID domain.ID
	RequestID        domain.ID
	OccurredAt       time.Time
}

type ToolApprovalStore interface {
	CreateOrGetToolApproval(context.Context, ToolApprovalCreate) (ToolApproval, bool, error)
	ConsumeToolApproval(context.Context, ToolApprovalConsume) (bool, ToolApprovalStatus, ToolApproval, error)
}

type ToolApprovalRepository interface {
	ListToolApprovals(context.Context, ToolApprovalFilter, time.Time) ([]ToolApproval, error)
	GetToolApproval(context.Context, domain.ID, time.Time) (ToolApproval, error)
	DecideToolApproval(context.Context, ToolApprovalDecisionCommand) (ToolApproval, error)
}
