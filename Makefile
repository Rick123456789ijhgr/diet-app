.PHONY: up down db-up setup setup-paddle test lint gen test-api test-ai test-web lint-api lint-ai lint-web workbench workbench-dev e1-synthetic

# Windows（PowerShell／cmd 下由 cmd.exe 執行）與 Linux／macOS（sh）共用：
# 指令只用兩邊都支援的語法，含斜線的執行檔路徑一律加引號。
ifeq ($(OS),Windows_NT)
VENV_BIN := .venv/Scripts
else
VENV_BIN := .venv/bin
endif

# ai/ 下有虛擬環境就用它（不必先 activate），否則用 PATH 上的 python（例如 CI）。
ifneq ($(wildcard ai/$(VENV_BIN)/python*),)
AI_PY := "$(VENV_BIN)/python"
else
AI_PY := python
endif

ifeq ($(OS),Windows_NT)
# cmd 沒有 test -z，改用 Python 檢查 gofmt 輸出是否為空
GOFMT_CHECK := python -c "import subprocess,sys;o=subprocess.run(['gofmt','-l','.'],capture_output=True,text=True).stdout;print(o,end='');sys.exit(bool(o.strip()))"
else
GOFMT_CHECK := test -z "$$(gofmt -l .)"
endif

up:
	docker compose -f deploy/docker-compose.yml --env-file .env up -d --build

down:
	docker compose -f deploy/docker-compose.yml --env-file .env down

# 只啟動 Postgres、MinIO、套用 migration 並建立 Python 唯讀帳號（工作台的冷啟動上傳與模組三需要；Go 與 Python 由 make workbench 啟動）
db-up:
	docker compose -f deploy/docker-compose.yml --env-file .env up -d db minio migrate init-ai-reader

# 建立 ai/.venv 並安裝開發所需套件（含工作台、gRPC 服務、Tesseract OCR 的 pytesseract 與資料庫唯讀連線）
setup:
	cd ai && python -m venv .venv
	cd ai && "$(VENV_BIN)/python" -m pip install -e ".[dev,vision,grpc,ocr,db]"

# PaddleOCR 的獨立環境 ai/.venv-paddle（與專案的 OpenCV 版本衝突，見 ai/requirements-paddle.txt）
setup-paddle:
	cd ai && python -m venv .venv-paddle
	cd ai && "$(subst .venv,.venv-paddle,$(VENV_BIN))/python" -m pip install -r requirements-paddle.txt

test: test-api test-ai test-web

test-api:
	cd api && go test ./...

test-ai:
	cd ai && $(AI_PY) -m pytest

# 工作台前端（workbench/）：單元與元件測試；接真實服務的冒煙測試另以 npm run test:e2e 執行
test-web:
	cd workbench && npm install --no-audit --no-fund && npm test

lint: lint-api lint-ai lint-web
	buf lint proto

lint-api:
	cd api && go vet ./... && $(GOFMT_CHECK)

lint-ai:
	cd ai && $(AI_PY) -m ruff check . ../research && $(AI_PY) -m ruff format --check . ../research && $(AI_PY) -m mypy

lint-web:
	cd workbench && npm install --no-audit --no-fund && npm run lint && npm run typecheck

# 開發工作台（ADR 0003）：建置前端，啟動 Python gRPC 與 Go，就緒後開啟 http://localhost:8080
# （Go 以 embed 提供建置後的前端）。需要 Python、Go 與 Node.js 22；
# 缺少的 Python／前端套件會自動安裝（同雙擊「啟動工作台.bat」）。Ctrl+C 全部停止。
workbench:
	cd workbench && node scripts/dev.mjs

# 改前端時用：另外啟動 Vite（熱更新），開啟 http://localhost:5173
workbench-dev:
	cd workbench && node scripts/dev.mjs --dev

# E1 條碼消融：以合成資料端到端跑一次（產生資料 → 執行所有實驗組 → 分組彙整）
E1 := ../research/experiments/e1_barcode
e1-synthetic:
	cd ai && $(AI_PY) $(E1)/make_synthetic.py
	cd ai && $(AI_PY) $(E1)/run.py --manifest $(E1)/synthetic/manifest.csv --label synthetic
	cd ai && $(AI_PY) $(E1)/analyze.py

# 產生程式碼（產生結果提交進 git，CI 檢查與規格一致）。工具版本固定，升級時一併重新產生。
# buf 需先安裝：go install github.com/bufbuild/buf/cmd/buf@v1.73.0
OAPI_CODEGEN := github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.8.0
OPENAPI_TS := openapi-typescript@7.13.0
gen:
	cd proto && buf generate
	cd api && go run $(OAPI_CODEGEN) -generate types,std-http-server,strict-server -package workbenchapi -o gen/openapi/workbenchapi/workbench.gen.go ../openapi/workbench.yaml
	cd api && go run $(OAPI_CODEGEN) -generate types,std-http-server,strict-server -package appapi -o gen/openapi/appapi/app.gen.go ../openapi/openapi.yaml
	npx --yes $(OPENAPI_TS) openapi/workbench.yaml -o workbench/src/api/gen/workbench.ts
	@echo "TODO: 加入 sqlc、APP 的 openapi-generator 指令"
