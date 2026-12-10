"""Tesseract 逾時的處理：以假的 pytesseract 測試，不需要安裝 tesseract（CI 也會執行）。"""

import numpy as np
import pytest


def test_timeout_is_unavailable():
    # pytesseract 逾時時丟 RuntimeError("Tesseract process timeout")；轉成 OcrUnavailableError
    from dietai.adapters.ocr.tesseract import TesseractEngine
    from dietai.label_parsing import OcrUnavailableError

    seen = {}

    class FakeTess:
        class Output:
            DICT = "dict"

        @staticmethod
        def image_to_data(img, **kwargs):
            seen.update(kwargs)
            raise RuntimeError("Tesseract process timeout")

    eng = object.__new__(TesseractEngine)  # 不需要安裝 tesseract
    eng._tess, eng.lang, eng.config, eng.timeout = FakeTess, "eng", "--psm 3", 5.0
    with pytest.raises(OcrUnavailableError, match="5 秒"):
        eng(np.zeros((8, 8), dtype=np.uint8))
    assert seen["timeout"] == 5.0
