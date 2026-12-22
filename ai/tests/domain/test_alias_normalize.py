"""別名正規化：與 Go（product.NormalizeAlias）共用 testdata/food_alias_normalize.json。"""

import json
from pathlib import Path

import pytest

from dietai.domain.food import normalize_alias

VECTORS = Path(__file__).resolve().parents[3] / "testdata" / "food_alias_normalize.json"
CASES = json.loads(VECTORS.read_text(encoding="utf-8"))["cases"]


@pytest.mark.parametrize("case", CASES, ids=[repr(c["input"]) for c in CASES])
def test_shared_vectors(case):
    assert normalize_alias(case["input"]) == case["want"]


def test_idempotent():
    for case in CASES:
        once = normalize_alias(case["input"])
        assert normalize_alias(once) == once
