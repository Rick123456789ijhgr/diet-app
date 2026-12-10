from decimal import Decimal

import numpy as np
import pytest

from dietai.devtools.configs import ConfigError, config_from_override
from dietai.label_parsing import (
    LabelReadConfig,
    LabelReadWarning,
    OcrBox,
    Quantity,
    detect_columns,
    read_label,
    to_nutrition_label,
)
from dietai.preprocess import LabelConfig
from dietai.preprocess.types import PreprocessWarning

RAW = LabelConfig(
    enable_rectify=False,
    enable_glare=False,
    enable_denoise=False,
    enable_contrast=False,
    enable_binarize=False,
)
RAW_READ = LabelReadConfig(preprocess=RAW)

HEADER = ["營養標示", "每一份量 30 公克", "本包裝含 6 份"]
ROWS = [
    ("熱量", "152 大卡", "507 大卡"),
    ("蛋白質", "2.1 公克", "7.0 公克"),
    ("脂肪", "8.4 公克", "28.0 公克"),
    ("飽和脂肪", "3.2 公克", "10.7 公克"),
    ("反式脂肪", "0 公克", "0 公克"),
    ("碳水化合物", "17.0 公克", "56.7 公克"),
    ("糖", "1.5 公克", "5.0 公克"),
    ("鈉", "125 毫克", "417 毫克"),
]


def two_columns(column_header="每份 每100公克", rows=ROWS):
    return [*HEADER, column_header, *(" ".join(r) for r in rows)]


class FakeOcr:
    """把指定的文字行當成 OCR 結果（每行一個框，由上到下）。"""

    def __init__(self, lines, name="fake 1.0"):
        self.lines = lines
        self.name = name
        self.seen = None

    def __call__(self, img):
        self.seen = img
        return [OcrBox(t, 0, 30 * i, 100, 20, 0.9) for i, t in enumerate(self.lines)]


def image():
    return np.full((60, 80, 3), 200, dtype=np.uint8)


def q(value, unit):
    return Quantity(Decimal(value), unit)


def test_two_columns_are_assigned_to_their_basis():
    r = read_label(image(), FakeOcr(two_columns()), RAW_READ)
    assert r.columns == ("per_serving", "per_100g")
    assert len(r.cells) == 18  # 8 營養素 × 2 欄 + 2 個表頭欄位
    assert r.cells["serving_size", ""] == q("30", "g")
    assert r.cells["servings", ""] == q("6", "份")
    assert r.cells["protein", "per_serving"] == q("2.1", "g")
    assert r.cells["protein", "per_100g"] == q("7.0", "g")
    assert r.cells["sodium", "per_100g"] == q("417", "mg")
    assert r.warnings == ()
    assert r.checks and all(c.passed for c in r.checks)
    assert r.ocr_engine == "fake 1.0"
    assert [s.name for s in r.steps] == ["ocr", "parse_label"]


def test_daily_value_column_is_not_a_column():
    rows = [(n, a, "7.6%") for n, a, _ in ROWS]
    r = read_label(image(), FakeOcr(two_columns("每份 每日參考值百分比", rows)), RAW_READ)
    assert r.columns == ("per_serving",)
    assert r.cells["energy", "per_serving"] == q("152", "kcal")
    assert r.warnings == ()


@pytest.mark.parametrize(
    ("line", "expected"),
    [
        ("每份 每100公克", ("per_serving", "per_100g")),
        ("每 100 公克  每份", ("per_100g", "per_serving")),
        ("每份 每100毫升", ("per_serving", "per_100ml")),
        ("每份 每份提供每日參考值百分比", ("per_serving",)),
        ("Per serving  Per 100 g", ("per_serving", "per_100g")),
        ("每份 每份", ()),  # 同一基準兩次：歧義，不猜
    ],
)
def test_detect_columns(line, expected):
    assert detect_columns([*HEADER, line, "熱量 1 大卡"]) == expected


def test_header_field_line_is_not_a_column_header():
    # 「每一份量」含「每一份」，但它是表頭欄位（serving_size），不能當成欄基準
    assert detect_columns(["每一份量 30 公克", "熱量 152 大卡"]) == ()


def test_missing_header_leaves_basis_unknown():
    lines = [*HEADER, *(" ".join(r) for r in ROWS)]
    r = read_label(image(), FakeOcr(lines), RAW_READ)
    assert r.columns == ()
    assert LabelReadWarning.LABEL_BASIS_UNKNOWN in r.warnings
    # 營養素沒有基準就不填；表頭欄位照填；原始解析結果仍保留，供人工指定
    assert set(r.cells) == {("serving_size", ""), ("servings", "")}
    assert r.fields["energy"] == (q("152", "kcal"), q("507", "kcal"))
    assert r.checks == ()


