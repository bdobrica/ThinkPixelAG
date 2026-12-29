package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (r *Repositories) RecordToolAuthorization(ctx context.Context, e ports.ToolAuthorizationEvidence) error {
	reasons, _ := json.Marshal([]string{e.Reason})
	metadata, _ := json.Marshal(map[string]any{
		"gateway_request_digest": fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(e.RequestID))), "policy_digest": e.PolicyDigest, "policy_version": e.PolicyVersion,
		"context_digest": e.ContextDigest, "argument_digest": e.ArgumentDigest, "resource_digest": e.ResourceDigest,
	})
	outcome := "DENIED"
	if e.Allow {
		outcome = "SUCCEEDED"
	}
	audit := AuditEvent{ID: e.ID, TenantID: &e.TenantID, PrincipalID: &e.PrincipalID, Action: "tools.authorize",
		ResourceType: "run", ResourceID: e.RunID.String(), Outcome: outcome, ReasonCodes: reasons,
		PolicyDecisionID: &e.ID, Metadata: metadata, OccurredAt: e.At}
	if request, err := domain.ParseID(e.RequestID); err == nil {
		audit.RequestID = &request
	}
	payload, _ := json.Marshal(map[string]any{
		"decision_id": e.ID.String(), "run_id": e.RunID.String(), "principal_id": e.PrincipalID.String(),
		"outcome": outcome, "reason_code": e.Reason, "policy_digest": e.PolicyDigest, "policy_version": e.PolicyVersion,
		"context_digest": e.ContextDigest, "argument_digest": e.ArgumentDigest, "resource_digest": e.ResourceDigest,
	})
	pool, _ := r.db.(*pgxpool.Pool)
	tx, err := NewTransactor(pool)
	if err != nil {
		return err
	}
	message := OutboxMessage{ID: e.ID, TenantID: &e.TenantID, AggregateType: "run", AggregateID: e.RunID.String(),
		EventType: "tools.authorization.decided", SchemaVersion: 1, Payload: payload, Headers: json.RawMessage(`{}`),
		OccurredAt: e.At, AvailableAt: e.At}
	return tx.WithinEvidenceTransaction(ctx, pgx.TxOptions{}, func(context.Context, DBTX) error { return nil }, audit, message)
}
