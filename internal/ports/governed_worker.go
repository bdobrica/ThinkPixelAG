package ports

import (
	"context"
	"encoding/json"
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
)

type WorkerEnvelopeResource struct {
	Name    string `json:"name"`
	Unit    string `json:"unit"`
	Granted string `json:"granted"`
}

type WorkerGrant struct {
	EnvelopeID          string                   `json:"envelope_id"`
	EnvelopeVersion     int64                    `json:"envelope_version"`
	Resources           []WorkerEnvelopeResource `json:"resources"`
	ResolvedConstraints json.RawMessage          `json:"resolved_constraints"`
	ImageDigest         string                   `json:"image_digest"`
	ApprovalID          string                   `json:"approval_id"`
	PolicyDigest        string                   `json:"policy_digest"`
	PolicyVersion       int64                    `json:"policy_version"`
	PolicyDecisionID    string                   `json:"policy_decision_id"`
}

type WorkerRunAuthority struct {
	RunAccessRecord
	Lease                  domain.RunLease
	AdmissionPolicyDigest  string
	AdmissionPolicyVersion int64
}

type WorkerAuthorityReader interface {
	WorkerRunAuthority(context.Context, domain.ID, domain.ID) (WorkerRunAuthority, error)
}

type WorkerMutationRepository interface {
	RunWorkerRepository
	RevocationAuthority
	WorkerAuthorityReader
	LockWorkerRun(context.Context, domain.ID, domain.ID) error
	ClaimTargetRun(context.Context, domain.ID, domain.ID, domain.ID, domain.ID, time.Time, time.Time) (domain.RunLease, error)
	WorkerGrant(context.Context, domain.ID, domain.ID) (WorkerGrant, error)
}

type WorkerMutationStore interface {
	WorkerAuthorityReader
	WithWorkerReplay(context.Context, domain.ID, IdempotencyRequest, time.Time, func(WorkerMutationRepository) (IdempotencyResponse, error)) (IdempotencyResponse, error)
}
