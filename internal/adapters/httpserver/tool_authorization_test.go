package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/application"
	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/identity"
)

type toolAuthorizationStub func(context.Context, application.ToolAuthorizationRequest) (application.ToolAuthorizationDecision, error)

func (stub toolAuthorizationStub) Authorize(ctx context.Context, request application.ToolAuthorizationRequest) (application.ToolAuthorizationDecision, error) {
	return stub(ctx, request)
}

func TestToolAuthorizationTGWireProfile(t *testing.T) {
	tenant, _ := domain.NewID()
	gateway, _ := domain.NewID()
	run, _ := domain.NewID()
	agent, _ := domain.NewID()
	worker, _ := domain.NewID()
	subject, _ := domain.NewID()
	digest := strings.Repeat("a", 64)
	now := time.Now().UTC()
	contextJSON, _ := json.Marshal(toolContext{TenantID: tenant.String(), Subject: subject.String(), AgentID: agent.String(),
		AgentVersion: "sha256:" + digest, RunID: run.String(), WorkloadID: worker.String()})
	contextDigest := hashRequest(contextJSON)
	body, _ := json.Marshal(map[string]any{
		"context": json.RawMessage(contextJSON), "context_digest": contextDigest, "request_id": "request-1", "current_time": now,
		"tool": map[string]string{"id": "github.pull.comment", "version": "1.0.0", "risk": "bounded_write",
			"side_effect": "true", "approval_mode": "policy", "retry_mode": "non_retryable"},
		"argument_digest": digest, "resource_digest": digest, "argument_profile": "jcs-v1",
		"actions": []string{"pull.comment"}, "resources": []string{`repository:"example/project"`},
		"operation": "pull.comment", "connector_type": "github", "requested_deadline_ms": 1000, "policy_profile": "stable", "policy_version": "1",
	})
	caller := identity.Principal{ID: gateway.String(), TenantID: tenant.String(), Roles: []string{"trusted-tool-authorizer"}}
	calls := 0
	handler := ToolAuthorizationHandler(toolAuthorizationStub(func(_ context.Context, input application.ToolAuthorizationRequest) (application.ToolAuthorizationDecision, error) {
		calls++
		if input.Caller.ID != caller.ID || input.RunID != run || input.ContextDigest != contextDigest ||
			input.ArgumentDigest != digest || input.Resources[0] != `repository:"example/project"` {
			t.Fatalf("unexpected tool authorization request: %+v", input)
		}
		return application.ToolAuthorizationDecision{ID: run.String(), PolicyID: "sha256:" + digest, PolicyVersion: "1",
			Reason: "allowed", Checkpoint: "ag:v1:0:1:0:0", IssuedAt: now, ExpiresAt: now.Add(time.Second), Epoch: 1, Allow: true}, nil
	}))
	send := func(id string, authenticate bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v1/trusted/tools/authorize", strings.NewReader(string(body)))
		r.Header.Set("Content-Type", "application/vnd.thinkpixel.authorization+json;profile=tg.ag.authorization/v1alpha1")
		r.Header.Set("X-Request-ID", id)
		if authenticate {
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, caller))
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := send("request-1", false); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated call = %d", w.Code)
	}
	if w := send("different-request", true); w.Code != http.StatusBadRequest {
		t.Fatalf("uncorrelated call = %d", w.Code)
	}
	w := send("request-1", true)
	var response struct {
		Outcome       string `json:"outcome"`
		RequestID     string `json:"request_id"`
		ContextDigest string `json:"context_digest"`
		Constraints   struct {
			Resources []string `json:"resources"`
		} `json:"constraints"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != 200 || calls != 1 ||
		response.Outcome != "allow" || response.RequestID != "request-1" || response.ContextDigest != contextDigest ||
		len(response.Constraints.Resources) != 1 || !strings.HasPrefix(w.Header().Get("Content-Type"), toolAuthorizationMediaType) {
		t.Fatalf("tool wire response = %d %s, error = %v", w.Code, w.Body, err)
	}
}
