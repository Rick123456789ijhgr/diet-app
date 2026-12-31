"""影像讀寫與資料來源防護。

本機路徑一律經過 test split 檢查（根目錄 CLAUDE.md 規則 7）：
工作台用於調整門檻與觀察行為，不得讀取 ``splits/test`` 中的資料。
判定規則與實驗腳本共用 ``dietai.evaluation.manifest.is_test_split``。

格式限制：列資料夾時只收 ``IMAGE_SUFFIXES`` 中的副檔名；解碼一律經 ``decode_image``，
無法解碼或像素數超過 ``MAX_DECODE_PIXELS`` 的檔案丟 ``ValueError``。本模組不檢查檔案大小
（見 ``decode_image``）。
"""

from __future__ import annotations

from pathlib import Path

import cv2
import numpy as np

from dietai.evaluation.manifest import SplitLockedError, is_test_split
from dietai.preprocess.types import Image

__all__ = [
    "IMAGE_SUFFIXES",
    "MAX_DECODE_PIXELS",
    "PathNotFoundError",
    "SplitLockedError",
    "decode_image",
    "encode_jpeg",
    "encode_png",
    "guard_path",
    "header_size",
    "is_test_split",
    "list_images",
    "load_image",
]

# 列資料夾時依副檔名（不分大小寫）篩選；實際能否讀取仍以 cv2.imdecode 為準
IMAGE_SUFFIXES = frozenset({".jpg", ".jpeg", ".png", ".bmp", ".webp", ".tif", ".tiff"})

# 解碼後的像素數上限：1 億像素（BGR 約 300 MB），遠大於手機相機（約 1200–5000 萬像素）。
# 屬防護用的工程上限而非可調門檻，因此不放 preprocess/config.py
MAX_DECODE_PIXELS = 100_000_000


class PathNotFoundError(FileNotFoundError):
    """使用者指定的本機路徑不存在或不是預期的種類（回應 ``PATH_NOT_FOUND``）。

    與程式內部缺檔（設定檔遺失等）區分：後者仍以 ``INTERNAL`` 回報並記錄 traceback。
    """


def guard_path(path: str | Path) -> Path:
    """回傳解析後的路徑；屬於 test split 時丟 ``SplitLockedError``。"""
    resolved = Path(path).expanduser().resolve()
    # 原始字串與解析後的路徑都檢查：解析後的路徑擋下以相對路徑、``..`` 或符號連結
    # 繞進測試集；原始字串則連「字面上經過 splits/test」的請求也保守地擋下
    if is_test_split(path) or is_test_split(resolved):
        raise SplitLockedError(f"測試集已鎖定，工作台不得讀取：{path}")
    return resolved


# JPEG 中帶有影像寬高的 SOF 標記（C4 DHT、C8 JPG、CC DAC 不是）
_JPEG_SOF = frozenset(range(0xC0, 0xD0)) - {0xC4, 0xC8, 0xCC}


def header_size(data: bytes) -> tuple[int, int] | None:
    """只讀 PNG／JPEG 標頭取得（寬, 高），不解碼像素；其他格式或標頭不完整時回傳 ``None``。

    用於在解碼前擋下宣稱極大尺寸的影像（decompression bomb）：可高度壓縮的 PNG 不到 1 MB
    就能宣稱上億像素，解碼後才檢查時記憶體峰值已經發生。
    """
    if data[:8] == b"\x89PNG\r\n\x1a\n" and data[12:16] == b"IHDR" and len(data) >= 24:
        return int.from_bytes(data[16:20], "big"), int.from_bytes(data[20:24], "big")
    if data[:2] != b"\xff\xd8":
        return None
    i = 2
    while i + 4 <= len(data):
        if data[i] != 0xFF:
            return None
        marker = data[i + 1]
        if marker == 0xFF:  # 填充位元組
            i += 1
            continue
        if marker == 0x01 or 0xD0 <= marker <= 0xD8:  # 沒有長度欄位的標記
            i += 2
            continue
        if marker in _JPEG_SOF:
            if i + 9 > len(data):
                return None
            height = int.from_bytes(data[i + 5 : i + 7], "big")
            width = int.from_bytes(data[i + 7 : i + 9], "big")
            return width, height
        i += 2 + int.from_bytes(data[i + 2 : i + 4], "big")
    return None


def _too_many_pixels(w: int, h: int) -> ValueError:
    return ValueError(
        f"影像像素過多（{w}×{h}，上限 {MAX_DECODE_PIXELS // 1_000_000} 百萬像素），請先縮小"
    )


