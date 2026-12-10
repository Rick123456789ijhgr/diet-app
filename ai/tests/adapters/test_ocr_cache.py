"""OCR 快取鍵：轉接器程式碼改了要自動失效；Tesseract 預設語言包資料夾的解析。"""

from pathlib import Path

import numpy as np

from dietai.adapters.cache import FileCache
from dietai.adapters.ocr import CachedOcr, PaddleEngine, code_digest
from dietai.adapters.ocr.paddle import WORKER
from dietai.adapters.ocr.tesseract import tessdata_from_list_langs
from dietai.label_parsing.ocr import OcrBox


class ScriptedOcr:
    """名稱固定；結果取自 ``code_files`` 指向的檔案內容（模擬改了轉接器程式）。"""

    name = "scripted 1.0"

    def __init__(self, script: Path) -> None:
        self.code_files = (script,)
        self.script = script

    def __call__(self, img):
        return [OcrBox(self.script.read_text(encoding="utf-8"), 0, 0, 10, 10, 1.0)]


def test_cache_misses_when_adapter_code_changes(tmp_path):
    script = tmp_path / "worker.py"
    script.write_text("v1", encoding="utf-8")
    cache = FileCache(tmp_path / "cache")
    img = np.zeros((8, 8), dtype=np.uint8)

    assert CachedOcr(ScriptedOcr(script), cache)(img)[0].text == "v1"
    again = CachedOcr(ScriptedOcr(script), cache)
    assert again(img)[0].text == "v1" and again.hits == 1

    # 名稱（引擎版本與設定）沒變，但轉接器程式改了：不可讀到舊程式的結果
    script.write_text("v2", encoding="utf-8")
    changed = CachedOcr(ScriptedOcr(script), cache)
    assert changed(img)[0].text == "v2" and changed.misses == 1


def test_code_digest_covers_engine_source_and_paddle_worker(tmp_path):
    script = tmp_path / "w.py"
    script.write_text("a", encoding="utf-8")
    first = code_digest(ScriptedOcr(script))
    script.write_text("b", encoding="utf-8")
    assert code_digest(ScriptedOcr(script)) != first
    # PaddleOCR 的處理有一半在子行程，子行程的程式也要列入
    assert WORKER in PaddleEngine.code_files


def test_tessdata_from_list_langs():
    out = 'List of available languages in "C:\\Program Files\\Tesseract-OCR/tessdata/" (3):\neng\n'
    assert tessdata_from_list_langs(out) == Path("C:\\Program Files\\Tesseract-OCR/tessdata/")
    assert tessdata_from_list_langs("tesseract: command not found") is None
