package ports

import (
	"time"

	"github.com/bdobrica/ThinkPixelAG/internal/domain"
)

type ToolAuthorizationEvidence struct {
	ID, TenantID, PrincipalID, RunID              domain.ID
	RequestID, Reason, PolicyDigest               string
	ContextDigest, ArgumentDigest, ResourceDigest string
	PolicyVersion                                 int64
	Allow                                         bool
	At                                            time.Time
}
