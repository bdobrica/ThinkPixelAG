//go:build integration

package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/application"
	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/identity"
	"github.com/bdobrica/ThinkPixelAG/internal/policy"
	"github.com/jackc/pgx/v5/pgxpool"
)

type seamPolicy func(context.Context, policy.Input) (policy.Result, error)

func (f seamPolicy) Decide(ctx context.Context, in policy.Input) (policy.Result, error) {
	return f(ctx, in)
}

func testGovernedRuntimeSeams(t *testing.T, pool *pgxpool.Pool, repo *Repositories, target, other domain.RunAdmission, now time.Time) {
	t.Helper()
	ctx := t.Context()
	workerID, otherWorkerID, gatewayID := mustNewRepositoryID(t), mustNewRepositoryID(t), mustNewRepositoryID(t)
	for _, id := range []domain.ID{workerID, otherWorkerID, gatewayID} {
		if _, err := pool.Exec(ctx, `INSERT INTO principals(id,tenant_id,external_issuer,external_subject,principal_type,created_at)
VALUES($1,$2,'test:mtls',$3,'WORKLOAD',$4)`, id.String(), target.TenantID.String(), id.String(), now); err != nil {
			t.Fatal(err)
		}
	}
	worker := identity.Principal{ID: workerID.String(), TenantID: target.TenantID.String(), Roles: []string{"trusted-workload"}, Issuer: "test:mtls"}
	gateway := identity.Principal{ID: gatewayID.String(), TenantID: target.TenantID.String(), Roles: []string{"trusted-tool-authorizer"}, Issuer: "test:mtls"}
	digest := "sha256:" + strings.Repeat("b", 64)
	evaluator := seamPolicy(func(_ context.Context, in policy.Input) (policy.Result, error) {
		allow := true
		if in.Action == "tools.authorize" {
			resources, ok := in.Resource.Attributes["resource_projection"].([]string)
			tool := in.Resource.Attributes["tool_id"]
			allow = ok && len(resources) == 1 && resources[0] == `repository:"example/project"` &&
				(tool == "github.pull.comment" || tool == "github.pull.get")
		}
		return policy.Result{Decision: policy.Decision{DecisionID: in.DecisionID, Allow: allow}, Metadata: policy.Metadata{PolicyDigest: digest, PolicyVersion: 1}}, nil
	})
	clock := &editorTestClock{at: now.Add(time.Second)}
	active := func() (string, int64, bool) { return digest, 1, true }
	service := application.GovernedWorker{Store: repo, Policy: evaluator, Clock: clock, ActivePolicy: active}
	command := application.WorkerMutation{Caller: worker, TenantID: target.TenantID, WorkerID: workerID, RunID: target.RunID,
		RequestID: mustNewRepositoryID(t).String(), Key: "test-worker-claim", Operation: "claim", RequestHash: HashIdempotencyRequest([]byte("claim-target"))}
	claimed, err := service.Mutate(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	var claim struct {
		RunID    string    `json:"run_id"`
		LeaseID  string    `json:"lease_id"`
		Fence    int64     `json:"fencing_token"`
		Expires  time.Time `json:"expires_at"`
		Envelope struct {
			Resources []json.RawMessage `json:"resources"`
		} `json:"resource_envelope"`
	}
	if err := json.Unmarshal(claimed.Body, &claim); err != nil || claim.RunID != target.RunID.String() ||
		len(claim.Envelope.Resources) == 0 || claim.Expires.After(*target.DeadlineAt) {
		t.Fatalf("claim = %s, error = %v", claimed.Body, err)
	}
	if observed, err := repo.WorkerRunAuthority(ctx, target.TenantID, other.RunID); err != nil || !observed.Lease.LeaseID.IsZero() {
		t.Fatalf("unrelated Run lease = %+v, error = %v", observed.Lease, err)
	}
	if replay, err := service.Mutate(ctx, command); err != nil || !bytes.Equal(claimed.Body, replay.Body) {
		t.Fatalf("claim replay = %s, error = %v", replay.Body, err)
	}
	changed := command
	changed.RunID, changed.RequestHash = other.RunID, HashIdempotencyRequest([]byte("claim-other"))
	if _, err := service.Mutate(ctx, changed); domain.ErrorCodeOf(err) != domain.CodeConflict {
		t.Fatalf("changed request must conflict: %v", err)
	}
	command.Operation, command.Key = "start", "test-worker-start"
	command.LeaseID, err = domain.ParseID(claim.LeaseID)
	if err != nil {
		t.Fatal(err)
	}
	command.Fence = claim.Fence
	foreign := command
	foreign.WorkerID, foreign.Caller.ID = otherWorkerID, otherWorkerID.String()
	if _, err := service.Mutate(ctx, foreign); domain.ErrorCodeOf(err) != domain.CodeConflict {
		t.Fatalf("different authenticated worker must fail: %v", err)
	}
	if _, err := service.Mutate(ctx, command); err != nil {
		t.Fatal(err)
	}
	clock.at = clock.at.Add(time.Second)
	command.Operation, command.Key = "heartbeat", "test-worker-heartbeat"
	renewed, err := service.Mutate(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	var heartbeat struct {
		Expires time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(renewed.Body, &heartbeat); err != nil || !heartbeat.Expires.After(claim.Expires) || heartbeat.Expires.After(*target.DeadlineAt) {
		t.Fatalf("heartbeat = %s, error = %v", renewed.Body, err)
	}
	if replay, err := service.Mutate(ctx, command); err != nil || !bytes.Equal(renewed.Body, replay.Body) {
		t.Fatalf("heartbeat replay = %s, error = %v", replay.Body, err)
	}
	tg := application.ToolAuthorization{Store: repo, Policy: evaluator, Clock: clock, Profile: "stable", ActivePolicy: active}
	invocation := application.ToolAuthorizationRequest{Caller: gateway, ContextDigest: digest, TenantID: target.TenantID, RunID: target.RunID,
		Subject: target.RequestedBy.String(), AgentID: target.AgentID.String(), AgentVersion: target.AgentVersionDigest, WorkloadID: workerID.String(),
		ToolID: "github.pull.comment", ToolVersion: "1.0.0", Operation: "pull.comment", PolicyProfile: "stable", PolicyVersion: "1",
		Resources: []string{`repository:"example/project"`}, Actions: []string{"pull.comment"}, ApprovalMode: "policy", Deadline: time.Second,
		RequestID: mustNewRepositoryID(t).String()}
	allowed, err := tg.Authorize(ctx, invocation)
	if err != nil || !allowed.Allow || allowed.Reason != "allowed" {
		t.Fatalf("tool decision = %+v, error = %v", allowed, err)
	}
	read := invocation
	read.ToolID, read.Operation, read.Actions = "github.pull.get", "pull.get", []string{"pull.get"}
	read.Risk, read.SideEffect, read.Deadline = "read", "false", 30*time.Second
	write := invocation
	write.Risk, write.SideEffect, write.Deadline = "bounded_write", "true", 30*time.Second
	declaredSideEffect := read
	declaredSideEffect.SideEffect = "true"
	for _, test := range []struct {
		name          string
		invocation    application.ToolAuthorizationRequest
		configuredTTL time.Duration
		expectedTTL   time.Duration
	}{
		{"default read", read, 0, 5 * time.Second},
		{"configured read", read, 25 * time.Second, 25 * time.Second},
		{"configured write", write, 25 * time.Second, 5 * time.Second},
		{"read with declared side effect", declaredSideEffect, 25 * time.Second, 5 * time.Second},
		{"short caller deadline", invocation, 25 * time.Second, time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			authorizer := tg
			authorizer.ReadDecisionTTL = test.configuredTTL
			request := test.invocation
			request.RequestID = mustNewRepositoryID(t).String()
			decision, err := authorizer.Authorize(ctx, request)
			if err != nil || !decision.Allow || decision.ExpiresAt.Sub(decision.IssuedAt) != test.expectedTTL {
				t.Fatalf("tool decision = %+v, want TTL %s, error = %v", decision, test.expectedTTL, err)
			}
		})
	}
	denied := invocation
	denied.Resources = []string{`repository:"example/elsewhere"`}
	if decision, err := tg.Authorize(ctx, denied); err != nil || decision.Allow || decision.Reason != "policy_denied" {
		t.Fatalf("unapproved projection = %+v, error = %v", decision, err)
	}
	var recorded int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events a JOIN outbox_messages o USING (tenant_id,id) WHERE a.tenant_id=$1 AND a.id=$2 AND a.action='tools.authorize' AND o.event_type='tools.authorization.decided'`, target.TenantID.String(), allowed.ID).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("tool audit records = %d, error = %v", recorded, err)
	}
	tenantRepo, err := repo.ForTenant(target.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tenantRepo.CreateRevocation(ctx, domain.Revocation{
		ID: mustNewRepositoryID(t), TenantID: &target.TenantID, ActorPrincipalID: target.RequestedBy,
		Scope: domain.RevocationToolID, Target: invocation.ToolID, ReasonCode: "security.compromise",
		EffectiveAt: clock.at, CreatedAt: clock.at,
	}, revEvidence(t))
	if err != nil {
		t.Fatal(err)
	}
	if decision, err := tg.Authorize(ctx, invocation); err != nil || decision.Allow || decision.Reason != "revoked" || decision.Epoch <= allowed.Epoch {
		t.Fatalf("revoked tool decision = %+v, error = %v", decision, err)
	}
	command.Operation, command.Key = "complete", "test-worker-complete"
	completed, err := service.Mutate(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := service.Mutate(ctx, command); err != nil || !bytes.Equal(completed.Body, replay.Body) {
		t.Fatalf("terminal replay = %s, error = %v", replay.Body, err)
	}
	if decision, err := tg.Authorize(ctx, invocation); err != nil || decision.Allow || decision.Reason != "run_inactive" {
		t.Fatalf("terminal Run tool decision = %+v, error = %v", decision, err)
	}
	command.RunID, command.Operation, command.Key = other.RunID, "claim", "test-worker-other-claim"
	if _, err := service.Mutate(ctx, command); err != nil {
		t.Fatal(err)
	}
	owned, err := repo.WorkerRunAuthority(ctx, target.TenantID, other.RunID)
	if err != nil {
		t.Fatal(err)
	}
	command.Operation, command.Key, command.LeaseID, command.Fence = "start", "test-worker-other-start", owned.Lease.LeaseID, owned.Lease.FencingToken
	if _, err := service.Mutate(ctx, command); err != nil {
		t.Fatal(err)
	}
	command.Operation, command.Key = "fail", "test-worker-other-fail"
	if _, err := service.Mutate(ctx, command); err != nil {
		t.Fatal(err)
	}
	failed, err := repo.WorkerRunAuthority(ctx, target.TenantID, other.RunID)
	if err != nil || failed.Run.State != domain.RunFailed {
		t.Fatalf("failed Run = %+v, error = %v", failed.Run, err)
	}

}
