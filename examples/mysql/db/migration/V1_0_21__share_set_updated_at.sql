-- 更新日時を自動で入れる関数を共通にします。

-- MySQL には CREATE OR REPLACE FUNCTION が無いので、消してから作り直します。
DROP FUNCTION set_updated_at;
CREATE FUNCTION set_updated_at(old_at datetime, new_at datetime) RETURNS datetime
    NO SQL
    RETURN IF(new_at <=> old_at, CURRENT_TIMESTAMP, new_at);

ALTER TABLE orders MODIFY status text NOT NULL COMMENT '注文の状態(draft / placed / cancelled)';

ALTER TABLE orders ADD COLUMN billing_ref text;
