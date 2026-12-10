-- 取引先の名前の長さの上限をなくします。

-- MODIFY は書かなかった属性を外すので、NOT NULL も書きます。
ALTER TABLE customers MODIFY name text NOT NULL;
