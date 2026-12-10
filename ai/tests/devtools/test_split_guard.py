"""上傳內容的測試集鎖定（devtools.split_guard）。"""

import os

import pytest

from dietai.devtools.split_guard import DEFAULT_ROOTS, TestSplitHashes, roots_from_env
from dietai.evaluation import SplitLockedError


def _write(path, data: bytes):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(data)
    return path


def test_rejects_bytes_of_test_split_photos_only(tmp_path):
    _write(tmp_path / "splits" / "test" / "o_a01" / "a.jpg", b"test-photo")
    _write(tmp_path / "splits" / "dev" / "o_a01" / "b.jpg", b"dev-photo")
    # 不是影像副檔名、或只是名為 test 的資料夾（不在 splits 之下）都不算
    _write(tmp_path / "splits" / "test" / "notes.txt", b"notes")
    _write(tmp_path / "other" / "test" / "c.jpg", b"other")
    guard = TestSplitHashes([tmp_path])
    with pytest.raises(SplitLockedError):
        guard.check(b"test-photo")
    for ok in (b"dev-photo", b"notes", b"other", b"new"):
        guard.check(ok)


def test_picks_up_added_and_changed_files(tmp_path):
    guard = TestSplitHashes([tmp_path])
    guard.check(b"v1")  # 一開始測試集是空的
    photo = _write(tmp_path / "Splits" / "TEST" / "a.png", b"v1")  # 不分大小寫
    with pytest.raises(SplitLockedError):
        guard.check(b"v1")
    photo.write_bytes(b"v2-longer")
    guard.check(b"v1")
    with pytest.raises(SplitLockedError):
        guard.check(b"v2-longer")


def test_missing_root_is_ignored(tmp_path):
    TestSplitHashes([tmp_path / "missing"]).check(b"anything")


def test_roots_from_env(tmp_path):
    a, b = tmp_path / "a", tmp_path / "b"
    env = {"WORKBENCH_TEST_SPLIT_ROOTS": f"{a}{os.pathsep}{os.pathsep} {b} "}
    assert roots_from_env(env) == (*DEFAULT_ROOTS, a, b)
    assert roots_from_env({}) == DEFAULT_ROOTS
