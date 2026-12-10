"""上傳內容的測試集鎖定：上傳的影像與測試集照片位元組完全相同時拒絕（根目錄 CLAUDE.md 規則 7）。

路徑檢查（``images.guard_path``）擋不住從瀏覽器上傳：把 ``splits/test`` 的照片直接拖進工作台，
後端只收到位元組、不知道來源。因此掃描各資料根目錄下位於 ``splits/test`` 的影像，比對 SHA-256。

- 只擋「同一個檔案」：重新存檔、裁切、轉檔後雜湊不同，擋不住。這是防止誤用的護欄，不是防刻意繞過。
- 每次檢查都重新列出檔案（只讀 stat），新加入測試集的照片立即生效；雜湊依（大小, 修改時間）
  快取，檔案沒變就不重讀。
- 根目錄不存在時略過（例如 ``research/data`` 尚未以 DVC 取回）。
"""

from __future__ import annotations

import hashlib
import os
import threading
from collections.abc import Iterable, Mapping, Sequence
from pathlib import Path

from dietai.devtools.images import IMAGE_SUFFIXES
from dietai.evaluation.manifest import SplitLockedError, is_test_split

__all__ = ["DEFAULT_ROOTS", "ENV_ROOTS", "TestSplitHashes", "roots_from_env"]

# ai/src/dietai/devtools/split_guard.py → 專案根目錄；真實照片以 DVC 管理於 research/data/
DEFAULT_ROOTS = (Path(__file__).resolve().parents[4] / "research" / "data",)
# 追加的資料根目錄（以 os.pathsep 分隔，Windows 為 ``;``）：照片放在專案外時設定
ENV_ROOTS = "WORKBENCH_TEST_SPLIT_ROOTS"


def roots_from_env(env: Mapping[str, str]) -> tuple[Path, ...]:
    """預設根目錄加上 ``WORKBENCH_TEST_SPLIT_ROOTS`` 列出的資料夾（空項目略過）。"""
    extra = (p.strip() for p in env.get(ENV_ROOTS, "").split(os.pathsep))
    return (*DEFAULT_ROOTS, *(Path(p).expanduser() for p in extra if p))


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


class TestSplitHashes:
    """各根目錄下測試集影像的 SHA-256；``check`` 在上傳內容命中時丟 ``SplitLockedError``。

    可多執行緒共用（gRPC 方法在執行緒池中執行）。
    """

    # 名稱以 Test 開頭，避免 pytest 把它當成測試類別收集
    __test__ = False

    def __init__(self, roots: Sequence[Path]) -> None:
        self._roots = tuple(roots)
        # 路徑 → （大小, 修改時間 ns, 雜湊）
        self._cache: dict[Path, tuple[int, int, str]] = {}
        self._lock = threading.Lock()

    def _test_files(self) -> Iterable[Path]:
        for root in self._roots:
            if not root.is_dir():
                continue
            for dirpath, _dirs, files in os.walk(root):
                folder = Path(dirpath)
                if not is_test_split(folder):
                    continue
                for name in files:
                    if Path(name).suffix.lower() in IMAGE_SUFFIXES:
                        yield folder / name

    def hashes(self) -> frozenset[str]:
        """目前測試集中所有影像的雜湊（只重讀新增或變更過的檔案）。"""
        with self._lock:
            cache: dict[Path, tuple[int, int, str]] = {}
            for path in self._test_files():
                try:
                    st = path.stat()
                    old = self._cache.get(path)
                    if old and old[:2] == (st.st_size, st.st_mtime_ns):
                        cache[path] = old
                    else:
                        cache[path] = (st.st_size, st.st_mtime_ns, _sha256_file(path))
                except OSError:  # 掃描途中被搬走或沒有權限：略過
                    continue
            self._cache = cache
            return frozenset(v[2] for v in cache.values())

    def check(self, data: bytes) -> None:
        """``data`` 與測試集中某張照片完全相同時丟 ``SplitLockedError``。"""
        if hashlib.sha256(data).hexdigest() in self.hashes():
            raise SplitLockedError("這張影像與測試集中的照片相同；測試集已鎖定，工作台不得使用")
