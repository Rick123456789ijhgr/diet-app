# E4：模組四食物辨識與校正消融實驗

## 目的

系統化評測模組四各階段對外部 VLM 食物辨識準確率、幻覺抑制、份量誤差與熱量估計誤差的貢獻：

| 實驗組 | 說明 |
| --- | --- |
| `r0_baseline` | 基線：單次取樣，關閉 RAG、自我一致性與份量統計校正 |
| `r1_rag` | 加入 RAG 候選檢索約束（無提示時自動兩階段檢索） |
| `r2_rag_sc` | 加入自我一致性多次取樣（3 次投票去幻覺＋中位數份量） |
| `r3_full` | 完整管線：RAG ＋ 自我一致性 ＋ 階層份量統計校正 |
| `r4_full_crop_plate` | 完整管線再啟用模組一切菜與盤緣橢圓幾何線索 |

## 快速執行（離線合成資料試跑）

```bash
python research/experiments/e4_recognition/make_synthetic.py
python research/experiments/e4_recognition/run.py --manifest research/experiments/e4_recognition/synthetic/manifest.csv --fake --label dryrun
```

## 正式實驗（真實照片與 VLM）

1. 準備 `manifest.csv`（含 `image`、`truth`、`split`、`source_id` 欄位），`test` split 預設鎖定。
2. 執行開發集調整參數（所有 VLM 回應皆會快取於 `.vlm_cache/`）：
   ```bash
   python research/experiments/e4_recognition/run.py --manifest <path/to/manifest.csv> --model gemini/gemini-2.5-flash --seed 42 --label dev
   ```
3. 確認最終設定後，僅於正式評測加上 `--include-test`（會記錄於 `run.json`）。

## 輸出

每次執行寫入 `runs/<時間>_<label>/`（不進 git）：
- `recognition_results.csv`：每張影像 × 每個實驗組的逐筆指標。
- `run.json`：模型名稱、隨機種子、manifest SHA-256、測試集旗標與完整實驗組設定。
- `summary.md`：各實驗組 Precision / Recall / F1、對齊率、幻覺率、校正前後份量 MAE / MAPE 與熱量 MAE 對照表。