def test_column_count_mismatch_skips_only_that_nutrient():
    rows = list(ROWS)
    rows[1] = ("蛋白質", "2.1 公克", "")  # 只讀到一個值
    r = read_label(image(), FakeOcr(two_columns(rows=rows)), RAW_READ)
    assert LabelReadWarning.LABEL_COLUMN_MISMATCH in r.warnings
    assert ("protein", "per_serving") not in r.cells
    assert ("fat", "per_serving") in r.cells
    # 少了蛋白質，兩欄都不齊全，不做驗證
    assert r.checks == ()


def test_misread_value_is_left_empty_with_warning():
    rows = list(ROWS)
    rows[1] = ("蛋白質", "O.5 公克", "1.7 公克")  # 0.5 的 0 讀成 O：照字面是 5 g
    r = read_label(image(), FakeOcr(two_columns(rows=rows)), RAW_READ)
    assert LabelReadWarning.LABEL_VALUE_SUSPECT in r.warnings
    assert "protein" not in r.fields
    assert ("protein", "per_serving") not in r.cells and ("protein", "per_100g") not in r.cells
    assert ("fat", "per_serving") in r.cells


def test_unit_mismatch_skips_the_whole_row():
    rows = list(ROWS)
    rows[2] = ("脂肪", "8.49", "28.0 公克")  # OCR 把 8.4g 讀成 8.49、漏掉單位
    r = read_label(image(), FakeOcr(two_columns(rows=rows)), RAW_READ)
    # 數字之間的空白保留，兩欄不會黏成錯值；第一格沒有單位，整列不填
    assert r.fields["fat"] == (q("8.49", ""), q("28.0", "g"))
    assert LabelReadWarning.LABEL_UNIT_MISMATCH in r.warnings
    assert ("fat", "per_serving") not in r.cells and ("fat", "per_100g") not in r.cells
    assert ("protein", "per_100g") in r.cells


def test_unit_misread_as_digit_is_not_glued_to_next_column():
    # PaddleOCR 實際讀到的行（E2 冒煙）：每份的 g 讀成 9。不保留空白時會變成 1.595、0g（錯值）
    rows = list(ROWS)
    rows[6] = ("糖", "1.5 9", "5.0 公克")
    r = read_label(image(), FakeOcr(two_columns(rows=rows)), RAW_READ)
    assert r.fields["sugar"] == (q("1.5", ""), q("9", ""), q("5.0", "g"))
    assert LabelReadWarning.LABEL_COLUMN_MISMATCH in r.warnings
    assert ("sugar", "per_serving") not in r.cells and ("sugar", "per_100g") not in r.cells
    assert r.cells["protein", "per_serving"] == q("2.1", "g")


def test_energy_must_be_kcal():
    rows = list(ROWS)
    rows[0] = ("熱量", "152 公克", "507 公克")
    r = read_label(image(), FakeOcr(two_columns(rows=rows)), RAW_READ)
    assert ("energy", "per_serving") not in r.cells
    assert LabelReadWarning.LABEL_UNIT_MISMATCH in r.warnings


def test_failed_check_only_warns_and_keeps_values():
    rows = list(ROWS)
    rows[0] = ("熱量", "1520 大卡", "507 大卡")  # 多讀一個 0
    r = read_label(image(), FakeOcr(two_columns(rows=rows)), RAW_READ)
    assert r.cells["energy", "per_serving"] == q("1520", "kcal")
    failed = [c.rule for c in r.checks if not c.passed]
    assert failed == ["atwater"]


def test_check_tolerances_come_from_config():
    rows = list(ROWS)
    rows[0] = ("熱量", "175 大卡", "507 大卡")  # 推算 152，差 15%
    lines = two_columns(rows=rows)
    loose = read_label(image(), FakeOcr(lines), RAW_READ)
    strict = read_label(image(), FakeOcr(lines), LabelReadConfig(RAW, atwater_rel_tol=0.05))
    assert all(c.passed for c in loose.checks)
    assert [c.rule for c in strict.checks if not c.passed] == ["atwater"]


def test_per_100ml_is_validated_as_per_100():
    r = read_label(image(), FakeOcr(two_columns("每份 每100毫升")), RAW_READ)
    assert r.columns == ("per_serving", "per_100ml")
    label = to_nutrition_label(r.cells)
    assert label is not None and label.per_100g is not None
    assert label.per_100g.energy_kcal == 507


