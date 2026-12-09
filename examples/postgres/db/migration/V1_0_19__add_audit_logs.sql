-- 操作の記録を残せるようにします。

CREATE TABLE audit_logs (
    id bigint PRIMARY KEY,
    tenant_id bigint NOT NULL,
    actor text NOT NULL,
    action text NOT NULL,
    target_type text NOT NULL,
    target_id bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE audit_logs IS '操作の記録';

ALTER TABLE contacts RENAME COLUMN tel TO phone;
ALTER TABLE contacts ADD CONSTRAINT ck_contacts_phone CHECK (phone ~ '^[0-9-]+$');

ALTER TABLE customers ADD COLUMN note text;