def decode_image(data: bytes) -> Image:
    """把影像檔位元組解碼為 BGR ``uint8``；無法解碼或像素數超過 ``MAX_DECODE_PIXELS`` 時丟
    ``ValueError``（gRPC 外殼回應 ``IMAGE_DECODE_FAILED``）。

    ``IMREAD_COLOR`` 一律輸出 3 通道（灰階擴成三通道、透明通道捨棄），後續前處理只需
    處理一種格式。上傳的檔案大小由 gRPC 訊息上限（``server/app.py`` 的 ``MAX_MESSAGE_BYTES``）
    與 Go 端的上傳上限把關；像素數上限防止極端壓縮的影像（decompression bomb）解碼後占用
    大量記憶體並拖垮後續前處理。

    像素數分三層把關：PNG／JPEG（正式路徑只收這兩種）在解碼前以 ``header_size`` 讀標頭檢查；
    其他格式由 OpenCV 的 ``OPENCV_IO_MAX_IMAGE_PIXELS`` 在解碼時擋下（``dietai.server`` 載入時
    設定，須在 import cv2 之前）；解碼後再檢查一次。OpenCV 解碼失敗丟的 ``cv2.error``
    （例如空的位元組、超過上述上限）一律轉成 ``ValueError``。
    """
    if not data:
        raise ValueError("影像是空的")
    size = header_size(data)
    if size is not None and size[0] * size[1] > MAX_DECODE_PIXELS:
        raise _too_many_pixels(*size)
    try:
        img = cv2.imdecode(np.frombuffer(data, dtype=np.uint8), cv2.IMREAD_COLOR)
    except cv2.error as exc:
        raise ValueError(f"無法解碼影像：{getattr(exc, 'err', '') or exc}") from exc
    if img is None:
        raise ValueError("無法解碼影像，請確認檔案格式")
    h, w = img.shape[:2]
    if h * w > MAX_DECODE_PIXELS:
        raise _too_many_pixels(w, h)
    return np.asarray(img, dtype=np.uint8)


MAX_IMAGE_FILE_BYTES = 32 * 1024 * 1024


def load_image(path: str | Path) -> Image:
    """讀取本機影像（支援含中文的 Windows 路徑）。

    ``cv2.imread`` 在 Windows 上無法開啟非 ASCII 路徑，因此先以 Python 讀成位元組再解碼。
    檔案不存在時丟 ``PathNotFoundError``（回應 ``PATH_NOT_FOUND``）。
    """
    resolved = guard_path(path)
    if not resolved.is_file():
        raise PathNotFoundError(f"找不到檔案：{resolved}")
    size = resolved.stat().st_size
    if size > MAX_IMAGE_FILE_BYTES:
        raise ValueError(f"影像檔案過大（{size} bytes），超過上限 {MAX_IMAGE_FILE_BYTES} bytes")
    return decode_image(resolved.read_bytes())


def list_images(
    folder: str | Path, recursive: bool = False, limit: int | None = None
) -> list[Path]:
    """列出資料夾中的影像檔（依路徑排序），自動略過 test split 與指向 test split 的符號連結。"""
    root = guard_path(folder)
    if not root.is_dir():
        raise PathNotFoundError(f"不是資料夾：{root}")
    pattern = "**/*" if recursive else "*"
    # 遞迴時資料夾底下可能有 splits/test 或指向 test split 的 symlink，
    # 逐檔同時檢查未解析與解析後路徑。先排序再截斷，同一資料夾每次結果可重現
    found = sorted(
        p
        for p in root.glob(pattern)
        if p.is_file()
        and p.suffix.lower() in IMAGE_SUFFIXES
        and not is_test_split(p)
        and not is_test_split(p.resolve())
    )
    return found[:limit] if limit is not None else found


def encode_png(img: Image) -> bytes:
    """編碼為 PNG 位元組，供下載。"""
    ok, buf = cv2.imencode(".png", img)
    if not ok:
        raise ValueError("PNG 編碼失敗")
    return bytes(buf.tobytes())


def encode_jpeg(img: Image, quality: int = 90) -> bytes:
    """編碼為 JPEG 位元組，供工作台顯示（比 PNG 快且小；需要逐像素一致時改用 PNG）。"""
    ok, buf = cv2.imencode(".jpg", img, [cv2.IMWRITE_JPEG_QUALITY, quality])
    if not ok:
        raise ValueError("JPEG 編碼失敗")
    return bytes(buf.tobytes())