def test_no_fields():
    r = read_label(image(), FakeOcr(["營養標示"]), RAW_READ)
    assert r.warnings == (LabelReadWarning.LABEL_NO_FIELDS,)
    assert r.cells == {} and r.checks == ()


def test_default_preprocess_falls_back_to_original_image():
    img = image()
    before = img.copy()
    ocr = FakeOcr(two_columns())
    r = read_label(img, ocr)
    np.testing.assert_array_equal(img, before)  # 不修改輸入
    assert PreprocessWarning.LABEL_NOT_LOCATED in r.warnings
    assert r.quad is None and len(r.cells) == 18  # 找不到表格仍照常讀取
    assert ocr.seen is r.image
    assert r.steps[0].name == "locate_label_quad" and r.steps[-1].name == "parse_label"


def test_invalid_image():
    with pytest.raises(ValueError):
        read_label(np.zeros((4, 4), dtype=np.float32), FakeOcr([]))


def test_config_from_json_override():
    cfg = config_from_override(
        LabelReadConfig, {"preprocess": {"enable_rectify": False}, "line_overlap": 0.6}
    )
    assert cfg.preprocess == LabelConfig(enable_rectify=False)
    assert cfg.line_overlap == 0.6
    with pytest.raises(ValueError, match="line_overlap"):
        LabelReadConfig(line_overlap=0)
    with pytest.raises(ValueError, match="atwater_rel_tol"):
        LabelReadConfig(atwater_rel_tol=-0.1)


@pytest.mark.parametrize(
    ("override", "field"),
    [
        # NaN 會讓 Atwater 檢查永遠不過、Infinity 永遠通過，等於關掉一致性檢查
        ({"atwater_abs_tol": float("nan")}, "atwater_abs_tol"),
        ({"atwater_rel_tol": float("inf")}, "atwater_rel_tol"),
        ({"serving_rel_tol": float("nan")}, "serving_rel_tol"),
        ({"line_overlap": float("nan")}, "line_overlap"),
        # 巢狀的前處理設定也逐欄檢查型別與範圍，錯誤欄位帶 preprocess. 前綴
        ({"preprocess": {"enable_rectify": "no"}}, "preprocess.enable_rectify"),
        ({"preprocess": {"clahe_tile": 8.5}}, "preprocess.clahe_tile"),
        ({"preprocess": {"clahe_tile": True}}, "preprocess.clahe_tile"),
        ({"preprocess": {"clahe_clip": float("nan")}}, "preprocess.clahe_clip"),
        ({"preprocess": {"no_such_field": 1}}, "preprocess.no_such_field"),
        ({"preprocess": None}, "preprocess"),
        ({"preprocess": []}, "preprocess"),
    ],
)
def test_config_override_rejects_invalid_values(override, field):
    with pytest.raises(ConfigError) as info:
        config_from_override(LabelReadConfig, override)
    assert info.value.field == field


def test_config_rejects_non_finite_and_bad_preprocess_when_built_directly():
    with pytest.raises(ValueError, match="atwater_abs_tol"):
        LabelReadConfig(atwater_abs_tol=float("nan"))
    with pytest.raises(TypeError, match="preprocess"):
        LabelReadConfig(preprocess=None)  # type: ignore[arg-type]
    # 程式直接以字典建構仍可用（研究腳本的退路）
    assert LabelReadConfig(preprocess={"enable_rectify": False}).preprocess == LabelConfig(  # type: ignore[arg-type]
        enable_rectify=False
    )


def test_synthetic_label_has_both_columns():
    # 合成標示（synthetic.nutrition_label）畫了欄標題與每 100 公克欄：理想 OCR 下 18 格全部確定
    from dietai.synthetic.datasets import LABEL_TRUTH
    from dietai.synthetic.scenes import label_text_lines

    r = read_label(image(), FakeOcr(label_text_lines()), RAW_READ)
    assert r.columns == ("per_serving", "per_100g")
    assert len(r.cells) == 18
    assert r.cells["energy", "per_100g"] == q("507", "kcal")
    assert r.columns == tuple(LABEL_TRUTH["columns"])
    assert LabelReadWarning.LABEL_BASIS_UNKNOWN not in r.warnings
    assert all(c.passed for c in r.checks), r.checks


def test_serving_rel_tol_is_marked_unused():
    # 淨重尚未解析，「每份×份數＝淨重」的檢查不會執行：不可列為可校準，表單說明要寫明（AI-5）
    from dietai.preprocess.config import param_info

    info = param_info(LabelReadConfig)["serving_rel_tol"]
    assert not info.calibrate
    assert info.help.startswith("尚未使用")
