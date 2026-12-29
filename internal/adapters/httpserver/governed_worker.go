package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/bdobrica/ThinkPixelAG/internal/application"
	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
)

type WorkerMutationApplication interface {
	Mutate(context.Context, application.WorkerMutation) (ports.IdempotencyResponse, error)
}

func GovernedWorkerHandler(service WorkerMutationApplication) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, ok := PrincipalFromContext(r.Context())
		tenant, tenantErr := domain.ParseID(caller.TenantID)
		worker, workerErr := domain.ParseID(caller.ID)
		if !ok || tenantErr != nil || workerErr != nil {
			WriteError(w, r, domain.NewError(domain.CodeUnauthenticated, "verified worker identity is required"))
			return
		}
		run, err := domain.ParseID(r.PathValue("run_id"))
		if err != nil {
			WriteError(w, r, domain.NewError(domain.CodeNotFound, "run not found"))
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if len(r.Header.Values("Idempotency-Key")) != 1 || !idempotencyKeyPattern.MatchString(key) {
			WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "a valid Idempotency-Key is required"))
			return
		}
		operation := r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:]
		command := application.WorkerMutation{Caller: caller, TenantID: tenant, WorkerID: worker, RunID: run, RequestID: requestIDFromContext(r.Context()), Operation: operation, Key: key}
		if operation == "claim" {
			var body *struct{}
			if err := DecodeJSON(r, &body); err != nil || body == nil {
				WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "claim requires an empty JSON object"))
				return
			}
		} else {
			var body struct {
				LeaseID string `json:"lease_id"`
				Fence   int64  `json:"fencing_token"`
			}
			if err := DecodeJSON(r, &body); err != nil {
				WriteError(w, r, err)
				return
			}
			command.LeaseID, err = domain.ParseID(body.LeaseID)
			if err != nil || body.Fence < 1 {
				WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "a valid lease ID and fencing token are required"))
				return
			}
			command.Fence = body.Fence
		}
		normalized, _ := json.Marshal([]any{run.String(), command.LeaseID.String(), command.Fence})
		command.RequestHash = hashRequest(normalized)
		response, err := service.Mutate(r.Context(), command)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		replayRunResponse(w, r, &response)
	})
}
