"""Phase 2 稽核修正的回歸測試：涵蓋多條碼歧義、背景清理防死鎖、快取損毀復原與路徑邊界。"""

from __future__ import annotations

import csv
from pathlib import Path

import numpy as np
import pytest

from dietai.adapters.cache import FileCache
from dietai.adapters.ocr.cache import CachedOcr, code_digest
from dietai.adapters.ocr.locked import LockedOcr
from dietai.devtools.background import progress_events
from dietai.devtools.rename_log import LOG_COLUMNS, undo_renames
from dietai.evaluation.best_flow import apply_truth
from dietai.evaluation.manifest import Manifest, ManifestItem
from dietai.label_parsing.ocr import OcrBox
from dietai.preprocess.config import FoodConfig, LadderConfig
from dietai.server.__main__ import _is_loopback_listen
from dietai.synthetic.variants import _source_folders


def test_apply_truth_marks_multi_barcode_ambiguity_as_misread() -> None:
    """H-06：單一方法同時解出真值與其他條碼時應判為 misread，而非 correct。"""
    truth = "4710088410108"
    other = "4712612300015"
    rows = [
        {
            "id": "a",
            "image": "/data/a.png",
            "arm": "c0",
            "method": "raw",
            "truth": "",
            "split": "dev",
            "outcome": "false_positive",
            "decoded": f"{truth}|{other}",
            "formats": "ean13|ean13",
            "rejected": "0",
            "skipped": "0",
            "elapsed_ms": "1.0",
            "error": "",
        }
    ]
    out = apply_truth(rows, {"a": truth})
    assert out[0]["outcome"] == "misread"


def test_progress_events_does_not_deadlock_when_discard_raises() -> None:
    """H-07：discard() 拋出例外時仍須送出終止事件，避免呼叫端永久死鎖。"""

    def failing_work(_progress: object) -> None:
        raise RuntimeError("boom")

    def failing_discard() -> None:
        raise PermissionError("locked on windows")

    gen = progress_events(failing_work, failing_discard, name="test-deadlock")
    with pytest.raises(RuntimeError, match="boom"):
        list(gen)


def test_undo_renames_rejects_paths_outside_allowed_root(tmp_path: Path) -> None:
    """H-05：竄改 _rename_log.csv 指向允許資料夾外或跨目錄時必須拒絕搬移。"""
    allowed = tmp_path / "photos"
    outside = tmp_path / "secret"
    allowed.mkdir()
    outside.mkdir()
    victim = outside / "target.txt"
    victim.write_text("keep", encoding="utf-8")
    moved = outside / "moved.txt"

    log = allowed / "_rename_log.csv"
    with log.open("w", encoding="utf-8", newline="") as f:
        w = csv.DictWriter(f, fieldnames=LOG_COLUMNS)
        w.writeheader()
        w.writerow({"old": str(moved), "new": str(victim)})

    restored, problems = undo_renames(log, allowed_root=allowed)
    assert restored == 0
    assert problems
    assert victim.is_file()
    assert not moved.exists()


def test_is_loopback_listen() -> None:
    """H-05：區分本機回送與對外監聽位址。"""
    assert _is_loopback_listen("127.0.0.1:50051")
    assert _is_loopback_listen("localhost:50051")
    assert _is_loopback_listen("[::1]:50051")
    assert not _is_loopback_listen("0.0.0.0:50051")
    assert not _is_loopback_listen("[::]:50051")


def test_cached_ocr_recovers_from_corrupted_cache_and_unwraps_locked(tmp_path: Path) -> None:
    """M-08：損毀快取檔應視為未命中並重建；CachedOcr(LockedOcr(raw)) 應雜湊內層引擎。"""
    calls = 0

    class _DummyOcr:
        name = "dummy 1.0"

        def __call__(self, img: np.ndarray) -> list[OcrBox]:
            nonlocal calls
            calls += 1
            return [OcrBox("蛋白質", 0, 0, 10, 10, 0.99)]

    raw = _DummyOcr()
    locked = LockedOcr(raw)
    assert code_digest(locked) == code_digest(raw)

    cache = FileCache(tmp_path)
    ocr = CachedOcr(locked, cache)
    img = np.zeros((16, 16, 3), dtype=np.uint8)
    assert len(ocr(img)) == 1
    assert calls == 1

    # 破壞快取檔內容，下次呼叫不應噴 INTERNAL，而應重跑引擎並寫回合法 JSON
    for bin_file in tmp_path.rglob("*.bin"):
        bin_file.write_bytes(b"{corrupted json")
    assert len(ocr(img)) == 1
    assert calls == 2


def test_source_folders_rejects_split_path_traversal() -> None:
    """M-09：manifest split 欄位含路徑穿越字元必須拒絕。"""
    bad = Manifest(
        path=Path("manifest.csv"),
        sha256="0" * 64,
        items=(
            ManifestItem(
                id="img1",
                image=Path("a.png"),
                truth="4710088410108",
                split="../../escaped",
                tags={},
            ),
        ),
        tag_columns=(),
    )
    with pytest.raises(ValueError, match="split"):
        _source_folders(bad)


def test_config_upper_bounds_prevent_extreme_allocations() -> None:
    """M-09：LadderConfig 與 FoodConfig 上限驗證避免極端數值造成記憶體耗盡。"""
    with pytest.raises(ValueError, match="locate_gap"):
        LadderConfig(locate_gap=10_000)
    with pytest.raises(ValueError, match="locate_pad"):
        LadderConfig(locate_pad=10.0)
    with pytest.raises(ValueError, match="vlm_max_side"):
        FoodConfig(vlm_max_side=50_000)
