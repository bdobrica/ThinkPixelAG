package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/application"
	"github.com/bdobrica/ThinkPixelAG/internal/domain"
)

const toolAuthorizationMediaType = "application/vnd.thinkpixel.authorization+json"
const toolAuthorizationProfile = "tg.ag.authorization/v1alpha1"

type ToolAuthorizationApplication interface {
	Authorize(context.Context, application.ToolAuthorizationRequest) (application.ToolAuthorizationDecision, error)
}

// Field order in the context is part of TG's context digest.
type toolContext struct {
	TenantID     string `json:"tenant_id"`
	Subject      string `json:"subject"`
	Actor        string `json:"actor,omitempty"`
	AgentID      string `json:"agent_id"`
	AgentVersion string `json:"agent_version"`
	RunID        string `json:"run_id"`
	WorkloadID   string `json:"workload_id"`
}

type toolAuthorizationBody struct {
	RequestID     string      `json:"request_id"`
	CurrentTime   time.Time   `json:"current_time"`
	Context       toolContext `json:"context"`
	ContextDigest string      `json:"context_digest"`
	Tool          struct {
		ID           string `json:"id"`
		Version      string `json:"version"`
		Risk         string `json:"risk"`
		SideEffect   string `json:"side_effect"`
		ApprovalMode string `json:"approval_mode"`
		RetryMode    string `json:"retry_mode"`
	} `json:"tool"`
	ArgumentProfile     string          `json:"argument_profile"`
	ArgumentDigest      string          `json:"argument_digest"`
	ResourceDigest      string          `json:"resource_digest"`
	Resources           []string        `json:"resources"`
	Actions             []string        `json:"actions"`
	Operation           string          `json:"operation"`
	ConnectorType       string          `json:"connector_type"`
	RequestedDeadlineMS int64           `json:"requested_deadline_ms"`
	PolicyProfile       string          `json:"policy_profile"`
	PolicyVersion       string          `json:"policy_version"`
	ApprovalID          string          `json:"approval_id,omitempty"`
	ReviewSummary       json.RawMessage `json:"review_summary,omitempty"`
}

func ToolAuthorizationHandler(service ToolAuthorizationApplication) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, ok := PrincipalFromContext(r.Context())
		if !ok {
			WriteError(w, r, domain.NewError(domain.CodeUnauthenticated, "verified gateway identity is required"))
			return
		}
		contentType := r.Header.Get("Content-Type")
		media, parameters, _ := mime.ParseMediaType(contentType)
		// The deployed TG adapter sends an unquoted profile containing a slash.
		if contentType != toolAuthorizationMediaType+";profile="+toolAuthorizationProfile &&
			(media != toolAuthorizationMediaType || parameters["profile"] != toolAuthorizationProfile) {
			WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "unsupported tool authorization media type"))
			return
		}
		var body toolAuthorizationBody
		if err := DecodeJSON(r, &body); err != nil {
			WriteError(w, r, err)
			return
		}
		encoded, _ := json.Marshal(body.Context)
		tenant, tenantErr := domain.ParseID(body.Context.TenantID)
		run, runErr := domain.ParseID(body.Context.RunID)
		if tenantErr != nil || runErr != nil || !body.valid() || hashRequest(encoded) != body.ContextDigest ||
			len(r.Header.Values("X-Request-ID")) != 1 || r.Header.Get("X-Request-ID") != body.RequestID {
			WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "invalid tool authorization context or projection"))
			return
		}
		decision, err := service.Authorize(r.Context(), application.ToolAuthorizationRequest{
			Caller: caller, RequestID: body.RequestID, ContextDigest: body.ContextDigest, TenantID: tenant, RunID: run,
			Subject: body.Context.Subject, Actor: body.Context.Actor, AgentID: body.Context.AgentID,
			AgentVersion: body.Context.AgentVersion, WorkloadID: body.Context.WorkloadID,
			ToolID: body.Tool.ID, ToolVersion: body.Tool.Version, Risk: body.Tool.Risk, SideEffect: body.Tool.SideEffect,
			ApprovalMode: body.Tool.ApprovalMode, RetryMode: body.Tool.RetryMode, ArgumentProfile: body.ArgumentProfile,
			ArgumentDigest: body.ArgumentDigest, ResourceDigest: body.ResourceDigest, Resources: body.Resources, Actions: body.Actions,
			Operation: body.Operation, ConnectorType: body.ConnectorType, PolicyProfile: body.PolicyProfile, PolicyVersion: body.PolicyVersion,
			Deadline:   time.Duration(body.RequestedDeadlineMS) * time.Millisecond,
			ApprovalID: body.ApprovalID, ReviewSummary: body.ReviewSummary,
		})
		if err != nil {
			WriteError(w, r, err)
			return
		}
		outcome := "deny"
		constraints := map[string]any{}
		if decision.Allow {
			outcome = "allow"
			constraints["resources"], constraints["actions"] = body.Resources, body.Actions
			constraints["max_duration_ms"] = decision.ExpiresAt.Sub(decision.IssuedAt).Milliseconds()
		}
		approval := map[string]any{"required": false, "mode": "none"}
		if decision.Reason == "approval_required" || decision.Reason == "approval_pending" {
			approval = map[string]any{"required": true, "mode": body.Tool.ApprovalMode}
			if decision.ApprovalID != "" {
				approval["approval_id"] = decision.ApprovalID
			}
			if decision.ApprovalStatus != "" {
				approval["status"] = decision.ApprovalStatus
			}
			if decision.ApprovalExpiresAt != nil {
				approval["expires_at"] = decision.ApprovalExpiresAt.UTC()
			}
		} else if decision.ApprovalID != "" {
			approval["approval_id"] = decision.ApprovalID
			if decision.ApprovalStatus != "" {
				approval["status"] = decision.ApprovalStatus
			}
		}
		w.Header().Set("Content-Type", toolAuthorizationMediaType+`;profile="`+toolAuthorizationProfile+`"`)
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"decision_id": decision.ID, "request_id": body.RequestID, "context_digest": body.ContextDigest,
			"outcome": outcome, "reason_codes": []string{decision.Reason}, "policy_id": decision.PolicyID,
			"policy_version": decision.PolicyVersion, "issued_at": decision.IssuedAt, "not_before": decision.IssuedAt,
			"expires_at": decision.ExpiresAt, "revocation_epoch": decision.Epoch, "revocation_checkpoint": decision.Checkpoint,
			"constraints": constraints, "approval_requirement": approval, "evidence_ref": decision.ID,
		})
	})
}

