package httpserver

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/bdobrica/ThinkPixelAG/internal/adapters/oidc"
	"github.com/bdobrica/ThinkPixelAG/internal/application"
	"github.com/bdobrica/ThinkPixelAG/internal/domain"
	"github.com/bdobrica/ThinkPixelAG/internal/ports"
)

func ToolApprovalsHandler(v oidc.Verifier, service *application.ToolApprovalService) http.Handler {
	return AuthenticateBearer(v, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := PrincipalFromContext(r.Context())
		if !ok {
			WriteError(w, r, domain.NewError(domain.CodeUnauthenticated, "authentication required"))
			return
		}
		tenantID, tErr := domain.ParseID(principal.TenantID)
		principalID, pErr := domain.ParseID(principal.ID)
		if tErr != nil || pErr != nil {
			WriteError(w, r, domain.NewError(domain.CodeUnauthenticated, "authenticated principal identifier is invalid"))
			return
		}
		reqID, _ := domain.NewID()
		if parsed, err := domain.ParseID(requestIDFromContext(r.Context())); err == nil {
			reqID = parsed
		}
		caller := application.ToolApprovalCaller{
			TenantID:    tenantID,
			PrincipalID: principalID,
			RequestID:   reqID,
			Issuer:      principal.Issuer,
			Roles:       principal.Roles,
		}

		approvalIDStr := r.PathValue("approval_id")
		switch {
		case r.Method == http.MethodGet && approvalIDStr == "":
			filter := ports.ToolApprovalFilter{Limit: 50}
			if rawStatus := strings.TrimSpace(r.URL.Query().Get("status")); rawStatus != "" {
				switch ports.ToolApprovalStatus(strings.ToLower(rawStatus)) {
				case ports.ToolApprovalPending, ports.ToolApprovalApproved, ports.ToolApprovalRejected, ports.ToolApprovalExpired, ports.ToolApprovalConsumed:
					filter.Status = ports.ToolApprovalStatus(strings.ToLower(rawStatus))
				default:
					WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "invalid approval status filter"))
					return
				}
			}
			if rawRun := strings.TrimSpace(r.URL.Query().Get("run_id")); rawRun != "" {
				runID, err := domain.ParseID(rawRun)
				if err != nil {
					WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "invalid run_id filter"))
					return
				}
				filter.RunID = &runID
			}
			if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
				limit, err := strconv.Atoi(rawLimit)
				if err != nil || limit < 1 || limit > 100 {
					WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "invalid limit"))
					return
				}
				filter.Limit = limit
			}
			items, err := service.List(r.Context(), caller, filter)
			if err != nil {
				WriteError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"items": items})

		case r.Method == http.MethodGet && approvalIDStr != "":
			approvalID, err := domain.ParseID(approvalIDStr)
			if err != nil {
				WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "invalid approval_id"))
				return
			}
			item, err := service.Get(r.Context(), caller, approvalID)
			if err != nil {
				WriteError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, item)

		case r.Method == http.MethodPost && approvalIDStr != "":
			approvalID, err := domain.ParseID(approvalIDStr)
			if err != nil {
				WriteError(w, r, domain.NewError(domain.CodeInvalidArgument, "invalid approval_id"))
				return
			}
			var body struct {
				Decision string `json:"decision"`
				Reason   string `json:"reason"`
			}
			if err := DecodeJSON(r, &body); err != nil {
				WriteError(w, r, err)
				return
			}
			item, err := service.Decide(r.Context(), caller, approvalID, body.Decision, body.Reason)
			if err != nil {
				WriteError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, item)

		default:
			WriteError(w, r, domain.NewError(domain.CodeNotFound, "not found"))
		}
	}))
}
