#!/bin/sh
# 建立或更新 Python 唯讀登入帳號並加入 ai_reader 群組角色（模組三 Phase 2）。
# 密碼由環境變數傳入，不寫在 migration 裡（docs/tasks/m3-product-db.md 第 10 節 M3-D5）。
# 用法：由 deploy/docker-compose.yml 的 init-ai-reader 服務執行，或在部署主機設定
# DATABASE_URL、AI_DB_USER、AI_DB_PASSWORD 後手動執行。
set -eu

: "${DATABASE_URL:?必須設定 DATABASE_URL（管理員連線字串）}"
: "${AI_DB_USER:?必須設定 AI_DB_USER（Python 唯讀帳號）}"
: "${AI_DB_PASSWORD:?必須設定 AI_DB_PASSWORD（Python 唯讀密碼）}"

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)

{
  printf '%s\n' \
    "SELECT set_config('app.ai_user', :'ai_user', false);" \
    "SELECT set_config('app.ai_password', :'ai_password', false);"
  cat "$SCRIPT_DIR/init-ai-reader.sql"
} | psql "$DATABASE_URL" -v ON_ERROR_STOP=1 \
  -v ai_user="$AI_DB_USER" \
  -v ai_password="$AI_DB_PASSWORD"
