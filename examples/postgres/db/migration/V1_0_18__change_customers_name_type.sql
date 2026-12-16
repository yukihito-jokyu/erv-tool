-- 取引先の名前の長さの上限をなくします。

ALTER TABLE customers ALTER COLUMN name TYPE text;
