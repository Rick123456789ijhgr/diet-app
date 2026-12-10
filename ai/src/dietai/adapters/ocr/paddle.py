"""PaddleOCR（PP-OCRv5），經獨立 venv 的子行程呼叫。

PaddleOCR 的依賴與專案的 OpenCV 衝突，因此裝在另一個 venv（預設 ``ai/.venv-paddle``，或以環境變數
``DIETAI_PADDLE_PYTHON`` 指定其 python）。前處理仍在本行程以專案的 OpenCV 完成，影像以無損 PNG 傳給
``paddle_worker.py``，辨識結果經 ``CachedOcr`` 快取，與其他引擎共用同一套評估流程。
"""

from __future__ import annotations

import base64
import contextlib
import json
import math
import os
import queue
import subprocess
import sys
import tempfile
import threading
from pathlib import Path
from typing import IO, Any

import cv2

from dietai.label_parsing.ocr import OcrBox, OcrUnavailableError
from dietai.preprocess import ops
from dietai.preprocess.types import Image

WORKER = Path(__file__).with_name("paddle_worker.py")
SIZES = ("server", "mobile")
# 一張標示照片的辨識遠低於 30 秒；首次啟動要下載模型，握手另給較長的時間
# （服務以環境變數覆寫，見 server.__main__）
DEFAULT_TIMEOUT = 30.0
DEFAULT_START_TIMEOUT = 300.0


def _pump(stream: IO[str] | None, lines: queue.Queue[str]) -> None:
    """把 ``stream`` 的每一行放進 ``lines``；讀到結尾（行程結束）時放入空字串。"""
    try:
        if stream is not None:
            for line in stream:
                lines.put(line)
    except (OSError, ValueError):  # 管線已被 _discard 關閉
        pass
    finally:
        lines.put("")


def default_python() -> Path:
    """``DIETAI_PADDLE_PYTHON``，否則為 ``ai/.venv-paddle`` 的 python。"""
    env = os.environ.get("DIETAI_PADDLE_PYTHON")
    if env:
        return Path(env)
    venv = Path(__file__).resolve().parents[4] / ".venv-paddle"
    return venv / ("Scripts/python.exe" if sys.platform == "win32" else "bin/python")


