"""InMemoryCatalog 與內附示範資料。"""

from decimal import Decimal
from uuid import UUID

import pytest

from dietai.adapters.db import InMemoryCatalog
from dietai.domain.food import NUTRIENT_FIELDS, FoodCatalog, FoodItem

# 示範資料中「只有每份標示」的產品：(id 結尾, 每份量, 每份的八項值)。
# 每 100 值須等於 每份 × 100 ÷ 每份量。
PER_SERVING = {
    "000000000003": ("25", ["120", "2.5", "4.5", "2.1", "0", "17.8", "1.2", "160"]),
    "000000000006": ("50", ["226", "4.5", "9.3", "4.4", "0", "31.2", "1.6", "910"]),
    "000000000008": ("250", ["110", "1.5", "0", "0", "0", "26.5", "22", "10"]),
}


@pytest.fixture(scope="module")
def sample() -> InMemoryCatalog:
    return InMemoryCatalog.sample()


def test_sample_covers_cases(sample):
    items = sample.items()
    products = [i for i in items if i.kind == "product"]
    foods = [i for i in items if i.kind == "food"]
    assert len(items) == 20 and products and foods
    assert {i.per_100_source for i in products} == {"label", "derived_from_serving", None}
    assert any(i.unit == "ml" for i in products)
    assert any(i.per_100.missing() for i in foods)  # 食藥署資料的缺值
    assert any(len(i.aliases) >= 2 for i in foods)


def test_sample_gtin_check_digits(sample):
    for item in sample.items():
        if item.gtin is None:
            continue
        digits = [int(c) for c in item.gtin]
        total = sum(d * (3 if i % 2 == 0 else 1) for i, d in enumerate(reversed(digits[:-1])))
        assert (10 - total % 10) % 10 == digits[-1], item.gtin


def test_sample_derived_values_match_per_serving(sample):
    for suffix, (size, values) in PER_SERVING.items():
        item = sample.get("product", UUID(f"00000000-0000-4000-8000-{suffix}"))
        assert item is not None and item.per_100_source == "derived_from_serving"
        assert item.serving_size == Decimal(size)
        for field, v in zip(NUTRIENT_FIELDS, values, strict=True):
            assert getattr(item.per_100, field) == Decimal(v) * 100 / Decimal(size), field


def test_get(sample):
    rice = sample.get("food", UUID("00000000-0000-4000-9000-000000000001"))
    assert rice is not None and rice.name == "白飯"
    # 同一個 id 換了 kind 就不是同一個品項
    assert sample.get("product", UUID("00000000-0000-4000-9000-000000000001")) is None


def test_duplicate_rejected():
    item = FoodItem(kind="food", id=UUID(int=1), name="x", unit="g", per_100_source="fda_tw")
    with pytest.raises(ValueError, match="品項重複"):
        InMemoryCatalog([item, item])


def test_from_json(tmp_path):
    path = tmp_path / "c.json"
    path.write_text(
        '{"items": [{"kind": "food", "id": "00000000-0000-0000-0000-000000000001",'
        ' "name": "白飯", "unit": "g", "per_100_source": "fda_tw",'
        ' "per_100": {"energy_kcal": "183.0"}}]}',
        encoding="utf-8",
    )
    catalog: FoodCatalog = InMemoryCatalog.from_json(path)
    (item,) = catalog.items()
    assert item.per_100.energy_kcal == Decimal("183.0") and item.per_100.protein_g is None
