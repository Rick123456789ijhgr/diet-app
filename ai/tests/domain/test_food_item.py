"""FoodItem 的欄位規則：產品與食物各自的限制、缺值是 None 而不是 0。"""

from decimal import Decimal
from uuid import UUID

import pytest
from pydantic import ValidationError

from dietai.domain.food import NUTRIENT_FIELDS, FoodItem, Per100Nutrients

PID = UUID("00000000-0000-4000-8000-0000000000aa")
FID = UUID("00000000-0000-4000-9000-0000000000aa")
FULL = {f: "1" for f in NUTRIENT_FIELDS}


def product(**kw):
    base = {"kind": "product", "id": PID, "name": "測試產品", "gtin": "00000000000017", "unit": "g"}
    return FoodItem.model_validate(base | kw)


def food(**kw):
    base = {"kind": "food", "id": FID, "name": "測試食物", "unit": "g", "per_100_source": "fda_tw"}
    return FoodItem.model_validate(base | kw)


def test_values_are_decimal_and_missing_is_none():
    item = food(per_100={"energy_kcal": "2.1", "sugar_g": None})
    assert item.per_100.energy_kcal == Decimal("2.1")
    assert item.per_100.sugar_g is None
    assert "sugar_g" in item.per_100.missing() and "energy_kcal" not in item.per_100.missing()


def test_negative_value_rejected():
    with pytest.raises(ValidationError):
        Per100Nutrients(protein_g=Decimal("-1"))


def test_frozen():
    item = food()
    with pytest.raises(ValidationError):
        item.name = "改名"  # type: ignore[misc]


@pytest.mark.parametrize(
    "kw",
    [
        {"brand": "某牌"},
        {"gtin": "00000000000017"},
        {"unit": "ml"},
        {"per_100_source": "label"},
        {"refuse_rate": "-1"},
        {"refuse_rate": "100.1"},
        {"data_category": "other"},
        {"name_en": ""},
    ],
)
def test_food_restrictions(kw):
    with pytest.raises(ValidationError):
        food(**kw)


@pytest.mark.parametrize(
    "kw",
    [
        {"gtin": None},
        {"gtin": "4710000000000"},  # 不是 14 碼
        {"category": "飲料類"},
        {"name_en": "Green tea"},
        {"refuse_rate": "5"},
        {"data_category": "sample_basic"},
        {"per_100_source": "fda_tw", "per_100": FULL},
        {"per_100_source": "derived_from_serving", "per_100": FULL},  # 缺 serving_size
        {"per_100_source": None, "per_100": {"energy_kcal": "1"}},  # 沒有標示卻有數值
    ],
)
def test_product_restrictions(kw):
    with pytest.raises(ValidationError):
        product(**kw)


def test_product_variants_accepted():
    assert product(per_100_source="label", per_100=FULL, unit="ml").unit == "ml"
    derived = product(per_100_source="derived_from_serving", per_100=FULL, serving_size="25")
    assert derived.serving_size == Decimal("25")
    assert product().per_100.missing() == NUTRIENT_FIELDS  # 沒有可用的標示


def test_unknown_field_rejected():
    with pytest.raises(ValidationError):
        food(price="30")


def test_food_extra_fields_accepted():
    item = food(name_en="Banana", refuse_rate="38.5", data_category="sample_average")
    assert item.name_en == "Banana"
    assert item.refuse_rate == Decimal("38.5")
    assert item.data_category == "sample_average"
