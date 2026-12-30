package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	_ ports.ToolApprovalStore      = (*Repositories)(nil)
	_ ports.ToolApprovalRepository = (*TenantRepository)(nil)
)

func (r *Repositories) CreateOrGetToolApproval(ctx context.Context, input ports.ToolApprovalCreate) (ports.ToolApproval, bool, error) {
	repo, err := r.ForTenant(input.TenantID)
	if err != nil {
		return ports.ToolApproval{}, false, err
	}
	return repo.createOrGetToolApproval(ctx, input)
}

func (r *Repositories) ConsumeToolApproval(ctx context.Context, input ports.ToolApprovalConsume) (bool, ports.ToolApprovalStatus, ports.ToolApproval, error) {
	repo, err := r.ForTenant(input.TenantID)
	if err != nil {
		return false, "", ports.ToolApproval{}, err
	}
	return repo.consumeToolApproval(ctx, input)
}

func deriveToolApprovalStatus(decision sql.NullString, consumedAt sql.NullTime, expiresAt, now time.Time) ports.ToolApprovalStatus {
	if consumedAt.Valid {
		return ports.ToolApprovalConsumed
	}
	if decision.Valid {
		if decision.String == "REJECTED" {
			return ports.ToolApprovalRejected
		}
		if !now.Before(expiresAt) {
			return ports.ToolApprovalExpired
		}
		return ports.ToolApprovalApproved
	}
	if !now.Before(expiresAt) {
		return ports.ToolApprovalExpired
	}
	return ports.ToolApprovalPending
}

func scanToolApproval(row pgx.Row, now time.Time) (ports.ToolApproval, error) {
	var (
		idStr, tenantStr, runStr, agentStr, workloadStr, reqByStr string
		projectionRaw, summaryRaw                                 []byte
		decision, reason, decidedByStr                            sql.NullString
		decidedAt, consumedAt                                     sql.NullTime
		item                                                      ports.ToolApproval
	)
	err := row.Scan(
		&idStr, &tenantStr, &runStr, &item.InvocationID, &agentStr, &item.AgentVersion,
		&item.ToolID, &item.ToolVersion, &item.Operation, &item.ConnectorType,
		&projectionRaw, &item.ArgumentDigest, &item.ResourceDigest, &summaryRaw,
		&workloadStr, &reqByStr, &item.ExpiresAt, &item.CreatedAt,
		&decision, &reason, &decidedByStr, &decidedAt, &consumedAt,
	)
	if err != nil {
		return ports.ToolApproval{}, err
	}
	item.ID, _ = domain.ParseID(idStr)
	item.TenantID, _ = domain.ParseID(tenantStr)
	item.RunID, _ = domain.ParseID(runStr)
	item.AgentID, _ = domain.ParseID(agentStr)
	item.RequestedByWorkloadID, _ = domain.ParseID(workloadStr)
	item.RunRequestedBy, _ = domain.ParseID(reqByStr)
	item.ExpiresAt = item.ExpiresAt.UTC()
	item.CreatedAt = item.CreatedAt.UTC()
	_ = json.Unmarshal(projectionRaw, &item.ResourceProjection)
	if item.ResourceProjection == nil {
		item.ResourceProjection = []string{}
	}
	if len(summaryRaw) == 0 {
		item.ReviewSummary = json.RawMessage(`{}`)
	} else {
		item.ReviewSummary = append(json.RawMessage(nil), summaryRaw...)
	}
	if decision.Valid {
		item.Decision = decision.String
	}
	if reason.Valid {
		item.DecisionReason = reason.String
	}
	if decidedByStr.Valid {
		if id, parseErr := domain.ParseID(decidedByStr.String); parseErr == nil {
			item.DecidedBy = &id
		}
	}
	if decidedAt.Valid {
		t := decidedAt.Time.UTC()
		item.DecidedAt = &t
	}
	if consumedAt.Valid {
		t := consumedAt.Time.UTC()
		item.ConsumedAt = &t
	}
	item.Status = deriveToolApprovalStatus(decision, consumedAt, item.ExpiresAt, now)
	return item, nil
}

