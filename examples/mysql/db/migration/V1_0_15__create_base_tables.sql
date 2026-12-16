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
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
) COMMENT = '取引先';

CREATE TABLE contacts (
    id bigint PRIMARY KEY,
    customer_id bigint NOT NULL,
    name text NOT NULL,
    email text,
    tel text,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
) COMMENT = '取引先の担当者';

CREATE TABLE orders (
    id bigint PRIMARY KEY,
    customer_id bigint,
    status text NOT NULL COMMENT '注文の状態',
    amount int NOT NULL,
    ordered_at datetime NOT NULL,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT fk_orders_customer_id FOREIGN KEY (customer_id) REFERENCES customers (id)
) COMMENT = '注文';

CREATE TABLE order_items (
    id bigint PRIMARY KEY,
    order_id bigint NOT NULL,
    product_id bigint NOT NULL,
    quantity int NOT NULL,
    unit_price int NOT NULL
) COMMENT = '注文の明細';

CREATE TABLE legacy_bills (
    id bigint PRIMARY KEY,
    customer_id bigint NOT NULL,
    amount int NOT NULL,
    CONSTRAINT fk_legacy_bills_customer_id FOREIGN KEY (customer_id) REFERENCES customers (id)
) COMMENT = '旧請求(廃止)';

CREATE TABLE products (
    id bigint PRIMARY KEY,
    category_id bigint NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    price int NOT NULL,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
) COMMENT = '商品';

CREATE TABLE categories (
    id bigint PRIMARY KEY,
    name text NOT NULL,
    sort_order int NOT NULL
) COMMENT = '商品の分類';

ALTER TABLE products ADD CONSTRAINT fk_products_category_id
    FOREIGN KEY (category_id) REFERENCES categories (id);

CREATE TABLE tmp_imports (
    id bigint PRIMARY KEY,
    payload text NOT NULL,
    imported_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- MySQL のトリガーは関数を呼んで行を返せないので、更新日時を返す関数を作り、トリガーから呼びます。
CREATE FUNCTION set_updated_at(old_at datetime, new_at datetime) RETURNS datetime
    NO SQL
    RETURN CURRENT_TIMESTAMP;

CREATE TRIGGER trg_customers_set_updated_at
    BEFORE UPDATE ON customers
    FOR EACH ROW SET NEW.updated_at = set_updated_at(OLD.updated_at, NEW.updated_at);

CREATE TRIGGER trg_orders_set_updated_at
    BEFORE UPDATE ON orders
    FOR EACH ROW SET NEW.updated_at = set_updated_at(OLD.updated_at, NEW.updated_at);

CREATE TRIGGER trg_products_set_updated_at
    BEFORE UPDATE ON products
    FOR EACH ROW SET NEW.updated_at = set_updated_at(OLD.updated_at, NEW.updated_at);
