-- 商品の分類名を新しい呼び方にそろえます。

UPDATE categories SET name = CASE id
    WHEN 1 THEN '食料品'
    WHEN 2 THEN '生活用品'
    WHEN 3 THEN '家電製品'
    WHEN 4 THEN '文房具'
END
WHERE id IN (1, 2, 3, 4);
