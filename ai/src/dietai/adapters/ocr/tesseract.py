"""Tesseract OCR（經 pytesseract 呼叫系統安裝的 tesseract 程式）。

繁體中文需要 ``chi_tra.traineddata``。語言包不在 git 中；以 ``tessdata_dir`` 指定所在資料夾
（預設讀環境變數 ``DIETAI_TESSDATA``，再來是 tesseract 自己的預設位置）。語言包內容會影響結果，
因此其 sha256 寫入引擎名稱（實驗設計 7.2 節：固定工具、版本、模型與語言包）。
"""

from __future__ import annotations

import hashlib
import os
import re
import subprocess
from pathlib import Path
from typing import Any

from dietai.label_parsing.ocr import OcrBox, OcrUnavailableError
from dietai.preprocess import ops
from dietai.preprocess.types import Image

# Windows 上 UB Mannheim 安裝程式的預設位置；tesseract 不在 PATH 時使用
_WINDOWS_CMD = Path(r"C:\Program Files\Tesseract-OCR\tesseract.exe")


def tessdata_from_list_langs(output: str) -> Path | None:
    """從 ``tesseract --list-langs`` 的輸出取出語言包資料夾。

    輸出第一行為 ``List of available languages in "C:\\…\\tessdata/" (3):``；找不到時回傳 ``None``。
    """
    m = re.search(r'languages in "([^"]+)"', output)
    return Path(m.group(1)) if m else None


def _default_tessdata(cmd: str) -> Path | None:
    """未指定 tessdata 時，tesseract 實際使用的語言包資料夾；查不到時回傳 ``None``。"""
    try:
        done = subprocess.run(
            [cmd, "--list-langs"], capture_output=True, text=True, timeout=30, check=False
        )
    except (OSError, subprocess.TimeoutExpired):
        return None
    return tessdata_from_list_langs(done.stdout + done.stderr)


class TesseractEngine:
    """Tesseract 辨識，回傳以 Tesseract 自己的版面分析切出的「文字行」框。

    ``lang`` 例如 ``chi_tra+eng``；``psm`` 為版面分析模式（3 為自動，Tesseract 預設）。
    """

    def __init__(
        self,
        lang: str = "chi_tra+eng",
        psm: int = 3,
        tessdata_dir: str | Path | None = None,
        cmd: str | Path | None = None,
        timeout: float = 0,
    ) -> None:
        import pytesseract  # ocr extra；建構時才匯入

        self._tess: Any = pytesseract
        if cmd is not None:
            pytesseract.pytesseract.tesseract_cmd = str(cmd)
        elif _WINDOWS_CMD.is_file():
            pytesseract.pytesseract.tesseract_cmd = str(_WINDOWS_CMD)
        self.lang = lang
        self.psm = psm
        # 每張影像的秒數上限，0 為不限；逾時由 pytesseract 終止 tesseract 行程
        self.timeout = timeout
        tessdata = tessdata_dir or os.environ.get("DIETAI_TESSDATA")
        self.tessdata = Path(tessdata).resolve() if tessdata else None
        config = f"--psm {psm}"
        if self.tessdata is not None:
            # pytesseract 以 shlex 切開設定字串，含空白的路徑無法正確傳遞
            if " " in self.tessdata.as_posix():
                raise ValueError(f"tessdata 路徑不得含空白：{self.tessdata}")
            config = f"--tessdata-dir {self.tessdata.as_posix()} {config}"
        self.config = config
        # 語言包的雜湊寫進名稱：未指定資料夾時找出 tesseract 預設使用的資料夾，
        # 系統更新語言包後快取才會失效
        self._langpack_dir = self.tessdata or _default_tessdata(
            str(pytesseract.pytesseract.tesseract_cmd)
        )
        version = pytesseract.get_tesseract_version()
        self.name = f"tesseract {version}|lang={lang}|psm={psm}|{self._langpacks()}"

    def _langpacks(self) -> str:
        """各語言包的 sha256 前 12 碼；查不到語言包資料夾時寫 ``tessdata=default``。"""
        if self._langpack_dir is None:
            return "tessdata=default"
        parts = []
        for code in self.lang.split("+"):
            path = self._langpack_dir / f"{code}.traineddata"
            if not path.is_file():
                raise FileNotFoundError(f"找不到語言包：{path}")
            parts.append(f"{code}={hashlib.sha256(path.read_bytes()).hexdigest()[:12]}")
        return ",".join(parts)

    def __call__(self, img: Image) -> list[OcrBox]:
        ops.validate_image(img)
        # pytesseract 把三通道陣列當成 RGB，BGR 先轉換（灰階不受影響）
        rgb = img[..., ::-1] if img.ndim == 3 else img
        try:
            d = self._tess.image_to_data(
                rgb,
                lang=self.lang,
                config=self.config,
                output_type=self._tess.Output.DICT,
                timeout=self.timeout,
            )
        except RuntimeError as exc:
            # pytesseract 逾時時丟 RuntimeError("Tesseract process timeout")
            if "timeout" in str(exc).lower():
                raise OcrUnavailableError(f"Tesseract 超過 {self.timeout:g} 秒沒有完成") from exc
            raise
        # 依 Tesseract 的（區塊, 段落, 行）把字詞組成一行
        lines: dict[tuple[int, int, int], list[int]] = {}
        for i, text in enumerate(d["text"]):
            if text.strip():
                key = (d["block_num"][i], d["par_num"][i], d["line_num"][i])
                lines.setdefault(key, []).append(i)
        boxes: list[OcrBox] = []
        for idx in lines.values():
            x0 = min(d["left"][i] for i in idx)
            y0 = min(d["top"][i] for i in idx)
            x1 = max(d["left"][i] + d["width"][i] for i in idx)
            y1 = max(d["top"][i] + d["height"][i] for i in idx)
            # conf 為 0–100，-1 表示非文字；換算成 0–1 的平均信心值
            confs = [float(d["conf"][i]) for i in idx if float(d["conf"][i]) >= 0]
            score = sum(confs) / len(confs) / 100 if confs else 0.0
            text = " ".join(d["text"][i].strip() for i in idx)
            boxes.append(OcrBox(text, float(x0), float(y0), float(x1 - x0), float(y1 - y0), score))
        return boxes
