from decimal import Decimal

import pytest

from dietai.label_parsing import (
    FIELDS,
    OcrBox,
    Quantity,
    format_fields,
    group_lines,
    normalize_line,
    normalize_text,
    parse_fields,
    parse_fields_detail,
    parse_quantity,
)

# 典型的台灣營養標示（兩欄：每份、每 100 公克），OCR 已排成文字行
TW_LINES = [
    "營養標示",
    "每一份量 30 公克",
    "本包裝含 6 份",
    "每份 每100公克",
    "熱量 152 大卡 507 大卡",
    "蛋白質 2.1 公克 7.0 公克",
    "脂肪 8.4 公克 28.0 公克",
    "飽和脂肪 3.2 公克 10.7 公克",
    "反式脂肪 0 公克 0 公克",
    "碳水化合物 17.0 公克 56.7 公克",
    "糖 1.5 公克 5.0 公克",
    "鈉 125 毫克 417 毫克",
]


def q(value: str, unit: str) -> Quantity:
    return Quantity(Decimal(value), unit)


@pytest.mark.parametrize(
    ("raw", "expected"),
    [
        ("２．１　公克", "2.1g"),  # 全形數字、小數點、空白
        ("152 大卡", "152kcal"),
        ("152 千卡", "152kcal"),
        ("125 毫克", "125mg"),
        ("250 毫升", "250ml"),
        ("30克", "30g"),
        ("1,200 毫克", "1200mg"),  # 千分位
        ("2,1 g", "2.1g"),  # OCR 把小數點讀成逗號
        ("Saturated Fat", "saturatedfat"),
    ],
)
def test_normalize_text(raw, expected):
    assert normalize_text(raw) == expected


@pytest.mark.parametrize(
    ("raw", "expected"),
    [
        ("1.5 9 5.0 g", "1.5 9 5.0g"),  # 數字之間的空白保留為一個
        ("8.4 公克  28.0 公克", "8.4g28.0g"),  # 單位與數字之間照常去除
        ("Per 100 g", "per100g"),
        ("每 100 公克", "每100g"),
        ("蛋 白 質 2.1\t7.0 公克", "蛋白質2.1 7.0g"),
        ("１．５　５．０", "1.5 5.0"),  # 全形空白也算
        ("1,200 毫克", "1200mg"),
    ],
)
def test_normalize_line_keeps_gaps_between_numbers(raw, expected):
    assert normalize_line(raw) == expected
    # 比對用的 normalize_text 仍去除所有空白（實驗設計 8.2 節）
    assert normalize_text(raw) == expected.replace(" ", "")


def test_parse_quantity():
    assert parse_quantity("2.10 公克") == q("2.1", "g")  # 十進位比較：2.10 == 2.1
    assert str(parse_quantity("7.0公克")) == "7g"
    assert parse_quantity("6", default_unit="份") == q("6", "份")
    assert parse_quantity("15%") is None  # 每日參考值百分比不算
    assert parse_quantity("未檢出") is None


def test_parse_two_column_taiwan_label():
    fields = parse_fields(TW_LINES)
    assert set(fields) == set(FIELDS)
    assert fields["serving_size"] == [q("30", "g")]
    assert fields["servings"] == [q("6", "份")]
    assert fields["energy"] == [q("152", "kcal"), q("507", "kcal")]
    # 「飽和脂肪」「反式脂肪」不會被當成「脂肪」
    assert fields["fat"] == [q("8.4", "g"), q("28", "g")]
    assert fields["saturated_fat"] == [q("3.2", "g"), q("10.7", "g")]
    assert fields["trans_fat"] == [q("0", "g"), q("0", "g")]
    assert fields["sodium"] == [q("125", "mg"), q("417", "mg")]
    assert format_fields(fields)["protein"] == ["2.1g", "7g"]


def test_parse_header_on_one_line_and_percent_column():
    fields = parse_fields(["每一份量30公克，本包裝含6份", "熱量 152大卡 8%", "鈉 125毫克 6%"])
    assert fields["serving_size"] == [q("30", "g")]
    assert fields["servings"] == [q("6", "份")]
    assert fields["energy"] == [q("152", "kcal")]
    assert fields["sodium"] == [q("125", "mg")]


def test_parse_english_label_and_first_occurrence_wins():
    lines = [
        "Serving size 30 g",
        "Servings 6",
        "Calories 152 kcal",
        "Total Fat 8.4 g",
        "  Saturated fat 3.2 g",
        "Sugars 1.5 g",
        "Calories 999 kcal",  # 同一欄位再出現時以第一次為準
        "Protein",  # 沒有數值的行不算
        "Protein 2.1 g",
    ]
    fields = parse_fields(lines)
    assert fields["serving_size"] == [q("30", "g")]  # 「servingsize」不會被當成「servings」
    assert fields["servings"] == [q("6", "份")]
    assert fields["energy"] == [q("152", "kcal")]
    assert fields["fat"] == [q("8.4", "g")]
    assert fields["saturated_fat"] == [q("3.2", "g")]
    assert fields["sugar"] == [q("1.5", "g")]
    assert fields["protein"] == [q("2.1", "g")]


