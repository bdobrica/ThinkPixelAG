package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/identity"
	"github.com/bdobrica/ThinkPixelAG/internal/policy"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
)

type fakeToolApprovalStore struct {
	state    ports.WorkerRunAuthority
	snapshot ports.RevocationSnapshot
	approval *ports.ToolApproval
	consumed bool
	recorded []ports.ToolAuthorizationEvidence
}

func (f *fakeToolApprovalStore) WorkerRunAuthority(context.Context, domain.ID, domain.ID) (ports.WorkerRunAuthority, error) {
	return f.state, nil
}
func (f *fakeToolApprovalStore) RevocationSnapshot(context.Context, domain.ID, time.Time) (ports.RevocationSnapshot, error) {
	return f.snapshot, nil
}
func (f *fakeToolApprovalStore) RecordToolAuthorization(_ context.Context, e ports.ToolAuthorizationEvidence) error {
	f.recorded = append(f.recorded, e)
	return nil
}
func (f *fakeToolApprovalStore) CreateOrGetToolApproval(_ context.Context, c ports.ToolApprovalCreate) (ports.ToolApproval, bool, error) {
	if f.approval != nil {
		return *f.approval, false, nil
	}
	rec := ports.ToolApproval{
		ID: c.ID, TenantID: c.TenantID, RunID: c.RunID, InvocationID: c.InvocationID,
		AgentID: c.AgentID, AgentVersion: c.AgentVersion, ToolID: c.ToolID, ToolVersion: c.ToolVersion,
		Operation: c.Operation, ConnectorType: c.ConnectorType, ResourceProjection: c.ResourceProjection,
		ArgumentDigest: c.ArgumentDigest, ResourceDigest: c.ResourceDigest, ReviewSummary: c.ReviewSummary,
		Status: ports.ToolApprovalPending, ExpiresAt: c.ExpiresAt, CreatedAt: c.CreatedAt,
	}
	f.approval = &rec
	return rec, true, nil
}
func (f *fakeToolApprovalStore) ConsumeToolApproval(_ context.Context, c ports.ToolApprovalConsume) (bool, ports.ToolApprovalStatus, ports.ToolApproval, error) {
	if f.approval == nil || f.approval.ID != c.ApprovalID {
		return false, "", ports.ToolApproval{}, domain.NewError(domain.CodeNotFound, "not found")
	}
	if f.consumed {
		return false, ports.ToolApprovalConsumed, *f.approval, nil
	}
	if f.approval.Status == ports.ToolApprovalApproved {
		f.consumed = true
		f.approval.Status = ports.ToolApprovalConsumed
		return true, ports.ToolApprovalConsumed, *f.approval, nil
	}
	return false, f.approval.Status, *f.approval, nil
}

type fakeEval func(context.Context, policy.Input) (policy.Result, error)

func (fn fakeEval) Decide(ctx context.Context, in policy.Input) (policy.Result, error) {
	return fn(ctx, in)
}

type approvalTestClock struct{ t time.Time }

func (c approvalTestClock) Now() time.Time { return c.t }

func TestToolAuthorizationInteractiveApprovalLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC)
	tenantID, _ := domain.NewID()
	runID, _ := domain.NewID()
	agentID, _ := domain.NewID()
	workerID, _ := domain.NewID()
	callerID, _ := domain.NewID()
	gatewayID, _ := domain.NewID()
	leaseID, _ := domain.NewID()
	digest := strings.Repeat("a", 64)
	deadline := now.Add(5 * time.Minute)

	store := &fakeToolApprovalStore{
		state: ports.WorkerRunAuthority{
			RunAccessRecord: ports.RunAccessRecord{
				Run: domain.Run{
					ID: runID, TenantID: tenantID, AgentID: agentID, VersionDigest: "sha256:" + digest,
					RequestedBy: callerID, State: domain.RunRunning, StateVersion: 2, DeadlineAt: &deadline,
				},
			},
			Lease: domain.RunLease{
				RunID: runID, TenantID: tenantID, LeaseID: leaseID, WorkerID: workerID,
				FencingToken: 1, ExpiresAt: now.Add(time.Minute),
			},
		},
		snapshot: ports.RevocationSnapshot{Sequence: 1},
	}

	svc := ToolAuthorization{
		Store: store,
		Policy: fakeEval(func(_ context.Context, in policy.Input) (policy.Result, error) {
			return policy.Result{
				Decision: policy.Decision{Allow: false, ReasonCodes: []string{"approval.required"}},
				Metadata: policy.Metadata{PolicyDigest: "sha256:" + digest, PolicyVersion: 7},
			}, nil
		}),
		Clock:        approvalTestClock{now},
		Profile:      "stable",
		ActivePolicy: func() (string, int64, bool) { return "sha256:" + digest, 7, true },
	}

	req := ToolAuthorizationRequest{
		Caller:          identity.Principal{ID: gatewayID.String(), TenantID: tenantID.String(), Roles: []string{"trusted-tool-authorizer"}},
		RequestID:       "inv-001",
		ContextDigest:   "sha256:" + digest,
		TenantID:        tenantID,
		RunID:           runID,
		Subject:         callerID.String(),
		AgentID:         agentID.String(),
		AgentVersion:    "sha256:" + digest,
		WorkloadID:      workerID.String(),
		ToolID:          "github.pull.comment",
		ToolVersion:     "1.0.1",
		Risk:            "bounded_write",
		SideEffect:      "true",
		ApprovalMode:    "policy",
		RetryMode:       "non_retryable",
		ArgumentProfile: "tg-cjson-v1",
		ArgumentDigest:  digest,
		ResourceDigest:  digest,
		Resources:       []string{`pull_number:1`, `repository:"bdobrica/scratch"`},
		Actions:         []string{"pull.comment"},
		Operation:       "pull.comment",
		ConnectorType:   "github",
		PolicyProfile:   "stable",
		PolicyVersion:   "current",
		Deadline:        25 * time.Second,
		ReviewSummary:   json.RawMessage(`{"repository":"bdobrica/scratch","pull_number":1,"body":"LGTM"}`),
	}

	// 1. First call creates pending approval.
	d1, err := svc.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("first Authorize failed: %v", err)
	}
	if d1.Allow || d1.Reason != "approval_required" || d1.ApprovalID == "" {
		t.Fatalf("unexpected first decision: %+v", d1)
	}

	// 2. Poll while pending returns approval_pending.
	req.ApprovalID = d1.ApprovalID
	d2, err := svc.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("pending poll failed: %v", err)
	}
	if d2.Allow || d2.Reason != "approval_pending" {
		t.Fatalf("unexpected pending decision: %+v", d2)
	}

	// 3. Human approves -> next call consumes atomically and allows.
	store.approval.Status = ports.ToolApprovalApproved
	d3, err := svc.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("approved consume failed: %v", err)
	}
	if !d3.Allow || d3.Reason != "approval_granted" {
		t.Fatalf("unexpected approved decision: %+v", d3)
	}

	// 4. Replay of already-consumed approval must be denied.
	d4, err := svc.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("replay check failed: %v", err)
	}
	if d4.Allow || d4.Reason != "approval_invalid" {
		t.Fatalf("replay must be denied as approval_invalid, got: %+v", d4)
	}
}
