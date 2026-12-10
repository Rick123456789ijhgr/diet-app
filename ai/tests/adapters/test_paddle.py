"""PaddleOCR adapter：協定與錯誤處理；實際辨識只在 ai/.venv-paddle 存在時執行（CI 不安裝）。"""

import sys
import time
from pathlib import Path

import numpy as np
import pytest

from dietai.adapters.ocr import PaddleEngine, make_engine
from dietai.adapters.ocr.paddle import default_python
from dietai.label_parsing import OcrUnavailableError


def test_rejects_bad_spec_and_size():
    with pytest.raises(ValueError, match="paddle"):
        make_engine("paddle:server:extra")
    with pytest.raises(ValueError, match="size"):
        PaddleEngine("large")


def test_missing_python_is_explained(tmp_path):
    with pytest.raises(RuntimeError, match="venv-paddle"):
        PaddleEngine(python=tmp_path / "nope.exe")


def test_worker_startup_failure_reports_log():
    # 主環境沒有 paddleocr：工作行程匯入失敗，錯誤訊息應帶出原因
    pytest.importorskip("cv2")
    try:
        import paddleocr  # noqa: F401
    except ImportError:
        pass
    else:
        pytest.skip("主環境裝了 paddleocr")
    with pytest.raises(RuntimeError, match="paddle"):
        PaddleEngine(python=sys.executable)


@pytest.fixture(scope="module")
def engine():
    if not default_python().is_file():
        pytest.skip("沒有 ai/.venv-paddle")
    with PaddleEngine("mobile") as eng:
        yield eng


@pytest.mark.slow
def test_reads_synthetic_label(engine):
    from dietai.label_parsing import group_lines
    from dietai.synthetic import nutrition_label

    img = nutrition_label()
    lines = group_lines(engine(img))
    assert any("Nutrition" in line for line in lines)
    assert engine.name.startswith("paddleocr ") and "PP-OCRv5_mobile_rec=" in engine.name
    # 灰階也可，且同一張影像結果穩定
    gray = np.ascontiguousarray(img[..., 0])
    assert engine(gray) == engine(gray)


# ---- 逾時與重新啟動（第二輪審查 AI-1）：以假的工作行程測試，不需要 PaddleOCR ----

FAKE_WORKER = Path(__file__).with_name("fakes") / "fake_paddle_worker.py"
IMG = np.zeros((8, 8, 3), dtype=np.uint8)


def _fake(monkeypatch, tmp_path, mode: str, **kwargs) -> tuple[PaddleEngine, Path]:
    pytest.importorskip("cv2")
    state = tmp_path / "starts"
    monkeypatch.setenv("FAKE_PADDLE_STATE", str(state))
    monkeypatch.setenv("FAKE_PADDLE_MODE", mode)
    eng = PaddleEngine("mobile", python=sys.executable, worker=FAKE_WORKER, **kwargs)
    return eng, state


def test_fake_worker_round_trip(monkeypatch, tmp_path):
    eng, _ = _fake(monkeypatch, tmp_path, "ok")
    with eng:
        assert eng.name == "fake-paddle 1.0"
        assert [b.text for b in eng(IMG)] == ["ok"]


def test_timeout_kills_and_next_call_restarts(monkeypatch, tmp_path):
    eng, state = _fake(monkeypatch, tmp_path, "hang-first", timeout=0.5)
    with eng:
        start = time.perf_counter()
        with pytest.raises(OcrUnavailableError, match="0.5 秒"):
            eng(IMG)
        assert time.perf_counter() - start < 10
        # 下一次呼叫重新啟動工作行程，恢復正常
        assert [b.text for b in eng(IMG)] == ["ok"]
        assert state.read_text() == "2"
        assert eng.restarts == 1


def test_worker_exit_is_unavailable_and_restarts(monkeypatch, tmp_path):
    eng, state = _fake(monkeypatch, tmp_path, "exit-first")
    with eng:
        with pytest.raises(OcrUnavailableError, match="模擬崩潰"):
            eng(IMG)
        assert [b.text for b in eng(IMG)] == ["ok"]
        assert state.read_text() == "2"


def test_start_timeout(monkeypatch, tmp_path):
    start = time.perf_counter()
    with pytest.raises(RuntimeError, match="0.5 秒"):
        _fake(monkeypatch, tmp_path, "no-hello", start_timeout=0.5)
    assert time.perf_counter() - start < 10


@pytest.mark.parametrize("bad", [0, -1, float("nan"), float("inf")])
def test_rejects_bad_timeouts(bad):
    with pytest.raises(ValueError, match="timeout"):
        PaddleEngine(timeout=bad)
    with pytest.raises(ValueError, match="start_timeout"):
        PaddleEngine(start_timeout=bad)
