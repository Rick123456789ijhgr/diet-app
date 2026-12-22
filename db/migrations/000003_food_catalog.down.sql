REVOKE SELECT ON ai_food_items_v1, ai_food_aliases_v1 FROM ai_reader;
REVOKE USAGE ON SCHEMA public FROM ai_reader;
DROP VIEW ai_food_aliases_v1;
DROP VIEW ai_food_items_v1;
DROP TABLE food_aliases;
DROP TABLE foods;

-- 角色是整個 PostgreSQL 共用的：其他資料庫仍有授權時保留，只在這裡撤銷。
DO $$
BEGIN
    DROP ROLE IF EXISTS ai_reader;
EXCEPTION
    WHEN dependent_objects_still_exist THEN
        RAISE NOTICE 'ai_reader 在其他資料庫仍有授權，保留角色';
END
$$;
