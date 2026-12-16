-- 注文から明細を引くための索引を足します。

CREATE INDEX ix_order_items_order_id ON order_items (order_id);
