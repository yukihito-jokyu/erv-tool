-- 更新日時を自動で入れる関数を共通にします。

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.updated_at IS NOT DISTINCT FROM OLD.updated_at THEN
        NEW.updated_at := now();
    END IF;
    RETURN NEW;
END;
$$;

COMMENT ON COLUMN orders.status IS '注文の状態(draft / placed / cancelled)';

ALTER TABLE orders ADD COLUMN billing_ref text;
