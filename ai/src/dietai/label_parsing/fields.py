"""營養標示欄位解析：由 OCR 的文字行找出各欄位的數值與單位（規則式，不使用 LLM）。

數字一律由這裡的確定性程式從文字取出（根目錄 CLAUDE.md 規則 1），不採用任何模型輸出的數字。
比對前的正規化（實驗設計 8.2 節）固定為：

1. Unicode NFKC（全形英數、全形小數點轉半形），轉小寫，去除所有空白；
2. 單位統一：大卡／千卡 → ``kcal``、毫克 → ``mg``、公克／克 → ``g``、毫升 → ``ml``；
3. 數字中的逗號：後面剛好接三位數字視為千分位（``1,200``），否則視為小數點
   （``2,1``，常見的 OCR 誤讀）；逗號前只有一個 ``0`` 時一律是小數點（``0,500`` 為 0.5）；
4. 數值以十進位比較，``2.10`` 與 ``2.1`` 相同。

由 OCR 文字行取數值（``parse_fields``）時另用 ``normalize_line``：規則相同，
但**兩個數字之間的空白保留為一個空白**。標示上相鄰兩欄的數值以空白分隔，
OCR 漏掉或讀錯單位時（``1.5 9 5.0 g``，``g`` 讀成 ``9``），去除空白會讓兩欄黏成錯的數值
（``1.595``、``0g``）；保留空白則讀成三個值，由欄數或單位檢查擋下，不產生錯值。

欄位（``FIELDS``）依法規營養標示的項目：``serving_size``（每一份量）、``servings``（本包裝含幾份）
兩個表頭欄位，與熱量、蛋白質、脂肪、飽和脂肪、反式脂肪、碳水化合物、糖、鈉八個營養素欄位。
營養素可能有多欄（每份、每 100 公克），同一行中依出現順序取得各欄的數值；百分比（每日參考值）略過。

不猜（reader 模組說明）：

- 名稱相近的其他項目（不飽和脂肪、糖醇、添加糖等，``EXCLUDED_KEYWORDS``）不歸到任何欄位，
  也不會把它們的數值算給飽和脂肪或糖；它們同時是欄位的分界。
- 數值前面緊接疑似誤讀的字元（``O.5``、``.5``、``l2.0``：0 讀成 O、1 讀成 l、漏掉整數位），
  照字面會讀成另一個數（5、2），所以該欄位整個不取值，列在 ``ParsedFields.suspect``。
"""

from __future__ import annotations

import re
import unicodedata
from collections.abc import Iterable, Mapping, Sequence
from dataclasses import dataclass
from decimal import Decimal, InvalidOperation

HEADER_FIELDS = ("serving_size", "servings")
NUTRIENT_FIELDS = (
    "energy",
    "protein",
    "fat",
    "saturated_fat",
    "trans_fat",
    "carbohydrate",
    "sugar",
    "sodium",
)
FIELDS = (*HEADER_FIELDS, *NUTRIENT_FIELDS)
UNITS = ("kcal", "mg", "ml", "g", "份")
# 份數沒有寫單位時的預設單位
DEFAULT_UNITS: Mapping[str, str] = {"servings": "份"}

