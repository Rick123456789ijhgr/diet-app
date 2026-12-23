package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/your-org/diet-app/api/internal/product/fda"
)

type fakeStore struct {
	gotVersion string
	gotFoods   []fda.Food
	report     fda.ImportReport
}

func (f *fakeStore) ImportFDAFoods(_ context.Context, version string, foods []fda.Food) (fda.ImportReport, error) {
	f.gotVersion = version
	f.gotFoods = foods
	return f.report, nil
}

func TestRunCLI(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "sample.csv")
	raw := "食品分類,資料類別,整合編號,樣品名稱,俗名,樣品英文名稱,內容物描述,廢棄率,分析項分類,分析項,含量單位,每100克含量\n" +
		"穀物類,樣品基本資料,A0100101,白飯,白米飯,White rice,,0,一般成分,修正熱量,kcal,183\n" +
		"穀物類,樣品基本資料,A0100101,白飯,白米飯,White rice,,0,一般成分,粗蛋白,g,未知記法\n"
	if err := os.WriteFile(csvPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. 缺少必要參數
	var out, errBuf bytes.Buffer
	if err := run([]string{"--file", csvPath}, func(string) string { return "" }, nil, &out, &errBuf); err == nil {
		t.Error("缺少 --version 應回傳錯誤")
	}

	// 2. --dry-run 不需 DATABASE_URL，應印出 SHA-256、筆數與警告
	out.Reset()
	errBuf.Reset()
	if err := run([]string{"--file", csvPath, "--version", "2026-10-05", "--dry-run"}, func(string) string { return "" }, nil, &out, &errBuf); err != nil {
		t.Fatalf("dry-run 失敗：%v", err)
	}
	if !strings.Contains(out.String(), "SHA-256：") || !strings.Contains(out.String(), "解析食物筆數：1（警告：1）") {
		t.Errorf("dry-run 輸出不符：%s", out.String())
	}
	if !strings.Contains(errBuf.String(), "未知記法") {
		t.Errorf("dry-run 應印出警告：%s", errBuf.String())
	}

	// 3. 正式模式缺少 DATABASE_URL
	out.Reset()
	errBuf.Reset()
	if err := run([]string{"--file", csvPath, "--version", "2026-10-05"}, func(string) string { return "" }, nil, &out, &errBuf); err == nil {
		t.Error("未設定 DATABASE_URL 應回傳錯誤")
	}

	// 4. 正式模式帶假 Store
	out.Reset()
	errBuf.Reset()
	store := &fakeStore{report: fda.ImportReport{Inserted: 1, AliasesAdded: 1}}
	opener := func(_ context.Context, dsn string) (fda.Store, func(), error) {
		if dsn != "postgres://test" {
			t.Errorf("dsn = %q", dsn)
		}
		return store, func() {}, nil
	}
	if err := run([]string{"--file", csvPath, "--version", "2026-10-05"}, func(k string) string {
		if k == "DATABASE_URL" {
			return "postgres://test"
		}
		return ""
	}, opener, &out, &errBuf); err != nil {
		t.Fatalf("匯入失敗：%v", err)
	}
	if store.gotVersion != "2026-10-05" || len(store.gotFoods) != 1 || store.gotFoods[0].Per100.EnergyKcal != "183" {
		t.Errorf("傳給 Store 的資料不符：version=%q foods=%+v", store.gotVersion, store.gotFoods)
	}
	if !strings.Contains(out.String(), "匯入完成：新增 1、取代 0、略過 0、寫入別名 1、警告 1") {
		t.Errorf("匯入摘要不符：%s", out.String())
	}
}