func (b toolAuthorizationBody) valid() bool {
	required := []string{b.RequestID, b.Context.Subject, b.Context.AgentID, b.Context.AgentVersion, b.Context.WorkloadID,
		b.Tool.ID, b.Tool.Version, b.Tool.Risk, b.Tool.SideEffect, b.Tool.ApprovalMode, b.Tool.RetryMode,
		b.ArgumentProfile, b.Operation, b.ConnectorType, b.PolicyProfile, b.PolicyVersion}
	for _, value := range required {
		if !validToolText(value) {
			return false
		}
	}
	if b.Context.Actor != "" && !validToolText(b.Context.Actor) {
		return false
	}
	if b.ApprovalID != "" {
		if _, err := domain.ParseID(b.ApprovalID); err != nil {
			return false
		}
	}
	if len(b.ReviewSummary) > 0 {
		trimmed := bytes.TrimSpace(b.ReviewSummary)
		if len(trimmed) > 8192 || len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
			return false
		}
	}
	if b.CurrentTime.IsZero() || b.RequestedDeadlineMS < 1 || b.RequestedDeadlineMS > int64((24*time.Hour)/time.Millisecond) ||
		!domain.ValidDigest("sha256:"+b.ArgumentDigest) || !domain.ValidDigest("sha256:"+b.ResourceDigest) ||
		len(b.Actions) != 1 || b.Actions[0] != b.Operation || len(b.Resources) == 0 || len(b.Resources) > 64 {
		return false
	}
	if b.Tool.SideEffect != "true" && b.Tool.SideEffect != "false" ||
		b.Tool.ApprovalMode != "never" && b.Tool.ApprovalMode != "policy" && b.Tool.ApprovalMode != "always" {
		return false
	}
	previous, previousField := "", ""
	for _, resource := range b.Resources {
		field, value, ok := strings.Cut(resource, ":")
		if !validToolText(resource) || resource <= previous || field == previousField || !ok || !validToolText(field) || !json.Valid([]byte(value)) {
			return false
		}
		previous, previousField = resource, field
	}
	return true
}

func validToolText(s string) bool {
	return s != "" && len(s) <= 512 && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\r\n\x00")
}
