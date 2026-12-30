CREATE TABLE tool_approval_requests (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    run_id uuid NOT NULL,
    invocation_id text NOT NULL CHECK (btrim(invocation_id) <> ''),
    agent_id uuid NOT NULL,
    agent_version text NOT NULL CHECK (btrim(agent_version) <> ''),
    tool_id text NOT NULL CHECK (btrim(tool_id) <> ''),
    tool_version text NOT NULL CHECK (btrim(tool_version) <> ''),
    operation text NOT NULL CHECK (btrim(operation) <> ''),
    connector_type text NOT NULL CHECK (btrim(connector_type) <> ''),
    resource_projection jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(resource_projection) = 'array'),
    argument_digest text NOT NULL CHECK (btrim(argument_digest) <> ''),
    resource_digest text NOT NULL CHECK (btrim(resource_digest) <> ''),
    review_summary jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(review_summary) = 'object' AND octet_length(review_summary::text) <= 16384),
    requested_by_workload_id uuid NOT NULL,
    run_requested_by uuid NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, run_id, invocation_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, id),
    CHECK (expires_at > created_at)
);

CREATE INDEX tool_approval_requests_tenant_created_idx
    ON tool_approval_requests (tenant_id, created_at DESC, id);

CREATE INDEX tool_approval_requests_tenant_run_idx
    ON tool_approval_requests (tenant_id, run_id, created_at DESC, id);

CREATE TABLE tool_approval_decisions (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    approval_id uuid NOT NULL,
    decision text NOT NULL CHECK (decision IN ('APPROVED', 'REJECTED')),
    reason text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 1024),
    decided_by uuid NOT NULL,
    decided_at timestamptz NOT NULL,
    UNIQUE (tenant_id, approval_id),
    FOREIGN KEY (tenant_id, approval_id) REFERENCES tool_approval_requests (tenant_id, id),
    FOREIGN KEY (tenant_id, decided_by) REFERENCES principals (tenant_id, id)
);

CREATE TABLE tool_approval_consumptions (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    approval_id uuid NOT NULL,
    decision_id uuid NOT NULL,
    consumed_at timestamptz NOT NULL,
    UNIQUE (tenant_id, approval_id),
    FOREIGN KEY (tenant_id, approval_id) REFERENCES tool_approval_requests (tenant_id, id)
);
