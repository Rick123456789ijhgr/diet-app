"""假的 PaddleOCR 工作行程：協定同 ``paddle_worker.py``，行為由環境變數控制（測試用）。

- ``FAKE_PADDLE_STATE``：記錄啟動次數的檔案。
- ``FAKE_PADDLE_MODE``：
  - ``ok``：每張都回一個框。
  - ``hang-first``：第一次啟動的行程收到影像後不回應；重新啟動後正常。
  - ``exit-first``：第一次啟動的行程收到影像後直接結束；重新啟動後正常。
  - ``no-hello``：啟動後不握手。
"""

import json
import os
import sys
import time
from pathlib import Path

state = Path(os.environ["FAKE_PADDLE_STATE"])
mode = os.environ["FAKE_PADDLE_MODE"]
starts = int(state.read_text()) + 1 if state.exists() else 1
state.write_text(str(starts))
if mode == "no-hello":
    time.sleep(60)
    sys.exit(0)
print(json.dumps({"ready": True, "name": "fake-paddle 1.0"}), flush=True)
for _line in sys.stdin:
    if starts == 1 and mode == "hang-first":
        time.sleep(60)
    if starts == 1 and mode == "exit-first":
        print("模擬崩潰", file=sys.stderr, flush=True)
        sys.exit(3)
    print(json.dumps({"boxes": [["ok", 0, 0, 1, 1, 1.0]]}), flush=True)