# 欄位名稱（正規化後：小寫、無空白）。同一位置以最長者優先，
# 「飽和脂肪」不會被當成「脂肪」、「servingsize」不會被當成「servings」。
KEYWORDS: Mapping[str, tuple[str, ...]] = {
    "serving_size": ("每一份量", "每份量", "每份重量", "servingsize"),
    "servings": ("本包裝含", "本包装含", "servingsperpackage", "servingsper", "servings"),
    "energy": ("熱量", "calories", "energy"),
    "protein": ("蛋白質", "protein"),
    "fat": ("脂肪", "totalfat", "fat"),
    "saturated_fat": ("飽和脂肪", "saturatedfat"),
    "trans_fat": ("反式脂肪", "transfat"),
    "carbohydrate": ("碳水化合物", "carbohydrates", "carbohydrate"),
    "sugar": ("糖", "sugars", "sugar"),
    "sodium": ("鈉", "sodium"),
}
# 名稱包含欄位名稱、但不是該欄位的項目（正規化後）：比對到時不歸到任何欄位。
# 「多元不飽和脂肪」含「飽和脂肪」、「polyunsaturatedfat」含「saturatedfat」、「糖醇」含「糖」；
# 只寫「不飽和」「unsaturated」時，後面的「脂肪」「fat」也一併吃掉，不會被當成脂肪
EXCLUDED_KEYWORDS = (
    "不飽和脂肪",
    "不飽和",
    "unsaturatedfat",
    "unsaturated",
    "糖醇",
    "sugaralcohols",
    "sugaralcohol",
    "添加糖",
    "addedsugars",
    "addedsugar",
)
_EXCLUDED = ""  # _find_keywords 中代表「不是任何欄位」的欄位名稱
_KEYWORDS_BY_LENGTH = sorted(
    [
        *((kw, field) for field, kws in KEYWORDS.items() for kw in kws),
        *((kw, _EXCLUDED) for kw in EXCLUDED_KEYWORDS),
    ],
    key=lambda x: -len(x[0]),
)
# 單位同義詞，依序替換（「毫克」「公克」要在「克」之前）
_UNIT_SYNONYMS = (
    ("大卡", "kcal"),
    ("千卡", "kcal"),
    ("毫克", "mg"),
    ("公克", "g"),
    ("毫升", "ml"),
    ("克", "g"),
)
# 數值後接單位；後面接 % 的是每日參考值百分比，略過
_QUANTITY = re.compile(r"(\d+(?:\.\d+)?)(kcal|mg|ml|g|份)?(%)?")
# 數值前一個字元若是 . 或這些字母，視為誤讀（0→o、1→l／i）；但單位結尾的 l（kcal、ml）除外，
# 例如「152kcal507kcal」中的 507 是正常的下一欄
_MISREAD_BEFORE = frozenset(".oli")
_UNIT_ENDINGS = ("kcal", "ml")
# 逗號前只有一個 0（前面不是數字或小數點）：一律是小數點，不是千分位
_ZERO_COMMA = re.compile(r"(?<![\d.])0,(?=\d)")
_THOUSANDS = re.compile(r"(?<=\d),(?=\d{3}(?!\d))")
_DECIMAL_COMMA = re.compile(r"(?<=\d),(?=\d)")
_SPACE_BETWEEN_DIGITS = re.compile(r"(?<=\d)\s+(?=\d)")
_GAP = "\x00"  # 正規化時暫代「數字之間的空白」，不會出現在 OCR 文字中


@dataclass(frozen=True)
class Quantity:
    """一個數值與單位。

    ``value`` 為十進位數，比較時 ``2.10 == 2.1``；``unit`` 為 ``UNITS`` 之一或空字串。
    """

    value: Decimal
    unit: str

    def __str__(self) -> str:
        return f"{_plain(self.value)}{self.unit}"


def normalize_text(text: str) -> str:
    """比對用的正規化：NFKC、小寫、去除空白、統一單位與小數點（見模組說明）。"""
    return _normalize(text, keep_number_gaps=False)


def normalize_line(text: str) -> str:
    """取數值用的正規化：同 ``normalize_text``，但兩個數字之間的空白保留為一個（見模組說明）。"""
    return _normalize(text, keep_number_gaps=True)


def _normalize(text: str, keep_number_gaps: bool) -> str:
    s = unicodedata.normalize("NFKC", text).lower()
    if keep_number_gaps:
        # 先把數字之間的空白換成暫代字元，去除其餘空白後再換回一個空白
        s = _SPACE_BETWEEN_DIGITS.sub(_GAP, s)
    s = re.sub(r"\s+", "", s).replace(_GAP, " ")
    for word, unit in _UNIT_SYNONYMS:
        s = s.replace(word, unit)
    s = _ZERO_COMMA.sub("0.", s)
    s = _THOUSANDS.sub("", s)
    return _DECIMAL_COMMA.sub(".", s)


def parse_quantity(text: str, default_unit: str = "") -> Quantity | None:
    """由一段文字取出第一個數值與單位（例如 ``"2.1 公克"`` → 2.1 g）；沒有數值時回傳 ``None``。

    沒有單位時用 ``default_unit``。百分比不算。
    """
    for q in _quantities(normalize_text(text), default_unit):
        return q
    return None


