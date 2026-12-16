-- 注文から請求書を発行できるようにします。旧方式の legacy_bills は使われなくなったため削除します。

CREATE TABLE invoices (
    id bigint,
    invoice_no varchar(50) NOT NULL,
    customer_id bigint NOT NULL,
    issued_on date NOT NULL,
    total_amount bigint NOT NULL,
    status text NOT NULL,
    CONSTRAINT pk_invoices PRIMARY KEY (id),
    CONSTRAINT uq_invoices_invoice_no UNIQUE (invoice_no),
    CONSTRAINT fk_invoices_customer_id FOREIGN KEY (customer_id) REFERENCES customers (id)
) COMMENT = '請求書';
CREATE INDEX ix_invoices_customer_id ON invoices (customer_id);

ALTER TABLE orders MODIFY amount bigint NOT NULL;
ALTER TABLE orders ADD COLUMN invoiced_at datetime;
CREATE INDEX ix_orders_invoiced_at ON orders (invoiced_at);

DROP TABLE legacy_bills;