def test_group_lines_merges_boxes_on_the_same_row():
    boxes = [
        OcrBox("2.1公克", 300, 52, 80, 20),
        OcrBox("蛋白質", 10, 50, 60, 22),
        OcrBox("熱量", 10, 20, 40, 22),
        OcrBox("152大卡", 300, 18, 80, 20),
        OcrBox("營養標示", 100, -10, 120, 24),
    ]
    assert group_lines(boxes) == ["營養標示", "熱量 152大卡", "蛋白質 2.1公克"]
    assert parse_fields(group_lines(boxes))["protein"] == [q("2.1", "g")]
    assert group_lines([]) == []
    with pytest.raises(ValueError):
        group_lines(boxes, overlap=0)


def test_synthetic_label_rows_parse_completely():
    # 合成營養標示（synthetic.nutrition_label）的每一列都能解析，供合成資料演練整套流程
    from dietai.synthetic.scenes import label_text_lines

    fields = parse_fields(label_text_lines())
    assert set(fields) == set(FIELDS)
    assert fields["energy"] == [q("152", "kcal"), q("507", "kcal")]
    assert fields["servings"] == [q("6", "份")]


# ---- OCR 誤讀與名稱相近的項目（第二輪審查 LB-1）：對不上就不填，不猜 ----


@pytest.mark.parametrize(
    "line",
    [
        "蛋白質 O.5公克 1.7公克",  # 0 讀成 O：照字面是 5 g
        "蛋白質 .5公克 1.7公克",  # 漏掉整數位
        "蛋白質 l2.0公克 1.7公克",  # 1 讀成 l：照字面是 2 g
        "Protein i2g 7g",  # 1 讀成 i
    ],
)
def test_misread_digit_leaves_field_empty(line):
    detail = parse_fields_detail([line, "脂肪 8.4 公克 28.0 公克"])
    assert "protein" not in detail.values
    assert detail.suspect == {"protein"}
    # 其他欄位照常
    assert detail.values["fat"] == [q("8.4", "g"), q("28.0", "g")]
    assert "protein" not in parse_fields([line])


def test_suspect_field_is_not_filled_from_a_later_line():
    detail = parse_fields_detail(["蛋白質 O.5公克", "蛋白質 0.5公克"])
    assert detail.suspect == {"protein"} and "protein" not in detail.values


@pytest.mark.parametrize(
    ("line", "field", "expected"),
    [
        # 單位結尾的 l（kcal、ml）後面接下一欄的數字，是正常的
        ("熱量 152 大卡 507 大卡", "energy", [q("152", "kcal"), q("507", "kcal")]),
        ("Calories 152kcal 507kcal", "energy", [q("152", "kcal"), q("507", "kcal")]),
        ("每一份量 250 毫升", "serving_size", [q("250", "ml")]),
        # 引導線的連續點不算誤讀
        ("蛋白質.......2.1公克", "protein", [q("2.1", "g")]),
    ],
)
def test_not_misread(line, field, expected):
    detail = parse_fields_detail([line])
    assert detail.values[field] == expected
    assert not detail.suspect


@pytest.mark.parametrize(
    "lines",
    [
        ["多元不飽和脂肪 1.1 公克", "飽和脂肪 3.2 公克"],
        ["單元不飽和脂肪 1.1 公克", "飽和脂肪 3.2 公克"],
        ["Polyunsaturated Fat 1.1g", "Saturated Fat 3.2g"],
        ["Monounsaturated Fat 1.1g", "Saturated Fat 3.2g"],
        ["飽和脂肪 3.2 公克 不飽和脂肪 1.1 公克"],  # 同一行：不飽和脂肪是分界
    ],
)
def test_unsaturated_fat_is_not_saturated_fat(lines):
    out = parse_fields(lines)
    assert out["saturated_fat"] == [q("3.2", "g")]
    assert "fat" not in out


@pytest.mark.parametrize("lines", [["多元不飽和脂肪 1.1 公克"], ["Polyunsaturated Fat 1.1g"]])
def test_only_unsaturated_fat_reads_nothing(lines):
    # 真正的飽和脂肪那行沒讀到時，不改用不飽和脂肪的數值
    assert parse_fields(lines) == {}


@pytest.mark.parametrize(
    "lines",
    [
        ["糖醇 4 公克", "糖 1.5 公克"],
        ["Sugar Alcohol 4g", "Sugars 1.5g"],
        ["添加糖 4 公克", "糖 1.5 公克"],
        ["Includes 4g Added Sugars", "Total Sugars 1.5g"],
    ],
)
def test_sugar_alcohol_and_added_sugar_are_not_sugar(lines):
    assert parse_fields(lines)["sugar"] == [q("1.5", "g")]
    assert "sugar" not in parse_fields(lines[:1])


@pytest.mark.parametrize(
    ("raw", "expected"),
    [("0,500", "0.500"), ("0,5", "0.5"), ("1,200", "1200"), ("10,500", "10500"), ("2,1", "2.1")],
)
def test_comma_after_lone_zero_is_decimal_point(raw, expected):
    assert normalize_text(raw) == expected