class PaddleEngine:
    """PaddleOCR 辨識，回傳 PaddleOCR 偵測到的文字行框。

    ``size`` 為 ``server``（預設，較準）或 ``mobile``（較快）。建構時啟動子行程並載入模型
    （首次執行會下載模型），之後每張影像只傳一次 PNG；用完呼叫 ``close``，或以 ``with`` 使用。

    每張影像最多等 ``timeout`` 秒、啟動握手最多等 ``start_timeout`` 秒（首次要下載模型）。
    逾時或工作行程意外結束時終止子行程並丟 ``OcrUnavailableError``，下一次呼叫再重新啟動；
    一次卡住不會讓之後的呼叫永遠等不到回應。``worker`` 只供測試替換成假的工作行程。
    """

    # 子行程的程式也影響結果（框的換算），列入快取鍵的程式碼雜湊（``cache.code_digest``）
    code_files = (WORKER,)

    def __init__(
        self,
        size: str = "server",
        python: str | Path | None = None,
        *,
        timeout: float = DEFAULT_TIMEOUT,
        start_timeout: float = DEFAULT_START_TIMEOUT,
        worker: Path = WORKER,
    ) -> None:
        if size not in SIZES:
            raise ValueError(f"size 須為 {list(SIZES)} 之一，收到 {size!r}")
        for label, value in (("timeout", timeout), ("start_timeout", start_timeout)):
            if not (math.isfinite(value) and value > 0):
                raise ValueError(f"{label} 須為正數秒數，收到 {value!r}")
        exe = Path(python) if python is not None else default_python()
        if not exe.is_file():
            raise RuntimeError(
                f"找不到 PaddleOCR 的 python：{exe}；請依 research/experiments/e2_label/README.md "
                "建立 ai/.venv-paddle，或以 DIETAI_PADDLE_PYTHON 指定"
            )
        self.size = size
        self.timeout = timeout
        self.start_timeout = start_timeout
        self._cmd = [str(exe), "-I", "-X", "utf8", str(worker), "--size", size]
        self._proc: subprocess.Popen[str] | None = None
        self._log: IO[bytes] | None = None
        self._lines: queue.Queue[str] = queue.Queue()
        self.restarts = 0
        try:
            self.name: str = self._start()
        except OcrUnavailableError as exc:
            raise RuntimeError(f"PaddleOCR 工作行程啟動失敗：{exc}") from exc

    def _start(self) -> str:
        """啟動工作行程並等待握手，回傳引擎名稱；失敗時丟 ``OcrUnavailableError``。"""
        # paddle 的記錄訊息很多，寫到暫存檔，失敗時取最後幾行說明原因
        self._log = tempfile.TemporaryFile()  # noqa: SIM115 -- 於 _discard／close 關閉
        self._proc = subprocess.Popen(
            self._cmd,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=self._log,
            encoding="utf-8",
        )
        # 由背景執行緒逐行讀標準輸出，主執行緒才能以逾時等待（readline 本身不能設逾時）
        self._lines = queue.Queue()
        threading.Thread(
            target=_pump, args=(self._proc.stdout, self._lines), daemon=True, name="paddle-stdout"
        ).start()
        hello = self._receive(self.start_timeout)
        if not hello.get("ready"):
            self._discard()
            raise OcrUnavailableError(f"握手內容不正確：{hello}")
        return str(hello["name"])

    def _receive(self, timeout: float) -> dict[str, Any]:
        """等一行回應；逾時或行程已結束時終止行程，丟 ``OcrUnavailableError``（附記錄最後幾行）。"""
        try:
            line = self._lines.get(timeout=timeout)
        except queue.Empty:
            self._discard()
            raise OcrUnavailableError(
                f"PaddleOCR 超過 {timeout:g} 秒沒有回應，已終止工作行程；下次呼叫會重新啟動"
            ) from None
        if not line:
            tail = self._tail()
            self._discard()
            raise OcrUnavailableError(f"PaddleOCR 工作行程已結束：\n{tail}")
        msg: dict[str, Any] = json.loads(line)
        return msg

    def _tail(self) -> str:
        if self._log is None:
            return ""
        self._log.seek(0)
        return self._log.read().decode("utf-8", "replace")[-800:]

    def _discard(self) -> None:
        """強制終止目前的工作行程（若還在執行）並釋放資源；下次呼叫會重新啟動。"""
        proc, self._proc = self._proc, None
        if proc is not None:
            if proc.poll() is None:
                proc.kill()
                proc.wait()
            for pipe in (proc.stdin, proc.stdout):
                if pipe is not None:
                    with contextlib.suppress(OSError):
                        pipe.close()
        if self._log is not None:
            self._log.close()
            self._log = None

    def __call__(self, img: Image) -> list[OcrBox]:
        ops.validate_image(img)
        ok, png = cv2.imencode(".png", img)
        if not ok:
            raise ValueError("無法編碼成 PNG")
        if self._proc is None:
            # 上一次逾時或行程結束後，在這裡重新啟動；模型已下載過，通常很快
            self.restarts += 1
            self._start()
        assert self._proc is not None and self._proc.stdin is not None
        try:
            self._proc.stdin.write(
                json.dumps({"png": base64.b64encode(png.tobytes()).decode()}) + "\n"
            )
            self._proc.stdin.flush()
        except OSError as exc:  # 行程已結束，管線斷了
            tail = self._tail()
            self._discard()
            raise OcrUnavailableError(f"PaddleOCR 工作行程已結束：\n{tail}") from exc
        msg = self._receive(self.timeout)
        if "error" in msg:
            raise RuntimeError(f"PaddleOCR 辨識失敗：{msg['error']}")
        return [OcrBox(t, x, y, w, h, s) for t, x, y, w, h, s in msg["boxes"]]

    def close(self) -> None:
        """關閉標準輸入讓工作行程結束；逾時則強制終止。"""
        proc = self._proc
        if proc is not None and proc.poll() is None:
            assert proc.stdin is not None
            with contextlib.suppress(OSError):
                proc.stdin.close()
            # 等不到就交給 _discard 強制終止
            with contextlib.suppress(subprocess.TimeoutExpired):
                proc.wait(timeout=10)
        self._discard()

    def __enter__(self) -> PaddleEngine:
        return self

    def __exit__(self, *exc: object) -> None:
        self.close()
