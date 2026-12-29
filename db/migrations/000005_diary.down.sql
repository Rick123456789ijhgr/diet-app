REVOKE SELECT ON ai_portion_observations_v1 FROM ai_reader;
DROP VIEW IF EXISTS ai_portion_observations_v1;
DROP TABLE IF EXISTS meal_entry_items;
DROP TABLE IF EXISTS meal_entries;
DROP INDEX IF EXISTS sessions_user_id_idx;
DROP INDEX IF EXISTS jobs_status_created_idx;
DROP INDEX IF EXISTS jobs_user_created_idx;
ALTER TABLE jobs DROP COLUMN IF EXISTS user_id;
