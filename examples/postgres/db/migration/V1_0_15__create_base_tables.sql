-- 取引先・注文・商品を扱う土台のテーブルを作ります。

CREATE TABLE tenants (
    id bigint PRIMARY KEY,
    name text NOT NULL
);

CREATE TABLE customers (
    id bigint PRIMARY KEY,
    tenant_id bigint NOT NULL,
    code text NOT NULL,
    name varchar(100) NOT NULL,
    email text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE customers IS '取引先';

CREATE TABLE contacts (
    id bigint PRIMARY KEY,
    customer_id bigint NOT NULL,
    name text NOT NULL,
    email text,
    tel text,
    created_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE contacts IS '取引先の担当者';

CREATE TABLE orders (
    id bigint PRIMARY KEY,
    customer_id bigint NOT NULL CONSTRAINT fk_orders_customer_id REFERENCES customers (id),
    status text NOT NULL,
    amount integer NOT NULL,
    ordered_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE orders IS '注文';
COMMENT ON COLUMN orders.status IS '注文の状態';

CREATE TABLE order_items (
    id bigint PRIMARY KEY,
    order_id bigint NOT NULL,
    product_id bigint NOT NULL,
    quantity integer NOT NULL,
    unit_price integer NOT NULL
);
COMMENT ON TABLE order_items IS '注文の明細';

CREATE TABLE legacy_bills (
    id bigint PRIMARY KEY,
    customer_id bigint NOT NULL CONSTRAINT fk_legacy_bills_customer_id REFERENCES customers (id),
    amount integer NOT NULL
);
COMMENT ON TABLE legacy_bills IS '旧請求(廃止)';

CREATE TABLE products (
    id bigint PRIMARY KEY,
    category_id bigint NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    price integer NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE products IS '商品';

CREATE TABLE categories (
    id bigint PRIMARY KEY,
    name text NOT NULL,
    sort_order integer NOT NULL
);
COMMENT ON TABLE categories IS '商品の分類';

ALTER TABLE products ADD CONSTRAINT fk_products_category_id
    FOREIGN KEY (category_id) REFERENCES categories (id);

CREATE TABLE tmp_imports (
    id bigint PRIMARY KEY,
    payload text NOT NULL,
    imported_at timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_customers_set_updated_at
    BEFORE UPDATE ON customers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER trg_orders_set_updated_at
    BEFORE UPDATE ON orders
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER trg_products_set_updated_at
    BEFORE UPDATE ON products
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
