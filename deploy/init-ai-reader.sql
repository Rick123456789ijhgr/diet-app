-- 建立或更新 Python 唯讀登入帳號並加入 ai_reader 群組角色（模組三 Phase 2，M3-D5）。
-- 可重複執行：帳號不存在時建立，已存在時更新密碼並確保連線與群組授權。
-- 執行前須先以 set_config 設定 app.ai_user 與 app.ai_password（見 init-ai-reader.sh）。
DO $$
DECLARE
    u text := current_setting('app.ai_user', true);
    p text := current_setting('app.ai_password', true);
BEGIN
    IF u IS NULL OR u = '' OR p IS NULL OR p = '' THEN
        RAISE EXCEPTION 'app.ai_user 與 app.ai_password 不可為空';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = u) THEN
        EXECUTE format('CREATE ROLE %I LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD %L', u, p);
    ELSE
        EXECUTE format('ALTER ROLE %I LOGIN INHERIT PASSWORD %L', u, p);
    END IF;
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO %I', current_database(), u);
    EXECUTE format('GRANT ai_reader TO %I', u);
END
$$;
