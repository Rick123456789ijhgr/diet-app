# testdata（跨服務共用的測試資料）

Go 與 Python 必須得到相同結果的規則，把測試向量放在這裡，兩邊的測試都讀同一份檔案。

| 檔案 | 規則 | Python | Go |
| --- | --- | --- | --- |
| `food_alias_normalize.json` | 品名別名正規化（模組三任務書第 10 節 M3-D6） | `dietai.domain.food.normalize_alias` | `product.NormalizeAlias`（Phase 1b） |

只放手寫的小型資料；不放真實照片、真實發票或下載的外部資料檔。