@dataclass(frozen=True)
class ParsedFields:
    """``parse_fields_detail`` 的結果。

    ``values``：欄位 → 依位置的數值（同 ``parse_fields``）；``suspect``：數值疑似誤讀、
    因此不取值的欄位（見模組說明），不會出現在 ``values``。
    """

    values: dict[str, list[Quantity]]
    suspect: frozenset[str]


def parse_fields(lines: Iterable[str]) -> dict[str, list[Quantity]]:
    """由 OCR 的文字行解析各欄位的數值（依出現順序，可有多欄）。

    同一行可有多個欄位（例如「每一份量 30 公克，本包裝含 6 份」），每個欄位取「它到下一個
    欄位名稱之間」的數值。同一欄位出現在多行時，以第一次有數值的那一行為準。
    找不到的欄位不會出現在結果中。以 ``normalize_line`` 正規化：以空白分隔的兩個數字不會黏在一起。
    數值疑似誤讀的欄位不取值（要知道是哪些欄位用 ``parse_fields_detail``）。
    """
    return parse_fields_detail(lines).values


def parse_fields_detail(lines: Iterable[str]) -> ParsedFields:
    """同 ``parse_fields``，另回傳數值疑似誤讀而不取值的欄位。

    疑似誤讀的欄位之後在其他行讀到數值也不取：同一個欄位有一行讀不清楚，就交給人確認。
    """
    out: dict[str, list[Quantity]] = {}
    suspect: set[str] = set()
    for line in lines:
        s = normalize_line(line)
        hits = _find_keywords(s)
        for i, (_, end, field) in enumerate(hits):
            if field == _EXCLUDED or field in suspect:
                continue
            stop = hits[i + 1][0] if i + 1 < len(hits) else len(s)
            segment = s[end:stop]
            if _misread(segment):
                suspect.add(field)
                out.pop(field, None)
                continue
            values = list(_quantities(segment, DEFAULT_UNITS.get(field, "")))
            if values and field not in out:
                out[field] = values
    return ParsedFields(out, frozenset(suspect))


def _misread(segment: str) -> bool:
    """``segment`` 中是否有數值緊接在疑似誤讀的字元之後（見模組說明）。"""
    for m in _QUANTITY.finditer(segment):
        before = segment[: m.start()]
        if not before or before[-1] not in _MISREAD_BEFORE or before.endswith(_UNIT_ENDINGS):
            continue
        # 連續的點是引導線（「蛋白質......2.1公克」），不是漏掉整數位
        if before.endswith(".."):
            continue
        return True
    return False


def _find_keywords(s: str) -> list[tuple[int, int, str]]:
    """由左到右找出欄位名稱（同一位置最長者優先、互不重疊），回傳（起點, 終點, 欄位）。

    ``EXCLUDED_KEYWORDS`` 的欄位為空字串：不是任何欄位，但仍是前一個欄位數值的分界。
    """
    hits: list[tuple[int, int, str]] = []
    i = 0
    while i < len(s):
        for kw, field in _KEYWORDS_BY_LENGTH:
            if s.startswith(kw, i):
                hits.append((i, i + len(kw), field))
                i += len(kw)
                break
        else:
            i += 1
    return hits


def _quantities(s: str, default_unit: str) -> Iterable[Quantity]:
    """依序產出正規化文字中的數值（略過百分比）。"""
    for m in _QUANTITY.finditer(s):
        if m.group(3):
            continue
        try:
            value = Decimal(m.group(1))
        except InvalidOperation:  # 正規式已保證是數字；防禦性檢查
            continue
        yield Quantity(value, m.group(2) or default_unit)


def _plain(value: Decimal) -> str:
    """不帶指數與多餘 0 的十進位字串（``2.10`` → ``"2.1"``、``1E+2`` → ``"100"``）。"""
    return format(value.normalize(), "f")


def format_fields(fields: Mapping[str, Sequence[Quantity]]) -> dict[str, list[str]]:
    """把解析結果轉成可寫成 JSON 的字串（例如 ``{"protein": ["2.1g", "7g"]}``）。"""
    return {k: [str(q) for q in v] for k, v in fields.items()}
