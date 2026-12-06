ALTER TABLE group_folder ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;
ALTER TABLE preset ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;

-- 保留旧列表顺序，根文件夹接在已有分组之后。
WITH ranked AS (
    SELECT id, ROW_NUMBER() OVER (
        PARTITION BY type, COALESCE(folder_id, '')
        ORDER BY sort_order ASC, created_at DESC, id
    ) - 1 AS rank FROM "group"
)
UPDATE "group" SET sort_order = (SELECT rank FROM ranked WHERE ranked.id = "group".id);

WITH ranked AS (
    SELECT id, ROW_NUMBER() OVER (
        PARTITION BY COALESCE(folder_id, '') ORDER BY created_at DESC, id
    ) - 1 AS rank FROM preset
)
UPDATE preset SET sort_order = (SELECT rank FROM ranked WHERE ranked.id = preset.id);

WITH ranked AS (
    SELECT id, type, ROW_NUMBER() OVER (PARTITION BY type ORDER BY created_at, id) - 1 AS rank
    FROM group_folder
)
UPDATE group_folder SET sort_order = (
    SELECT rank + CASE WHEN ranked.type = 'preset'
      THEN (SELECT COUNT(*) FROM preset WHERE folder_id IS NULL)
      ELSE (SELECT COUNT(*) FROM "group" WHERE type = ranked.type AND folder_id IS NULL)
    END FROM ranked WHERE ranked.id = group_folder.id
);
