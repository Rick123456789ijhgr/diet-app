// Command server 啟動 Go 主伺服器。
// 本檔只負責讀取設定、組裝依賴並啟動 HTTP 伺服器，不放業務邏輯。
//
// 環境變數：
//   - PORT：HTTP 埠，預設 8080
//   - HOST：監聽的位址。未設定時：開啟開發工具則只聽 127.0.0.1（開發工具沒有驗證，且能讀寫本機任意資料夾，
//     不可對區網開放），否則聽所有網卡（容器內需要）。要在容器裡開開發工具時明確設 HOST=0.0.0.0，並自行確保埠不對外
//   - AI_GRPC_ADDR：Python gRPC 服務位址，預設 localhost:50051
//   - WORKBENCH_DEV_TOOLS=1：啟用開發工作台的開發工具路由（/workbench/v1/dev/*），只在本機開發時開啟
//   - WORKBENCH_ALLOWED_HOSTS：開發工具另外接受的 Host 主機名稱（逗號分隔）。預設只接受 localhost、
//     127.0.0.1、[::1]，其他 Host 回 403，防 DNS rebinding（見 internal/workbench/hosts.go）
//   - DATABASE_URL：PostgreSQL；未設定或無法連線時，登入與冷啟動上傳回 503（開發工具照常可用）
//   - MINIO_ENDPOINT、MINIO_ACCESS_KEY、MINIO_SECRET_KEY、MINIO_BUCKET（預設 diet-coldstart）、
//     MINIO_USE_SSL=1：冷啟動照片的物件儲存
//   - WORKBENCH_SECURE_COOKIE=1：工作階段 Cookie 加上 Secure（HTTPS 部署時）
//
// 工作台前端（建置後以 embed 打包，見 internal/webui）由同一個埠的 / 提供。
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/your-org/diet-app/api/internal/appapi"
	"github.com/your-org/diet-app/api/internal/auth"
	"github.com/your-org/diet-app/api/internal/barcode"
	"github.com/your-org/diet-app/api/internal/coldstart"
	"github.com/your-org/diet-app/api/internal/diary"
	"github.com/your-org/diet-app/api/internal/job"
	"github.com/your-org/diet-app/api/internal/pgstore"
	"github.com/your-org/diet-app/api/internal/platform/aiclient"
	"github.com/your-org/diet-app/api/internal/platform/httpmw"
	"github.com/your-org/diet-app/api/internal/platform/objstore"
	"github.com/your-org/diet-app/api/internal/product"
	"github.com/your-org/diet-app/api/internal/recognition"
	"github.com/your-org/diet-app/api/internal/webui"
	"github.com/your-org/diet-app/api/internal/workbench"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	aiAddr := getenv("AI_GRPC_ADDR", "localhost:50051")
	devTools := os.Getenv("WORKBENCH_DEV_TOOLS") == "1"

	ai, err := aiclient.New(aiAddr)
	if err != nil {
		return err
	}
	defer ai.Close()

	mux := http.NewServeMux()
	appOpts := appapi.Options{Logger: logger}
	opts := workbench.Options{
		DevTools: devTools, Logger: logger, SecureCookie: os.Getenv("WORKBENCH_SECURE_COOKIE") == "1",
		AllowedHosts: workbench.ParseAllowedHosts(os.Getenv("WORKBENCH_ALLOWED_HOSTS")),
	}
	var jobSvc *job.Service
	if db, objects := openStorage(logger); db != nil {
		defer db.Close()
		authSvc := auth.NewService(db)
		itemSvc := product.NewItemService(db.Items())
		jobSvc = job.NewService(db, job.WithLogger(logger))
		opts.Auth = authSvc
		opts.Catalog = itemSvc
		appOpts.Auth = authSvc
		appOpts.Barcode = barcode.NewService(product.NewService(db.Products()))
		appOpts.Catalog = itemSvc
		appOpts.Jobs = jobSvc
		appOpts.Recognition = recognition.NewService(jobSvc, ai)
		appOpts.Diary = diary.NewService(db, itemSvc)
		if objects != nil {
			opts.Coldstart = coldstart.NewService(db, objects, workbench.NewPreprocessor(ai, ai).WithLogger(logger), logger)
		}
	}
	// APP API（openapi/openapi.yaml），含 GET /healthz
	appapi.Register(mux, appOpts)
	mux.Handle("/workbench/", workbench.NewHTTPHandler(workbench.NewService(ai), opts))
	// 其餘路徑交給工作台前端（前端路由一律回 index.html）
	mux.Handle("/", webui.Handler())

	srv := newHTTPServer(
		listenAddr(os.Getenv("HOST"), getenv("PORT", "8080"), devTools),
		httpmw.Chain(mux, httpmw.SecurityHeaders, httpmw.RequestID, httpmw.AccessLog(logger), httpmw.Recover(logger)),
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	logger.Info("api listening", "addr", srv.Addr, "ai_grpc_addr", aiAddr, "workbench_dev_tools", devTools, "webui_built", webui.Built(),
		"coldstart", opts.Coldstart != nil)

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	if jobSvc != nil {
		// 先關閉進行中的 SSE 訂閱，避免長連線佔滿 srv.Shutdown 期限。
		jobSvc.CloseSubscribers()
	}
	httpShutdownCtx, httpCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer httpCancel()
	if err := srv.Shutdown(httpShutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if jobSvc != nil {
		jobShutdownCtx, jobCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer jobCancel()
		if err := jobSvc.Shutdown(jobShutdownCtx); err != nil {
			logger.Warn("job service shutdown timed out", "err", err)
		}
	}
	return nil
}

// openStorage 連線資料庫與 MinIO。冷啟動上傳需要兩者；未設定或失敗時記錄原因並回傳 nil，
// 其他功能（開發工具）照常啟動。
func openStorage(logger *slog.Logger) (*pgstore.DB, *objstore.MinIO) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		logger.Info("未設定 DATABASE_URL：登入與冷啟動上傳停用")
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := pgstore.Open(ctx, url)
	if err != nil {
		logger.Warn("無法連線資料庫：登入與冷啟動上傳停用", "err", err)
		return nil, nil
	}
	endpoint := os.Getenv("MINIO_ENDPOINT")
	if endpoint == "" {
		logger.Warn("未設定 MINIO_ENDPOINT：冷啟動上傳停用")
		return db, nil
	}
	objects, err := objstore.New(ctx, objstore.Config{
		Endpoint: endpoint, AccessKey: os.Getenv("MINIO_ACCESS_KEY"), SecretKey: os.Getenv("MINIO_SECRET_KEY"),
		Bucket: getenv("MINIO_BUCKET", "diet-coldstart"), UseSSL: os.Getenv("MINIO_USE_SSL") == "1",
	})
	if err != nil {
		logger.Warn("無法連線 MinIO：冷啟動上傳停用", "err", err)
		return db, nil
	}
	return db, objects
}

// HTTP 伺服器的逾時。登入與 APP API 不需登入，沒有讀取逾時時，慢速送出本文的連線
// （slowloris）可以長時間佔住伺服器。
//   - readTimeout：讀完整個請求（標頭＋本文）的期限；照片上限 31 MB，留給慢速網路足夠時間。
//     只限制讀取請求：處理時間更長的 SSE 串流不會因此被取消（workbench 的
//     TestSSEOutlivesServerReadTimeout 守住這一點）。
//   - idleTimeout：keep-alive 連線閒置多久關閉。
//
// 不設 WriteTimeout：SSE 串流可能持續數十分鐘。
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 5 * time.Minute
	idleTimeout       = 2 * time.Minute
)

func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
	}
}

// listenAddr 決定監聽位址。host 未指定時，開啟開發工具就只聽本機（見檔頭 HOST 的說明），否則聽所有網卡。
func listenAddr(host, port string, devTools bool) string {
	if host == "" && devTools {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