const toolApprovalSelectColumns = `
SELECT r.id::text, r.tenant_id::text, r.run_id::text, r.invocation_id, r.agent_id::text, r.agent_version,
       r.tool_id, r.tool_version, r.operation, r.connector_type,
       r.resource_projection, r.argument_digest, r.resource_digest, r.review_summary,
       r.requested_by_workload_id::text, r.run_requested_by::text, r.expires_at, r.created_at,
       d.decision, d.reason, d.decided_by::text, d.decided_at, c.consumed_at
FROM tool_approval_requests r
LEFT JOIN tool_approval_decisions d ON d.tenant_id = r.tenant_id AND d.approval_id = r.id
LEFT JOIN tool_approval_consumptions c ON c.tenant_id = r.tenant_id AND c.approval_id = r.id`

func (r *TenantRepository) createOrGetToolApproval(ctx context.Context, input ports.ToolApprovalCreate) (ports.ToolApproval, bool, error) {
	if err := r.valid(); err != nil {
		return ports.ToolApproval{}, false, err
	}
	var out ports.ToolApproval
	var created bool
	err := r.withAdmissionTransaction(ctx, func(txr *TenantRepository) error {
		var runState string
		var runVersion int64
		if err := txr.db.QueryRow(ctx, `SELECT state, state_version FROM runs WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			r.tenantID.String(), input.RunID.String()).Scan(&runState, &runVersion); errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(domain.CodeNotFound, "run not found")
		} else if err != nil {
			return fmt.Errorf("lock run for tool approval: %w", err)
		}

		existing, err := scanToolApproval(txr.db.QueryRow(ctx,
			toolApprovalSelectColumns+` WHERE r.tenant_id=$1 AND r.run_id=$2 AND r.invocation_id=$3`,
			r.tenantID.String(), input.RunID.String(), input.InvocationID), input.CreatedAt)
		if err == nil {
			out = existing
			created = false
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lookup existing tool approval: %w", err)
		}

		projectionRaw, _ := json.Marshal(input.ResourceProjection)
		summaryRaw := input.ReviewSummary
		if len(summaryRaw) == 0 || !json.Valid(summaryRaw) {
			summaryRaw = json.RawMessage(`{}`)
		}
		if _, err := txr.db.Exec(ctx, `INSERT INTO tool_approval_requests(
			id, tenant_id, run_id, invocation_id, agent_id, agent_version,
			tool_id, tool_version, operation, connector_type,
			resource_projection, argument_digest, resource_digest, review_summary,
			requested_by_workload_id, run_requested_by, expires_at, created_at
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13,$14::jsonb,$15,$16,$17,$18)`,
			input.ID.String(), r.tenantID.String(), input.RunID.String(), input.InvocationID,
			input.AgentID.String(), input.AgentVersion,
			input.ToolID, input.ToolVersion, input.Operation, input.ConnectorType,
			projectionRaw, input.ArgumentDigest, input.ResourceDigest, summaryRaw,
			input.RequestedByWorkloadID.String(), input.RunRequestedBy.String(),
			input.ExpiresAt.UTC(), input.CreatedAt.UTC(),
		); err != nil {
			return fmt.Errorf("insert tool approval request: %w", err)
		}

		var sequence int64
		if err := txr.db.QueryRow(ctx, `SELECT COALESCE(max(sequence),0)+1 FROM run_events WHERE tenant_id=$1 AND run_id=$2`,
			r.tenantID.String(), input.RunID.String()).Scan(&sequence); err != nil {
			return fmt.Errorf("allocate run event sequence: %w", err)
		}
		eventPayload, _ := json.Marshal(map[string]any{
			"approval_id":         input.ID.String(),
			"invocation_id":       input.InvocationID,
			"tool_id":             input.ToolID,
			"tool_version":        input.ToolVersion,
			"operation":           input.Operation,
			"resource_projection": input.ResourceProjection,
			"review_summary":      json.RawMessage(summaryRaw),
			"expires_at":          input.ExpiresAt.UTC(),
		})
		if _, err := txr.db.Exec(ctx, `INSERT INTO run_events(id,tenant_id,run_id,sequence,event_type,actor_type,actor_id,state,state_version,payload,occurred_at)
			VALUES($1,$2,$3,$4,'tool.approval.requested','SYSTEM',$5,$6,$7,$8::jsonb,$9)`,
			input.EventID.String(), r.tenantID.String(), input.RunID.String(), sequence,
			input.RequestedByWorkloadID.String(), runState, runVersion, eventPayload, input.CreatedAt.UTC(),
		); err != nil {
			return fmt.Errorf("insert tool approval requested event: %w", err)
		}

		reasons, _ := json.Marshal([]string{"approval_required"})
		auditMeta, _ := json.Marshal(map[string]any{
			"approval_id": input.ID.String(), "tool_id": input.ToolID, "tool_version": input.ToolVersion,
			"argument_digest": input.ArgumentDigest, "resource_digest": input.ResourceDigest,
		})
		audit := AuditEvent{
			ID: input.AuditID, TenantID: &r.tenantID, PrincipalID: &input.RequestedByWorkloadID,
			Action: "tools.approval.request", ResourceType: "run", ResourceID: input.RunID.String(),
			Outcome: "SUCCEEDED", ReasonCodes: reasons, Metadata: auditMeta, OccurredAt: input.CreatedAt.UTC(),
		}
		eventHash, err := hashAuditEvent(audit)
		if err != nil {
			return err
		}
		if _, err := txr.db.Exec(ctx, `INSERT INTO audit_events(id,tenant_id,principal_id,action,resource_type,resource_id,outcome,reason_codes,metadata,event_hash,occurred_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9::jsonb,$10,$11)`,
			audit.ID.String(), r.tenantID.String(), input.RequestedByWorkloadID.String(),
			audit.Action, audit.ResourceType, audit.ResourceID, audit.Outcome, reasons, auditMeta, eventHash, audit.OccurredAt,
		); err != nil {
			return fmt.Errorf("insert tool approval audit: %w", err)
		}
		if _, err := txr.db.Exec(ctx, `INSERT INTO outbox_messages(id,tenant_id,aggregate_type,aggregate_id,event_type,schema_version,payload,headers,occurred_at,available_at)
			VALUES($1,$2,'run',$3,'tool.approval.requested',1,$4::jsonb,'{}'::jsonb,$5,$5)`,
			input.OutboxID.String(), r.tenantID.String(), input.RunID.String(), eventPayload, input.CreatedAt.UTC(),
		); err != nil {
			return fmt.Errorf("insert tool approval outbox: %w", err)
		}

		out = ports.ToolApproval{
			ID: input.ID, TenantID: r.tenantID, RunID: input.RunID, InvocationID: input.InvocationID,
			AgentID: input.AgentID, AgentVersion: input.AgentVersion, ToolID: input.ToolID, ToolVersion: input.ToolVersion,
			Operation: input.Operation, ConnectorType: input.ConnectorType, ResourceProjection: input.ResourceProjection,
			ArgumentDigest: input.ArgumentDigest, ResourceDigest: input.ResourceDigest, ReviewSummary: summaryRaw,
			RequestedByWorkloadID: input.RequestedByWorkloadID, RunRequestedBy: input.RunRequestedBy,
			Status: ports.ToolApprovalPending, ExpiresAt: input.ExpiresAt.UTC(), CreatedAt: input.CreatedAt.UTC(),
		}
		created = true
		return nil
	})
	return out, created, err
}

func (r *TenantRepository) consumeToolApproval(ctx context.Context, input ports.ToolApprovalConsume) (bool, ports.ToolApprovalStatus, ports.ToolApproval, error) {
	if err := r.valid(); err != nil {
		return false, "", ports.ToolApproval{}, err
	}
	var consumedNow bool
	var status ports.ToolApprovalStatus
	var out ports.ToolApproval
	now := input.Evidence.At.UTC()
	err := r.withAdmissionTransaction(ctx, func(txr *TenantRepository) error {
		var dummy string
		if err := txr.db.QueryRow(ctx, `SELECT id::text FROM tool_approval_requests WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			r.tenantID.String(), input.ApprovalID.String()).Scan(&dummy); errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(domain.CodeNotFound, "tool approval not found")
		} else if err != nil {
			return fmt.Errorf("lock tool approval: %w", err)
		}

		approval, err := scanToolApproval(txr.db.QueryRow(ctx,
			toolApprovalSelectColumns+` WHERE r.tenant_id=$1 AND r.id=$2`,
			r.tenantID.String(), input.ApprovalID.String()), now)
		if err != nil {
			return fmt.Errorf("load tool approval: %w", err)
		}
		out = approval

		// Verify exact cryptographic and invocation bindings.
		if approval.RunID != input.RunID ||
			approval.InvocationID != input.InvocationID ||
			approval.ToolID != input.ToolID ||
			approval.ToolVersion != input.ToolVersion ||
			approval.ArgumentDigest != input.ArgumentDigest ||
			approval.ResourceDigest != input.ResourceDigest {
			return domain.NewError(domain.CodeConflict, "tool approval binding mismatch")
		}

		status = approval.Status
		if status != ports.ToolApprovalApproved {
			return nil
		}

		var runState string
		var runVersion int64
		if err := txr.db.QueryRow(ctx, `SELECT state, state_version FROM runs WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			r.tenantID.String(), input.RunID.String()).Scan(&runState, &runVersion); err != nil {
			return fmt.Errorf("lock run for consumption: %w", err)
		}
		if runState != string(domain.RunRunning) {
			return domain.NewError(domain.CodeConflict, "run is not active")
		}

		if _, err := txr.db.Exec(ctx, `INSERT INTO tool_approval_consumptions(id, tenant_id, approval_id, decision_id, consumed_at)
			VALUES($1,$2,$3,$4,$5)`,
			input.ConsumptionID.String(), r.tenantID.String(), input.ApprovalID.String(), input.Evidence.ID.String(), now,
		); err != nil {
			return fmt.Errorf("insert tool approval consumption: %w", err)
		}

		var sequence int64
		if err := txr.db.QueryRow(ctx, `SELECT COALESCE(max(sequence),0)+1 FROM run_events WHERE tenant_id=$1 AND run_id=$2`,
			r.tenantID.String(), input.RunID.String()).Scan(&sequence); err != nil {
			return fmt.Errorf("allocate run event sequence: %w", err)
		}
		eventPayload, _ := json.Marshal(map[string]any{
			"approval_id":   input.ApprovalID.String(),
			"decision_id":   input.Evidence.ID.String(),
			"invocation_id": input.InvocationID,
			"tool_id":       input.ToolID,
			"tool_version":  input.ToolVersion,
		})
		if _, err := txr.db.Exec(ctx, `INSERT INTO run_events(id,tenant_id,run_id,sequence,event_type,actor_type,actor_id,state,state_version,payload,occurred_at)
			VALUES($1,$2,$3,$4,'tool.approval.consumed','SYSTEM',$5,$6,$7,$8::jsonb,$9)`,
			input.EventID.String(), r.tenantID.String(), input.RunID.String(), sequence,
			input.Evidence.PrincipalID.String(), runState, runVersion, eventPayload, now,
		); err != nil {
			return fmt.Errorf("insert tool approval consumed event: %w", err)
		}

		reasons, _ := json.Marshal([]string{input.Evidence.Reason})
		metadata, _ := json.Marshal(map[string]any{
			"approval_id":            input.ApprovalID.String(),
			"gateway_request_digest": fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(input.Evidence.RequestID))),
			"policy_digest":          input.Evidence.PolicyDigest, "policy_version": input.Evidence.PolicyVersion,
			"context_digest": input.Evidence.ContextDigest, "argument_digest": input.Evidence.ArgumentDigest, "resource_digest": input.Evidence.ResourceDigest,
		})
		audit := AuditEvent{
			ID: input.Evidence.ID, TenantID: &r.tenantID, PrincipalID: &input.Evidence.PrincipalID,
			Action: "tools.authorize", ResourceType: "run", ResourceID: input.RunID.String(),
			Outcome: "SUCCEEDED", ReasonCodes: reasons, PolicyDecisionID: &input.Evidence.ID,
			Metadata: metadata, OccurredAt: now,
		}
		if reqID, parseErr := domain.ParseID(input.Evidence.RequestID); parseErr == nil {
			audit.RequestID = &reqID
		}
		eventHash, err := hashAuditEvent(audit)
		if err != nil {
			return err
		}
		var reqIDParam any
		if audit.RequestID != nil {
			reqIDParam = audit.RequestID.String()
		}
		if _, err := txr.db.Exec(ctx, `INSERT INTO audit_events(id,tenant_id,principal_id,action,resource_type,resource_id,outcome,reason_codes,policy_decision_id,request_id,metadata,event_hash,occurred_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,$10,$11::jsonb,$12,$13)`,
			audit.ID.String(), r.tenantID.String(), input.Evidence.PrincipalID.String(),
			audit.Action, audit.ResourceType, audit.ResourceID, audit.Outcome, reasons,
			input.Evidence.ID.String(), reqIDParam, metadata, eventHash, now,
		); err != nil {
			return fmt.Errorf("insert tool authorization audit: %w", err)
		}

		outboxPayload, _ := json.Marshal(map[string]any{
			"decision_id": input.Evidence.ID.String(), "approval_id": input.ApprovalID.String(),
			"run_id": input.RunID.String(), "principal_id": input.Evidence.PrincipalID.String(),
			"outcome": "SUCCEEDED", "reason_code": input.Evidence.Reason,
			"policy_digest": input.Evidence.PolicyDigest, "policy_version": input.Evidence.PolicyVersion,
			"context_digest": input.Evidence.ContextDigest, "argument_digest": input.Evidence.ArgumentDigest, "resource_digest": input.Evidence.ResourceDigest,
		})
		if _, err := txr.db.Exec(ctx, `INSERT INTO outbox_messages(id,tenant_id,aggregate_type,aggregate_id,event_type,schema_version,payload,headers,occurred_at,available_at)
			VALUES($1,$2,'run',$3,'tools.authorization.decided',1,$4::jsonb,'{}'::jsonb,$5,$5)`,
			input.Evidence.ID.String(), r.tenantID.String(), input.RunID.String(), outboxPayload, now,
		); err != nil {
			return fmt.Errorf("insert tool authorization outbox: %w", err)
		}

		out.Status = ports.ToolApprovalConsumed
		out.ConsumedAt = &now
		status = ports.ToolApprovalConsumed
		consumedNow = true
		return nil
	})
	return consumedNow, status, out, err
}

func (r *TenantRepository) ListToolApprovals(ctx context.Context, filter ports.ToolApprovalFilter, now time.Time) ([]ports.ToolApproval, error) {
	if err := r.valid(); err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	args := []any{r.tenantID.String()}
	query := toolApprovalSelectColumns + ` WHERE r.tenant_id = $1`
	if filter.RunID != nil {
		args = append(args, filter.RunID.String())
		query += fmt.Sprintf(` AND r.run_id = $%d`, len(args))
	}
	query += ` ORDER BY r.created_at DESC, r.id DESC`
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list tool approvals: %w", err)
	}
	defer rows.Close()
	items := make([]ports.ToolApproval, 0)
	for rows.Next() {
		item, err := scanToolApproval(rows, now)
		if err != nil {
			return nil, fmt.Errorf("scan tool approval: %w", err)
		}
		if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		items = append(items, item)
		if len(items) >= limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *TenantRepository) GetToolApproval(ctx context.Context, approvalID domain.ID, now time.Time) (ports.ToolApproval, error) {
	if err := r.valid(); err != nil {
		return ports.ToolApproval{}, err
	}
	item, err := scanToolApproval(r.db.QueryRow(ctx,
		toolApprovalSelectColumns+` WHERE r.tenant_id=$1 AND r.id=$2`,
		r.tenantID.String(), approvalID.String()), now)
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.ToolApproval{}, domain.NewError(domain.CodeNotFound, "tool approval not found")
	}
	if err != nil {
		return ports.ToolApproval{}, fmt.Errorf("get tool approval: %w", err)
	}
	return item, nil
}

func (r *TenantRepository) DecideToolApproval(ctx context.Context, cmd ports.ToolApprovalDecisionCommand) (ports.ToolApproval, error) {
	if err := r.valid(); err != nil {
		return ports.ToolApproval{}, err
	}
	if cmd.Decision != "APPROVED" && cmd.Decision != "REJECTED" {
		return ports.ToolApproval{}, domain.NewError(domain.CodeInvalidArgument, "decision must be approved or rejected")
	}
	var out ports.ToolApproval
	now := cmd.OccurredAt.UTC()
	err := r.withAdmissionTransaction(ctx, func(txr *TenantRepository) error {
		var dummy string
		if err := txr.db.QueryRow(ctx, `SELECT id::text FROM tool_approval_requests WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			r.tenantID.String(), cmd.ApprovalID.String()).Scan(&dummy); errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(domain.CodeNotFound, "tool approval not found")
		} else if err != nil {
			return fmt.Errorf("lock tool approval for decision: %w", err)
		}

		existing, err := scanToolApproval(txr.db.QueryRow(ctx,
			toolApprovalSelectColumns+` WHERE r.tenant_id=$1 AND r.id=$2`,
			r.tenantID.String(), cmd.ApprovalID.String()), now)
		if err != nil {
			return fmt.Errorf("load tool approval for decision: %w", err)
		}
		if existing.Status == ports.ToolApprovalExpired {
			return domain.NewError(domain.CodeConflict, "tool approval has expired")
		}
		if existing.Status != ports.ToolApprovalPending {
			return domain.NewError(domain.CodeConflict, "tool approval has already been decided")
		}

		var runState string
		var runVersion int64
		if err := txr.db.QueryRow(ctx, `SELECT state, state_version FROM runs WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			r.tenantID.String(), existing.RunID.String()).Scan(&runState, &runVersion); err != nil {
			return fmt.Errorf("lock run for tool approval decision: %w", err)
		}
		if domain.RunState(runState).Terminal() {
			return domain.NewError(domain.CodeConflict, "terminal run cannot decide tool approvals")
		}

		if _, err := txr.db.Exec(ctx, `INSERT INTO tool_approval_decisions(id, tenant_id, approval_id, decision, reason, decided_by, decided_at)
			VALUES($1,$2,$3,$4,$5,$6,$7)`,
			cmd.DecisionID.String(), r.tenantID.String(), cmd.ApprovalID.String(),
			cmd.Decision, cmd.Reason, cmd.ActorPrincipalID.String(), now,
		); err != nil {
			return fmt.Errorf("insert tool approval decision: %w", err)
		}

		var sequence int64
		if err := txr.db.QueryRow(ctx, `SELECT COALESCE(max(sequence),0)+1 FROM run_events WHERE tenant_id=$1 AND run_id=$2`,
			r.tenantID.String(), existing.RunID.String()).Scan(&sequence); err != nil {
			return fmt.Errorf("allocate run event sequence: %w", err)
		}
		eventPayload, _ := json.Marshal(map[string]any{
			"approval_id":   cmd.ApprovalID.String(),
			"invocation_id": existing.InvocationID,
			"tool_id":       existing.ToolID,
			"tool_version":  existing.ToolVersion,
			"decision":      cmd.Decision,
			"reason":        cmd.Reason,
			"decided_by":    cmd.ActorPrincipalID.String(),
		})
		if _, err := txr.db.Exec(ctx, `INSERT INTO run_events(id,tenant_id,run_id,sequence,event_type,actor_type,actor_id,state,state_version,payload,occurred_at)
			VALUES($1,$2,$3,$4,'tool.approval.decided','OPERATOR',$5,$6,$7,$8::jsonb,$9)`,
			cmd.EventID.String(), r.tenantID.String(), existing.RunID.String(), sequence,
			cmd.ActorPrincipalID.String(), runState, runVersion, eventPayload, now,
		); err != nil {
			return fmt.Errorf("insert tool approval decided event: %w", err)
		}

		reasons, _ := json.Marshal([]string{"tool.approval." + cmd.Decision})
		auditMeta, _ := json.Marshal(map[string]any{
			"approval_id": cmd.ApprovalID.String(), "decision": cmd.Decision, "reason": cmd.Reason,
			"tool_id": existing.ToolID, "tool_version": existing.ToolVersion,
		})
		audit := AuditEvent{
			ID: cmd.AuditID, TenantID: &r.tenantID, PrincipalID: &cmd.ActorPrincipalID,
			Action: "tool_approvals.decide", ResourceType: "run", ResourceID: existing.RunID.String(),
			Outcome: "SUCCEEDED", ReasonCodes: reasons, PolicyDecisionID: &cmd.PolicyDecisionID,
			RequestID: &cmd.RequestID, Metadata: auditMeta, OccurredAt: now,
		}
		eventHash, err := hashAuditEvent(audit)
		if err != nil {
			return err
		}
		if _, err := txr.db.Exec(ctx, `INSERT INTO audit_events(id,tenant_id,principal_id,action,resource_type,resource_id,outcome,reason_codes,policy_decision_id,request_id,metadata,event_hash,occurred_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,$10,$11::jsonb,$12,$13)`,
			audit.ID.String(), r.tenantID.String(), cmd.ActorPrincipalID.String(),
			audit.Action, audit.ResourceType, audit.ResourceID, audit.Outcome, reasons,
			cmd.PolicyDecisionID.String(), cmd.RequestID.String(), auditMeta, eventHash, now,
		); err != nil {
			return fmt.Errorf("insert tool approval decision audit: %w", err)
		}
		if _, err := txr.db.Exec(ctx, `INSERT INTO outbox_messages(id,tenant_id,aggregate_type,aggregate_id,event_type,schema_version,payload,headers,occurred_at,available_at)
			VALUES($1,$2,'run',$3,'tool.approval.decided',1,$4::jsonb,'{}'::jsonb,$5,$5)`,
			cmd.OutboxID.String(), r.tenantID.String(), existing.RunID.String(), eventPayload, now,
		); err != nil {
			return fmt.Errorf("insert tool approval decision outbox: %w", err)
		}

		existing.Decision = cmd.Decision
		existing.DecisionReason = cmd.Reason
		actor := cmd.ActorPrincipalID
		existing.DecidedBy = &actor
		existing.DecidedAt = &now
		if cmd.Decision == "APPROVED" {
			existing.Status = ports.ToolApprovalApproved
		} else {
			existing.Status = ports.ToolApprovalRejected
		}
		out = existing
		return nil
	})
	return out, err
}

// Compile-time check for pgxpool usage in package.
var _ = (*pgxpool.Pool)(nil)
