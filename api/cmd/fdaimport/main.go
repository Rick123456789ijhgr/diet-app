// Command fdaimport 匯入衛福部食藥署「食品營養成分資料集（8543）」到 PostgreSQL 的 foods 與 food_aliases。
//
// 用法（在 api/ 下執行，需設定 DATABASE_URL；--dry-run 只解析與印出摘要，不連資料庫）：
//
//	go run ./cmd/fdaimport --file <下載的 .csv 或 .zip> --version 2026-10-05
//	go run ./cmd/fdaimport --file <下載的 .csv 或 .zip> --version 2026-10-05 --retire-missing
//	go run ./cmd/fdaimport --file <下載的 .csv 或 .zip> --version 2026-10-05 --dry-run
//
// 版本格式一律為 YYYY-MM-DD（防止誤匯舊版覆蓋新版）；原始檔案不進 git（任務書 M3-D1）。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/your-org/diet-app/api/internal/pgstore"
	"github.com/your-org/diet-app/api/internal/product/fda"
)

const maxPrintedWarnings = 20

func main() {
	if err := run(os.Args[1:], os.Getenv, openPGStore, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "錯誤：", err)
		os.Exit(1)
	}
}

type storeOpener func(ctx context.Context, dsn string) (fda.Store, func(), error)

func openPGStore(ctx context.Context, dsn string) (fda.Store, func(), error) {
	db, err := pgstore.Open(ctx, dsn)
	if err != nil {
		return nil, nil, err
	}
	return db, db.Close, nil
}

func run(args []string, getenv func(string) string, openStore storeOpener, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("fdaimport", flag.ContinueOnError)
	fs.SetOutput(stderr)
	filePath := fs.String("file", "", "食藥署資料檔路徑（支援 .csv 或 .zip）")
	version := fs.String("version", "", "資料版本（YYYY-MM-DD，例如 2026-10-05）")
	retireMissing := fs.Bool("retire-missing", false, "將未出現在本次檔案中的舊版食物標記失效（匯入完整新版時使用）")
	dryRun := fs.Bool("dry-run", false, "只解析並印出 SHA-256 與摘要，不寫入資料庫")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*filePath) == "" || strings.TrimSpace(*version) == "" {
		return errors.New("用法：fdaimport --file <檔案路徑> --version <YYYY-MM-DD> [--retire-missing] [--dry-run]")
	}
	validVersion, err := fda.ValidateVersion(*version)
	if err != nil {
		return err
	}

	parsed, err := fda.ParseFile(*filePath)
	if err != nil {
		return err
	}

	stats := fda.Summarize(parsed.Foods)
	fmt.Fprintf(stdout, "檔案：%s\n", *filePath)
	if parsed.Entry != "" {
		fmt.Fprintf(stdout, "ZIP 內檔：%s\n", parsed.Entry)
	}
	fmt.Fprintf(stdout, "SHA-256：%s\n", parsed.SHA256)
	fmt.Fprintf(stdout, "版本：%s\n", validVersion)
	fmt.Fprintf(stdout, "解析食物筆數：%d（樣品基本資料 %d、樣品平均值 %d；警告：%d）\n",
		stats.Total, stats.SampleBasic, stats.SampleAverage, len(parsed.Warnings))
	fmt.Fprintf(stdout, "缺值統計：修正熱量 %d、蛋白質 %d、脂肪 %d、飽和脂肪 %d、反式脂肪 %d、碳水化合物 %d、糖 %d、鈉 %d\n",
		stats.MissingEnergy, stats.MissingProtein, stats.MissingFat, stats.MissingSaturatedFat,
		stats.MissingTransFat, stats.MissingCarbohydrate, stats.MissingSugar, stats.MissingSodium)

	for i, w := range parsed.Warnings {
		if i >= maxPrintedWarnings {
			fmt.Fprintf(stderr, "…其餘 %d 筆警告已省略\n", len(parsed.Warnings)-maxPrintedWarnings)
			break
		}
		fmt.Fprintf(stderr, "警告：%s\n", w.String())
	}

	if *dryRun {
		fmt.Fprintln(stdout, "乾跑模式（--dry-run）：未寫入資料庫")
		return nil
	}

	dsn := strings.TrimSpace(getenv("DATABASE_URL"))
	if dsn == "" {
		return errors.New("請設定 DATABASE_URL（或加上 --dry-run 只驗證檔案）")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	store, closeStore, err := openStore(ctx, dsn)
	if err != nil {
		return err
	}
	defer closeStore()

	report, err := store.ImportFDAFoods(ctx, validVersion, parsed.Foods, fda.ImportOptions{
		RetireMissing: *retireMissing,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "匯入完成：新增 %d、取代 %d、略過 %d、下架 %d、寫入別名 %d、警告 %d\n",
		report.Inserted, report.Superseded, report.Skipped, report.Retired, report.AliasesAdded, len(parsed.Warnings))
	return nil
}
