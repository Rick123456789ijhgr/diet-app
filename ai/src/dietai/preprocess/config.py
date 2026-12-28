"""前處理的所有門檻與參數。

數值皆為合理預設值，標示「待校準」者須由研究組以標記照片（100–200 張）校準，
校準時不得使用 test split（見根目錄 CLAUDE.md 規則 7）。

每個欄位以 ``param()`` 宣告，附上中文名稱、英文名稱、說明、合理範圍與是否待校準，
工作台（``workbench/``，經 ``dietai.devtools.schema``）依此自動產生參數表單，
PR 的「待校準清單」也可由此列出。
"""

from __future__ import annotations

import math
from collections.abc import Mapping
from dataclasses import dataclass, field, fields
from typing import Any, TypeVar

from dietai.preprocess.types import CodeFormat, Rung

# param() 的預設值型別：只支援純量欄位（工作台表單與 config_from_override 的型別檢查都以此為準）
T = TypeVar("T", int, float, bool)

# ---------------------------------------------------------------- 欄位描述資料（工作台表單用）


@dataclass(frozen=True)
class ParamInfo:
    """設定欄位的描述資料（只用於說明與介面，不影響計算）。"""

    label: str  # 中文名稱
    label_en: str  # 英文名稱（輔助）
    help: str
    min: float | None = None
    max: float | None = None
    step: float | None = None
    calibrate: bool = False  # True 表示數值待校準
    group: str = ""  # 介面分組代碼，例如 "blur"、"exposure"


def param(
    default: T,
    label: str,
    label_en: str,
    help: str,
    *,
    min: float | None = None,
    max: float | None = None,
    step: float | None = None,
    calibrate: bool = False,
    group: str = "",
) -> T:
    """宣告一個帶描述資料的設定欄位。

    ``min``／``max``／``step`` 只供工作台表單使用，不做檢查；數值是否合法由各設定類別的
    ``__post_init__`` 負責，兩者須自行保持一致。
    """
    info = ParamInfo(label, label_en, help, min, max, step, calibrate, group)
    # dataclasses.field() 的回傳型別是 Field，這裡標成 T，讓型別檢查器把欄位視為 int／float／bool
    result: T = field(default=default, metadata={"info": info})
    return result


def param_info(cfg_cls: type[Any]) -> dict[str, ParamInfo]:
    """取得設定 dataclass 各欄位的 ``ParamInfo``；未以 ``param()`` 宣告的欄位略過。"""
    return {f.name: f.metadata["info"] for f in fields(cfg_cls) if "info" in f.metadata}


def check_finite(cfg: Any) -> None:
    """小數欄位（含小數序列）不得為 NaN 或 ±inf。

    JSON 讀得進 ``NaN``／``Infinity``，而單邊比較（如 ``x <= 0``）遇到 NaN 一律為 False，
    會讓不合法的值通過其他檢查。各設定類別的 ``__post_init__`` 一開始就呼叫。
    """
    for f in fields(cfg):
        value = getattr(cfg, f.name)
        items = value if isinstance(value, tuple) else (value,)
        if any(isinstance(v, float) and not math.isfinite(v) for v in items):
            raise ValueError(f"{f.name} 必須為有限數值，收到 {value!r}")


def check_param_ranges(cfg: Any, skip: tuple[str, ...] = ()) -> None:
    """數值欄位須落在 ``param()`` 宣告的 min／max（工作台表單的範圍）內；``skip`` 的欄位不檢查。

    供欄位多半是「強度」、超出表單範圍就沒有意義又可能耗盡資源的設定使用（例如 ``Degradation``）。
    """
    for name, info in param_info(type(cfg)).items():
        value = getattr(cfg, name)
        if name in skip or isinstance(value, bool) or not isinstance(value, int | float):
            continue
        if (info.min is not None and value < info.min) or (
            info.max is not None and value > info.max
        ):
            raise ValueError(f"{name} 必須介於 {info.min:g} 與 {info.max:g}，收到 {value}")


# 以下各設定類別皆為 frozen dataclass：建立後不可修改，可安全共用與比較相等。
# 驗證集中在 __post_init__，無論由程式、JSON 覆寫或工作台建立都會經過同一套檢查。

# ---------------------------------------------------------------- 共通品質檢查


@dataclass(frozen=True)
class QualityConfig:
    """共通品質檢查（``dietai.preprocess.quality``）的參數。"""

    # 模糊：blur_min 是在縮放到 blur_short_side 後量得的分數，改了 blur_short_side 須重新校準
    blur_short_side: int = param(
        480,
        "模糊計算短邊",
        "Blur short side",
        "計算模糊分數前先把影像縮放到此短邊（像素），使不同解析度的分數可比較。",
        min=64,
        max=2160,
        step=16,
        group="blur",
    )
    blur_min: float = param(
        100.0,
        "模糊下限",
        "Blur min",
        "拉普拉斯變異數低於此值視為過於模糊。",
        min=0.0,
        max=2000.0,
        step=5.0,
        calibrate=True,
        group="blur",
    )
    # 曝光：每側各有「像素灰階門檻」與「像素比例上限」兩個參數；須 dark_level <= bright_level
    dark_level: int = param(
        30,
        "過暗灰階",
        "Dark level",
        "灰階值低於此值的像素視為過暗。",
        min=0,
        max=255,
        step=1,
        calibrate=True,
        group="exposure",
    )
    dark_ratio_max: float = param(
        0.5,
        "過暗比例上限",
        "Dark ratio max",
        "過暗像素比例超過此值時警告。",
        min=0.0,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="exposure",
    )
    bright_level: int = param(
        225,
        "過亮灰階",
        "Bright level",
        "灰階值高於此值的像素視為過亮。",
        min=0,
        max=255,
        step=1,
        calibrate=True,
        group="exposure",
    )
    bright_ratio_max: float = param(
        0.5,
        "過亮比例上限",
        "Bright ratio max",
        "過亮像素比例超過此值時警告。注意白色包裝可能大面積超過過亮灰階。",
        min=0.0,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="exposure",
    )
    # 解析度：以原圖短邊判斷，與 blur_short_side（計算用縮放尺寸）無關
    min_short_side: int = param(
        480,
        "最小短邊",
        "Min short side",
        "影像短邊低於此值（像素）時警告解析度不足。",
        min=1,
        max=4320,
        step=1,
        calibrate=True,
        group="resolution",
    )

    # 自適應策略的品質量測值（features.measure_features）；check_quality 不使用。
    # 量測值的定義改了，依它校準的規則門檻（adaptive）要重新調整
    feature_impulse_diff: int = param(
        64,
        "脈衝雜訊差值",
        "Impulse diff",
        "與 3×3 中值濾波結果相差超過此灰階值的像素視為脈衝（椒鹽）雜訊，計入 impulse_ratio。",
        min=1,
        max=255,
        step=1,
        group="features",
    )
    feature_background_short_side: int = param(
        64,
        "背景光線短邊",
        "Background short side",
        "估計背景光線時先縮小到此短邊（像素），再做大範圍高斯模糊，計算 illumination。",
        min=8,
        max=512,
        step=8,
        group="features",
    )
    feature_background_sigma: float = param(
        0.08,
        "背景模糊比例",
        "Background sigma",
        "背景光線的高斯模糊 sigma，為上方短邊的比例；須遠大於條碼線條與文字。",
        min=0.01,
        max=0.5,
        step=0.01,
        group="features",
    )
    feature_glare_level: int = param(
        250,
        "反光灰階",
        "Glare level",
        "灰階達此值（接近飽和）的連通區域才可能算反光，計入 glare_ratio。"
        "不用過亮灰階：白紙與白色包裝本身就高於它。",
        min=1,
        max=255,
        step=1,
        group="features",
    )
    feature_glare_min_area: float = param(
        0.002,
        "反光最小面積",
        "Glare min area",
        "近飽和連通區域的面積至少為量測影像面積的此比例才算反光（濾掉細小亮點）。",
        min=0.0,
        max=0.1,
        step=0.001,
        group="features",
    )

    def __post_init__(self) -> None:
        """檢查數值範圍與欄位之間的大小關係；不合法時丟 ``ValueError``。"""
        check_finite(self)
        if self.min_short_side <= 0:
            raise ValueError("min_short_side 必須為正整數")
        # 上限同表單：模糊分數前會把影像縮放到這個短邊，過大的值會放大到記憶體不足
        if not 64 <= self.blur_short_side <= 2160:
            raise ValueError(f"blur_short_side 必須介於 64 與 2160，收到 {self.blur_short_side}")
        if not 0 <= self.dark_level <= self.bright_level <= 255:
            raise ValueError("須滿足 0 <= dark_level <= bright_level <= 255")
        for name in ("dark_ratio_max", "bright_ratio_max"):
            if not 0.0 <= getattr(self, name) <= 1.0:
                raise ValueError(f"{name} 必須介於 0 與 1")
        # 量測值參數（範圍同表單）
        for name, lo, hi in (
            ("feature_impulse_diff", 1, 255),
            ("feature_background_short_side", 8, 512),
            ("feature_background_sigma", 0.01, 0.5),
            ("feature_glare_level", 1, 255),
            ("feature_glare_min_area", 0.0, 0.1),
        ):
            if not lo <= getattr(self, name) <= hi:
                raise ValueError(f"{name} 必須介於 {lo} 與 {hi}，收到 {getattr(self, name)}")


# ---------------------------------------------------------------- 條碼與發票 QR


@dataclass(frozen=True)
class ZxingConfig:
    """``decoders.ZxingDecoder`` 的參數：zxing-cpp 內建的額外嘗試。

    預設與 zxing-cpp 相同（全部開啟），上線時最實用；E1 消融實驗可關閉，
    以量測前處理階梯本身的貢獻。
    """

    try_rotate: bool = param(
        True,
        "嘗試 90° 旋轉",
        "Try rotate",
        "解碼器自行嘗試 90°／270° 方向（不含任意角度）。",
        group="zxing",
    )
    try_downscale: bool = param(
        True,
        "嘗試縮小",
        "Try downscale",
        "解碼器自行嘗試縮小後的版本。",
        group="zxing",
    )
    try_invert: bool = param(
        True,
        "嘗試反色",
        "Try invert",
        "解碼器自行嘗試黑白反轉（淺色條碼印在深色底）。",
        group="zxing",
    )


# 預設階梯順序。sharpen 放最後：E1 發現它會把模糊／縮小的條碼讀成另一個檢查碼正確的
# EAN-13；放最後時只在其他階都失敗才執行，不會搶先於其他階的正確結果（2026-10-12 決定）。
DEFAULT_RUNGS: tuple[Rung, ...] = (
    Rung.RAW,
    Rung.GRAY,
    Rung.BINARIZE,
    Rung.DENOISE,
    Rung.DESKEW,
    Rung.MULTISCALE,
    Rung.SHARPEN,
)

# 疊加流程可用的步驟：只改像素的處理、旋轉校正、帶參數的縮放與旋轉，以及定位條碼
# （原圖、灰階、疊加流程本身不行）。定位條碼只能是第一步，之後只能接只改像素的處理（見
# ``check_pipeline``）：後續步驟作用在拼接後的裁切上。
PIPELINE_STEPS: tuple[Rung, ...] = (
    Rung.BINARIZE,
    Rung.OTSU,
    Rung.CLAHE,
    Rung.SHARPEN,
    Rung.DENOISE,
    Rung.DESKEW,
    Rung.MULTISCALE,
    Rung.ROTATE,
    Rung.LOCATE,
)
# 只改像素、不改幾何的步驟；定位條碼之後只能接這些
PIXEL_STEPS: frozenset[Rung] = frozenset(
    {Rung.BINARIZE, Rung.OTSU, Rung.CLAHE, Rung.SHARPEN, Rung.DENOISE}
)
# 參數可省略的步驟：``locate``（沿用 ``locate_pad``）或 ``locate:1.8``（框放大 1.8 倍）
OPTIONAL_PARAM_STEPS: frozenset[Rung] = frozenset({Rung.LOCATE})
# 疊加流程中必須帶參數的步驟，寫成「步驟:參數」：``multiscale:0.5``（縮放倍率）、
# ``rotate:90``（逆時針旋轉的角度）；其他步驟不帶參數
PARAM_STEPS: frozenset[Rung] = frozenset({Rung.MULTISCALE, Rung.ROTATE})
_EXAMPLE = {Rung.MULTISCALE: "0.5", Rung.ROTATE: "90"}


def parse_pipeline_step(token: str) -> tuple[Rung, float | None]:
    """疊加流程的一個步驟代碼 → （步驟, 參數）。不合法時丟 ``ValueError``。

    ``multiscale:0.5`` 的倍率須大於 0、不等於 1、不超過 ``MAX_SCALE``；
    ``rotate:90`` 的角度須在 (-180, 180] 且不為 0；
    ``locate:1.8`` 的放大倍數須在 [1, 3]（也可寫 ``locate``，沿用設定的 ``locate_pad``）。
    """
    name, sep, arg = str(token).partition(":")
    step = Rung(name)
    if step not in PIPELINE_STEPS:
        allowed = [s.value for s in PIPELINE_STEPS]
        raise ValueError(f"疊加流程不能含 {name}；可用步驟：{allowed}")
    if step in OPTIONAL_PARAM_STEPS and not sep:
        return step, None
    if step not in PARAM_STEPS and step not in OPTIONAL_PARAM_STEPS:
        if sep:
            raise ValueError(f"疊加流程步驟 {name} 不帶參數，收到 {token}")
        return step, None
    if not arg:
        raise ValueError(f"疊加流程步驟 {name} 須帶參數，例如 {name}:{_EXAMPLE[step]}")
    try:
        value = float(arg)
    except ValueError as e:
        raise ValueError(f"疊加流程步驟的參數須為數字，收到 {token}") from e
    if step is Rung.MULTISCALE:
        check_scale(value)
    elif step is Rung.LOCATE:
        check_pad(value)
    else:
        check_angle(value)
    return step, value


def pipeline_step_token(step: Rung, value: float | None = None) -> str:
    """步驟與參數 → 正規化的步驟代碼（``denoise``、``multiscale:0.5``、``rotate:-45``）。"""
    return step.value if value is None else f"{step.value}:{value:g}"


# 縮放倍率的上限：倍率會放大整張影像，過大的值會記憶體不足（工程防護上限，不是校準門檻）
MAX_SCALE = 4.0


def check_scale(value: float) -> None:
    """縮放倍率須大於 0、不等於 1（倍率 1 等於原圖，已由其他階涵蓋）且不超過 ``MAX_SCALE``。"""
    if not math.isfinite(value) or value <= 0 or value == 1 or value > MAX_SCALE:
        raise ValueError(f"縮放倍率須大於 0、不等於 1 且不超過 {MAX_SCALE:g}，收到 {value}")


def check_pad(value: float) -> None:
    """定位框的放大倍數須在 [1, 3]。"""
    if not math.isfinite(value) or not 1 <= value <= 3:
        raise ValueError(f"定位框的放大倍數須在 1 到 3 之間，收到 {value}")


def check_pipeline(steps: tuple[str, ...]) -> None:
    """一條疊加流程中，縮放與旋轉各最多一步；定位條碼只能是第一步，之後只能接只改像素的處理。

    兩次縮放可合成一次（倍率相乘）、兩次旋轉可合成一次（角度相加），重複沒有意義，
    而且結果紀錄的參數鍵（``multiscale.factor``、``rotate.angle``）每種只有一個。
    """
    parsed = [parse_pipeline_step(s)[0] for s in steps]
    for kind in (Rung.MULTISCALE, Rung.ROTATE):
        if parsed.count(kind) > 1:
            names = [str(s) for s in steps]
            raise ValueError(f"一條疊加流程中 {kind.value} 最多一步（可合成一步），收到 {names}")
    if Rung.LOCATE not in parsed:
        return
    if parsed[0] is not Rung.LOCATE or parsed.count(Rung.LOCATE) > 1:
        raise ValueError(f"定位條碼只能是疊加流程的第一步，收到 {[str(s) for s in steps]}")
    if any(s not in PIXEL_STEPS for s in parsed[1:]):
        allowed = sorted(s.value for s in PIXEL_STEPS)
        names = [str(s) for s in steps]
        raise ValueError(f"定位條碼之後只能接只改像素的處理 {allowed}，收到 {names}")


def check_angle(value: float) -> None:
    """旋轉角度（逆時針、度）須在 (-180, 180] 且不為 0。"""
    if not math.isfinite(value) or not -180 < value <= 180 or value == 0:
        raise ValueError(f"旋轉角度須在 (-180, 180] 且不為 0，收到 {value}")


# 預設的疊加流程：實驗設計表 6.4 中適用於條碼的 C-01～C-05（去噪＝中值濾波、二值化＝自適應）。
# 預設階梯不含 pipeline 階，上線行為不受影響；E1 以設定檔啟用。
DEFAULT_PIPELINES: tuple[tuple[Rung, ...], ...] = (
    (Rung.DENOISE, Rung.BINARIZE),
    (Rung.CLAHE, Rung.BINARIZE),
    (Rung.CLAHE, Rung.DENOISE),
    (Rung.DENOISE, Rung.CLAHE, Rung.BINARIZE),
    (Rung.DESKEW, Rung.DENOISE, Rung.BINARIZE),
)

# 預設採用的格式：台灣零售商品條碼（EAN-13 為主，含 EAN-8 與 UPC-A）。不收 UPC-E：
# E1 發現斜拍的 EAN-13 會被部分掃描成合法的 UPC-E（2026-10-12 決定）。
RETAIL_FORMATS: tuple[CodeFormat, ...] = (CodeFormat.EAN13, CodeFormat.EAN8, CodeFormat.UPCA)


@dataclass(frozen=True)
class LadderConfig:
    """條碼逐步升級（``barcode.decode_with_ladder``）的參數。

    ``rungs`` 決定嘗試的階與順序（最終順序由 E1 結果決定，見任務書第 10 節）；
    ``scales`` 為多尺度階依序嘗試的倍率；``accept_formats`` 為採用的條碼格式
    （預設 ``RETAIL_FORMATS``，空 = 全部），其他格式的結果歸入 ``rejected``——例如斜拍的
    EAN-13 可能被部分掃描成另一個合法的 UPC-E，``verify_ean13`` 擋不住。
    ``pipelines`` 為 ``pipeline`` 階依序嘗試的疊加流程，每條流程是 ``PIPELINE_STEPS`` 中至少兩個
    不重複步驟的序列（例如 ``("denoise", "binarize")``），各步驟沿用下方對應的參數；縮放與旋轉
    步驟自帶參數（``("multiscale:0.5", "rotate:90")``，見 ``parse_pipeline_step``；各最多一步），
    正規化後一般步驟為 ``Rung``、帶參數的步驟為字串。
    ``angles`` 為 ``rotate`` 階依序嘗試的旋轉角度（逆時針、度；例如 90 把直放的條碼轉成橫的）。
    這五個欄位是序列，不以 ``param()`` 宣告，工作台的條碼頁另有專用元件。
    由 JSON 讀入時接受字串與數字的串列。
    """

    rungs: tuple[Rung, ...] = DEFAULT_RUNGS
    scales: tuple[float, ...] = (2.0, 0.5)
    accept_formats: tuple[CodeFormat, ...] = RETAIL_FORMATS
    pipelines: tuple[tuple[str, ...], ...] = DEFAULT_PIPELINES
    angles: tuple[float, ...] = (90.0,)
    # 以下各組參數作用於對應的階（binarize、sharpen、denoise、deskew、clahe），
    # 以及疊加流程中的同名步驟；兩者都沒用到時不會被使用
    binarize_block_size: int = param(
        31,
        "二值化鄰域",
        "Binarize block size",
        "自適應二值化的鄰域邊長（像素，奇數）；應大於條碼最寬的線條。",
        min=3,
        max=255,
        step=2,
        calibrate=True,
        group="binarize",
    )
    binarize_c: float = param(
        5.0,
        "二值化常數",
        "Binarize C",
        "從局部平均扣除的常數；越大越多像素判為白色。",
        min=-50.0,
        max=50.0,
        step=1.0,
        calibrate=True,
        group="binarize",
    )
    sharpen_sigma: float = param(
        2.0,
        "銳化半徑",
        "Sharpen sigma",
        "反銳化遮罩的高斯標準差（像素）。",
        min=0.1,
        max=20.0,
        step=0.1,
        calibrate=True,
        group="sharpen",
    )
    sharpen_amount: float = param(
        1.5,
        "銳化強度",
        "Sharpen amount",
        "反銳化遮罩的強度；0 為不銳化。",
        min=0.0,
        max=10.0,
        step=0.1,
        calibrate=True,
        group="sharpen",
    )
    denoise_ksize: int = param(
        3,
        "中值濾波大小",
        "Median ksize",
        "中值濾波的視窗邊長（奇數）；過大會把細線條抹除。",
        min=3,
        max=15,
        step=2,
        group="denoise",
    )
    clahe_clip: float = param(
        2.0,
        "CLAHE 對比上限",
        "CLAHE clip limit",
        "每格直方圖的高度上限；越大對比越強，雜訊也越明顯。",
        min=0.5,
        max=10.0,
        step=0.5,
        calibrate=True,
        group="contrast",
    )
    clahe_tile: int = param(
        8,
        "CLAHE 格數",
        "CLAHE tiles",
        "把影像切成幾 × 幾格分別均衡化。",
        min=1,
        max=32,
        step=1,
        calibrate=True,
        group="contrast",
    )
    locate_pad: float = param(
        1.4,
        "定位框放大倍數",
        "Locate padding",
        "偵測到的條碼框以中心放大幾倍再裁切；條碼兩側要留白，太小會切到條碼。",
        min=1.0,
        max=3.0,
        step=0.1,
        calibrate=True,
        group="barcode_locate",
    )
    locate_max_width: int = param(
        1000,
        "裁切寬度上限",
        "Locate max width",
        "轉正後的條碼比此寬時縮小到此寬度（像素）；0 為不縮小。",
        min=0,
        max=4000,
        step=100,
        calibrate=True,
        group="barcode_locate",
    )
    locate_gap: int = param(
        20,
        "裁切上下留白",
        "Locate gap",
        "每個轉正裁切的上下各補幾像素白邊再上下拼接，隔開相鄰的裁切（像素）。",
        min=0,
        max=200,
        step=5,
        group="barcode_locate",
    )
    deskew_min_deg: float = param(
        3.0,
        "最小校正角度",
        "Deskew min angle",
        "估計的傾斜角絕對值小於此值時略過旋轉校正（度）。",
        min=0.0,
        max=45.0,
        step=0.5,
        calibrate=True,
        group="deskew",
    )
    # 驗證：決定一個解碼結果能否採用，與前面各階的影像處理無關
    verify_ean13: bool = param(
        True,
        "驗證 EAN-13 檢查碼",
        "Verify EAN-13 checksum",
        "檢查碼錯誤的 EAN-13 不算成功，避免把誤讀當成功。",
        group="verify",
    )
    min_agree: int = param(
        1,
        "需一致的嘗試次數",
        "Min agreeing attempts",
        "同一個條碼內容須在幾次不同的嘗試中解出才採用；1 為第一次解出即採用。"
        "2 可擋下單一階造成的誤讀（例如銳化把模糊條碼解成另一個檢查碼正確的號碼），"
        "代價是較慢、只有單一階救得回的影像會失敗。只作用於 decode_with_ladder；"
        "預設值由 E1 決定。",
        min=1,
        max=4,
        step=1,
        group="verify",
    )

    def __post_init__(self) -> None:
        """正規化序列欄位並檢查數值；不合法時丟 ``ValueError``（未知列舉值亦同）。"""
        # JSON 讀入時為串列與字串，統一轉成 tuple 與列舉，維持 frozen 與可比較
        object.__setattr__(self, "rungs", tuple(Rung(r) for r in self.rungs))
        object.__setattr__(self, "scales", tuple(float(s) for s in self.scales))
        object.__setattr__(self, "angles", tuple(float(a) for a in self.angles))
        check_finite(self)
        object.__setattr__(
            self, "accept_formats", tuple(CodeFormat(f) for f in self.accept_formats)
        )
        if len(set(self.accept_formats)) != len(self.accept_formats):
            raise ValueError(f"accept_formats 不得重複，收到 {self.accept_formats}")
        if len(set(self.rungs)) != len(self.rungs):
            raise ValueError(f"rungs 不得重複，收到 {[r.value for r in self.rungs]}")
        # 倍率 1 等於原圖，已由其他階涵蓋，重複嘗試沒有意義
        for scale in self.scales:
            check_scale(scale)
        if Rung.MULTISCALE in self.rungs and not self.scales:
            raise ValueError("啟用多尺度（multiscale）時 scales 不得為空")
        for a in self.angles:
            check_angle(a)
        if len(set(self.angles)) != len(self.angles):
            raise ValueError(f"angles 不得重複，收到 {self.angles}")
        if Rung.ROTATE in self.rungs and not self.angles:
            raise ValueError("啟用旋轉（rotate）時 angles 不得為空")
        object.__setattr__(
            self, "pipelines", tuple(tuple(_normal_step(s) for s in p) for p in self.pipelines)
        )
        for p in self.pipelines:
            names = [str(s) for s in p]
            if len(p) < 2 or len(set(p)) != len(p):
                raise ValueError(f"疊加流程須有至少兩個不重複的步驟，收到 {names}")
            check_pipeline(p)
        if len(set(self.pipelines)) != len(self.pipelines):
            raise ValueError("pipelines 不得重複")
        if Rung.PIPELINE in self.rungs and not self.pipelines:
            raise ValueError("啟用疊加流程（pipeline）時 pipelines 不得為空")
        # OpenCV 的自適應二值化與中值濾波都要求奇數視窗（以中心像素為準）
        for name in ("binarize_block_size", "denoise_ksize"):
            value = getattr(self, name)
            if value < 3 or value % 2 == 0:
                raise ValueError(f"{name} 必須為 ≥ 3 的奇數，收到 {value}")
        # 上限同表單：過大的視窗或留白會極慢甚至耗盡記憶體
        if self.binarize_block_size > 255:
            raise ValueError(f"binarize_block_size 不得超過 255，收到 {self.binarize_block_size}")
        if self.denoise_ksize > 15:
            raise ValueError(f"denoise_ksize 不得超過 15，收到 {self.denoise_ksize}")
        if self.sharpen_sigma <= 0 or self.sharpen_amount < 0:
            raise ValueError("須滿足 sharpen_sigma > 0、sharpen_amount ≥ 0")
        if self.clahe_clip <= 0 or not 1 <= self.clahe_tile <= 32:
            raise ValueError("須滿足 clahe_clip > 0、1 ≤ clahe_tile ≤ 32")
        if not 1 <= self.locate_pad <= 3.0:
            raise ValueError(f"locate_pad 必須介於 1 與 3，收到 {self.locate_pad}")
        if self.locate_max_width < 0 or self.locate_gap < 0:
            raise ValueError("須滿足 locate_max_width ≥ 0、locate_gap ≥ 0")
        if self.locate_gap > 200:
            raise ValueError(f"locate_gap 不得超過 200，收到 {self.locate_gap}")
        if self.locate_max_width > 4000:
            raise ValueError(f"locate_max_width 不得超過 4000，收到 {self.locate_max_width}")
        if self.deskew_min_deg < 0:
            raise ValueError("deskew_min_deg 不得為負")
        if self.min_agree < 1:
            raise ValueError(f"min_agree 至少為 1，收到 {self.min_agree}")


def _normal_step(token: str) -> str:
    """正規化一個疊加流程步驟：一般步驟為 ``Rung``（StrEnum，等同其字串值），帶參數的為
    ``步驟:參數`` 字串（數字以 ``:g`` 格式化，``rotate:90.0`` 與 ``rotate:90`` 視為相同）。"""
    step, value = parse_pipeline_step(token)
    return step if value is None else pipeline_step_token(step, value)


@dataclass(frozen=True)
class InvoiceQrConfig:
    """電子發票雙 QR 定位（``invoice_qr.locate_invoice_qrs``）的參數。

    沿用 ``LadderConfig`` 的階梯；``verify_ean13``、``min_agree``、``accept_formats`` 對 QR 不適用
    （QR 有 Reed–Solomon 錯誤更正，誤讀機率極低）。
    """

    ladder: LadderConfig = LadderConfig()

    def __post_init__(self) -> None:
        if isinstance(self.ladder, Mapping):  # 由 JSON 讀入的巢狀物件
            object.__setattr__(self, "ladder", LadderConfig(**self.ladder))


# ---------------------------------------------------------------- 營養標示


@dataclass(frozen=True)
class LabelConfig:
    """營養標示前處理（``dietai.preprocess.label``）的參數。

    流程為「定位＋校正 → 光斑 → 去噪 → 對比 → 二值化」，五段各由 ``enable_*`` 開關
    （E2 的單一方法與疊加流程用）。程式預設開啟定位校正、光斑、對比三段；去噪與二值化
    預設關閉，是否值得開啟由 E2 實驗決定。
    定位與校正共用一個開關：只定位不校正沒有用途，找到的四角仍會放在結果中。
    定位在縮小到短邊 ``detect_short_side`` 的影像上進行，像素單位的參數皆以該尺寸為準。
    """

    # 各段開關
    enable_rectify: bool = param(
        True,
        "定位與透視校正",
        "Locate & rectify",
        "找出表格四邊形並做透視校正；找不到時以原圖繼續並警告 LABEL_NOT_LOCATED。",
        group="label_steps",
    )
    enable_glare: bool = param(
        True,
        "光斑偵測與修補",
        "Glare removal",
        "偵測反光；面積小時修補，過大時警告 GLARE_RETAKE 並保留原樣。",
        group="label_steps",
    )
    enable_denoise: bool = param(
        False,
        "去噪",
        "Denoise (median)",
        "以中值濾波去除椒鹽雜訊；視窗過大會抹除小數點等細小字元。",
        group="label_steps",
    )
    enable_contrast: bool = param(
        True,
        "對比增強",
        "Contrast (CLAHE)",
        "以 CLAHE 做局部對比增強。",
        group="label_steps",
    )
    enable_binarize: bool = param(
        False,
        "二值化",
        "Binarize",
        "轉成黑白（自適應或 Otsu）；輸出一律為灰階。",
        group="label_steps",
    )
    # 定位：先以 Canny＋輪廓多邊形近似找四邊形，找不到時以 HoughLinesP 直線法備援。
    # 須 canny_low <= canny_high、min_quad_area_ratio <= max_quad_area_ratio；
    # 像素單位的參數（hough_max_gap）以 detect_short_side 縮小後的尺寸為準，
    # 改了 detect_short_side 須一併檢查
    detect_short_side: int = param(
        720,
        "定位用短邊",
        "Detect short side",
        "定位前把影像縮小到此短邊（像素；不放大），加速並使像素參數與解析度無關。",
        min=160,
        max=2160,
        step=16,
        group="locate",
    )
    edge_blur_ksize: int = param(
        5,
        "邊緣平滑核",
        "Edge blur ksize",
        "Canny 前的高斯平滑核邊長（奇數，1 為不平滑）；壓掉紙張紋理與 JPEG 雜訊，減少零碎邊緣。",
        min=1,
        max=31,
        step=2,
        group="locate",
    )
    edge_dilate_ksize: int = param(
        3,
        "邊緣膨脹核",
        "Edge dilate ksize",
        "Canny 後的膨脹核邊長（1 為不膨脹）；接上外框的細小斷口，讓輪廓能封閉。",
        min=1,
        max=15,
        step=1,
        group="locate",
    )
    canny_low: int = param(
        50,
        "Canny 低門檻",
        "Canny low",
        "Canny 邊緣偵測的低門檻（滯後門檻下限）。",
        min=0,
        max=500,
        step=5,
        calibrate=True,
        group="locate",
    )
    canny_high: int = param(
        150,
        "Canny 高門檻",
        "Canny high",
        "Canny 邊緣偵測的高門檻；須不小於低門檻。",
        min=1,
        max=1000,
        step=5,
        calibrate=True,
        group="locate",
    )
    approx_eps_ratio: float = param(
        0.02,
        "多邊形近似容差",
        "Approx epsilon",
        "輪廓近似的容差，為輪廓周長的比例；越大越容易把輪廓簡化成四邊形。",
        min=0.001,
        max=0.2,
        step=0.001,
        calibrate=True,
        group="locate",
    )
    min_quad_area_ratio: float = param(
        0.1,
        "最小表格面積",
        "Min quad area",
        "四邊形面積佔整張影像的比例低於此值時不採用（輪廓法與直線法皆適用）。",
        min=0.0,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="locate",
    )
    max_quad_area_ratio: float = param(
        0.95,
        "最大表格面積",
        "Max quad area",
        "四邊形面積佔整張影像的比例高於此值時不採用：通常是雜訊或紋理連成一片、"
        "沿畫面邊緣形成的假輪廓。標示幾乎填滿畫面時本來就不需校正。",
        min=0.0,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="locate",
    )
    hough_threshold: int = param(
        80,
        "直線票數門檻",
        "Hough threshold",
        "備援的 HoughLinesP 累加器門檻；越大只留越明顯的直線。",
        min=1,
        max=1000,
        step=5,
        calibrate=True,
        group="locate",
    )
    hough_min_line_ratio: float = param(
        0.25,
        "最短直線",
        "Hough min line",
        "直線最短長度，為（縮小後）影像短邊的比例。",
        min=0.01,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="locate",
    )
    hough_max_gap: int = param(
        20,
        "直線最大間隙",
        "Hough max gap",
        "同一直線上兩段之間可連接的最大間隙（像素，以定位用尺寸為準）。",
        min=0,
        max=200,
        step=1,
        calibrate=True,
        group="locate",
    )
    hough_collinear_ratio: float = param(
        0.005,
        "共線容許距離",
        "Collinear tolerance",
        "直線法取外框時，線段兩端到最外側直線的距離在（縮小後）短邊的此比例內才視為同一條邊"
        "（至少為共線最小距離）；太大會把粗外框內側的另一條邊混進來。",
        min=0.0,
        max=0.1,
        step=0.001,
        calibrate=True,
        group="locate",
    )
    # 預設 2：HoughLinesP 的距離解析度 1 像素，加上邊緣圖 3×3 膨脹的寬度
    hough_min_collinear_px: float = param(
        2.0,
        "共線最小距離",
        "Min collinear px",
        "共線容許距離的下限（像素，以定位用尺寸為準）；小圖時比例換算的距離太小，仍保留此容差。",
        min=0.0,
        max=50.0,
        step=0.5,
        group="locate",
    )
    hough_min_side_gap_ratio: float = param(
        0.1,
        "對邊最小間距",
        "Min opposite-side gap",
        "最外側兩條同向直線的間距低於（縮小後）短邊的此比例時，視為只找到一條邊、不採用直線法。",
        min=0.0,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="locate",
    )
    hough_corner_margin_ratio: float = param(
        0.05,
        "交點出界容許",
        "Corner margin",
        "直線法的四個交點可超出影像邊界的距離，為（縮小後）長邊的比例；超出更多時不採用。",
        min=0.0,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="locate",
    )
    # 透視校正
    rectify_max_side: int = param(
        2000,
        "校正輸出長邊上限",
        "Rectify max side",
        "校正後的尺寸依四邊長度推算；長邊超過此值時等比縮小（像素）。",
        min=64,
        max=8000,
        step=16,
        group="rectify",
    )
    # 光斑：V 高且 S 低的像素為光斑候選，擴張後的面積比例決定修補（inpaint）或警告重拍
    glare_v_min: int = param(
        250,
        "光斑亮度下限",
        "Glare V min",
        "HSV 亮度（V）不低於此值才可能是光斑。白色包裝本身很亮，下限太低會誤判。",
        min=0,
        max=255,
        step=1,
        calibrate=True,
        group="glare",
    )
    glare_s_max: int = param(
        30,
        "光斑飽和度上限",
        "Glare S max",
        "HSV 飽和度（S）不高於此值才可能是光斑（反光接近白色）。灰階影像不使用。",
        min=0,
        max=255,
        step=1,
        calibrate=True,
        group="glare",
    )
    glare_dilate_px: int = param(
        3,
        "光斑遮罩擴張",
        "Glare dilate",
        "把光斑遮罩向外擴張的像素數，涵蓋光斑邊緣的漸層；0 為不擴張。",
        min=0,
        max=50,
        step=1,
        group="glare",
    )
    glare_max_ratio: float = param(
        0.1,
        "可修補光斑上限",
        "Glare max ratio",
        "光斑面積比例超過此值時不修補，改為警告 GLARE_RETAKE。",
        min=0.0,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="glare",
    )
    inpaint_radius: int = param(
        5,
        "修補半徑",
        "Inpaint radius",
        "cv2.inpaint（Telea）參考的鄰域半徑（像素）。",
        min=1,
        max=50,
        step=1,
        group="glare",
    )
    # 去噪（中值濾波）
    denoise_ksize: int = param(
        3,
        "中值濾波大小",
        "Median ksize",
        "中值濾波的視窗邊長（奇數）；過大會抹除小數點與細筆畫。",
        min=3,
        max=15,
        step=2,
        group="denoise",
    )
    # 對比（CLAHE）
    clahe_clip: float = param(
        2.0,
        "CLAHE 限幅",
        "CLAHE clip limit",
        "CLAHE 的對比限幅；越大對比越強、雜訊也越明顯。",
        min=0.1,
        max=40.0,
        step=0.1,
        calibrate=True,
        group="contrast",
    )
    clahe_tile: int = param(
        8,
        "CLAHE 格數",
        "CLAHE tiles",
        "CLAHE 把影像切成 tile × tile 格分別均衡化。",
        min=1,
        max=64,
        step=1,
        group="contrast",
    )
    clahe_on_lab: bool = param(
        True,
        "保留色彩（LAB）",
        "Keep color (LAB L)",
        "開啟時對 LAB 的 L 通道做 CLAHE 並保留色彩；關閉時輸出灰階。灰階輸入一律輸出灰階。",
        group="contrast",
    )
    # 二值化：預設為自適應（可承受光線不均）；binarize_otsu 開啟時改用全域的 Otsu 門檻
    binarize_otsu: bool = param(
        False,
        "改用 Otsu",
        "Use Otsu",
        "開啟時以 Otsu 全域門檻二值化（光線均勻時較穩定）；關閉時用自適應二值化。",
        group="binarize",
    )
    binarize_block_size: int = param(
        31,
        "二值化鄰域",
        "Binarize block size",
        "自適應二值化的鄰域邊長（像素，奇數，以校正後尺寸為準）；應大於文字筆畫寬度數倍。",
        min=3,
        max=255,
        step=2,
        calibrate=True,
        group="binarize",
    )
    binarize_c: float = param(
        10.0,
        "二值化常數",
        "Binarize C",
        "從局部平均扣除的常數；越大越多像素判為白色，背景紋理越少但細筆畫可能斷開。",
        min=-50.0,
        max=50.0,
        step=1.0,
        calibrate=True,
        group="binarize",
    )

    def __post_init__(self) -> None:
        """檢查數值範圍與欄位之間的大小關係；不合法時丟 ``ValueError``。"""
        check_finite(self)
        for name in (
            "detect_short_side",
            "hough_threshold",
            "rectify_max_side",
            "inpaint_radius",
            "clahe_tile",
        ):
            if getattr(self, name) <= 0:
                raise ValueError(f"{name} 必須為正整數，收到 {getattr(self, name)}")
        if not 0 <= self.canny_low <= self.canny_high:
            raise ValueError("須滿足 0 <= canny_low <= canny_high")
        if not 0 < self.approx_eps_ratio < 1:
            raise ValueError("approx_eps_ratio 必須介於 0 與 1（不含）")
        if not 0 < self.hough_min_line_ratio <= 1:
            raise ValueError("hough_min_line_ratio 必須介於 0（不含）與 1")
        if not 0.0 <= self.min_quad_area_ratio <= self.max_quad_area_ratio <= 1.0:
            raise ValueError("須滿足 0 <= min_quad_area_ratio <= max_quad_area_ratio <= 1")
        if not 0.0 <= self.glare_max_ratio <= 1.0:
            raise ValueError("glare_max_ratio 必須介於 0 與 1")
        for name in ("glare_v_min", "glare_s_max"):
            if not 0 <= getattr(self, name) <= 255:
                raise ValueError(f"{name} 必須介於 0 與 255")
        if self.hough_max_gap < 0 or self.glare_dilate_px < 0:
            raise ValueError("hough_max_gap 與 glare_dilate_px 不得為負")
        for name in (
            "hough_collinear_ratio",
            "hough_min_side_gap_ratio",
            "hough_corner_margin_ratio",
        ):
            if not 0.0 <= getattr(self, name) <= 1.0:
                raise ValueError(f"{name} 必須介於 0 與 1")
        if self.clahe_clip <= 0:
            raise ValueError("clahe_clip 必須大於 0")
        for name in ("denoise_ksize", "binarize_block_size"):
            value = getattr(self, name)
            if value < 3 or value % 2 == 0:
                raise ValueError(f"{name} 必須為 ≥ 3 的奇數，收到 {value}")
        # 與核、影像大小有關的欄位設上限（同表單 max）：過大的值到 OpenCV 才記憶體不足（review H7）
        for name, upper in _LABEL_UPPER_BOUNDS.items():
            if getattr(self, name) > upper:
                raise ValueError(f"{name} 不得超過 {upper}，收到 {getattr(self, name)}")
        # cv2.GaussianBlur 要求正奇數的核邊長（1 等同不平滑）
        if not 1 <= self.edge_blur_ksize <= 31 or self.edge_blur_ksize % 2 == 0:
            raise ValueError(f"edge_blur_ksize 必須為 1–31 的奇數，收到 {self.edge_blur_ksize}")
        if not 1 <= self.edge_dilate_ksize <= 15:
            raise ValueError(f"edge_dilate_ksize 必須介於 1 與 15，收到 {self.edge_dilate_ksize}")
        if not 0.0 <= self.hough_min_collinear_px <= 50.0:
            raise ValueError("hough_min_collinear_px 必須介於 0 與 50")


# LabelConfig 的上限（同表單 max）
_LABEL_UPPER_BOUNDS = {
    "detect_short_side": 2160,
    "rectify_max_side": 8000,
    "hough_max_gap": 200,
    "glare_dilate_px": 50,
    "inpaint_radius": 50,
    "denoise_ksize": 15,
    "clahe_tile": 64,
    "binarize_block_size": 255,
}


# ---------------------------------------------------------------- 食物照片


@dataclass(frozen=True)
class FoodConfig:
    """食物照片前處理（``dietai.preprocess.food``）的參數。

    ``preprocess_food`` 的流程為「切出各道菜 →（選做）盤緣橢圓 → 整張與各裁切縮放壓縮給 VLM」，
    前兩段由 ``enable_*`` 開關（E2 比較整張與裁切時使用）。
    偵測在縮小到短邊 ``detect_short_side`` 的影像上進行，像素單位的參數皆以該尺寸為準。
    VLM 輸入的最終尺寸由 E2 實驗決定（見任務書第 10 節），這裡只是預設值。
    """

    # 各段開關（縮放壓縮一律執行，沒有開關）
    enable_crop: bool = param(
        True,
        "切出各道菜",
        "Crop dishes",
        "以背景色差切出各道菜的框；切不出時警告 DISH_NOT_FOUND，只送整張影像。",
        group="food_steps",
    )
    enable_plate: bool = param(
        False,
        "盤緣橢圓",
        "Plate ellipse",
        "以橢圓擬合偵測盤緣（選做）；結果目前只供觀察，尚無下游使用，預設關閉。",
        group="food_steps",
    )
    # 前景切割（dish_foreground）：背景色估計 → ΔE 門檻 → 形態學。
    # detect_short_side 同時作用於切菜與盤緣偵測；morph_px 以縮小後的像素計，
    # 改了 detect_short_side 須一併調整
    detect_short_side: int = param(
        512,
        "偵測用短邊",
        "Detect short side",
        "偵測前把影像縮小到此短邊（像素；不放大），加速並使像素參數與解析度無關。",
        min=128,
        max=2160,
        step=16,
        group="segment",
    )
    bg_blur_ksize: int = param(
        5,
        "前景平滑大小",
        "Foreground blur ksize",
        "估計背景色與計算色差前的高斯平滑核邊長（奇數，sigma 由核大小推算）；1 為不平滑。",
        min=1,
        max=31,
        step=2,
        group="segment",
    )
    # 表單上限與 __post_init__ 一致：須小於 0.5（取 step 對齊的最大值 0.495）
    bg_border_ratio: float = param(
        0.04,
        "背景取樣邊寬",
        "Background border",
        "以影像四周這個比例寬度的邊框估計桌面背景色（LAB 中位數）。菜佔滿邊框時估計會失準。",
        min=0.005,
        max=0.495,
        step=0.005,
        group="segment",
    )
    bg_distance: float = param(
        30.0,
        "前景色差門檻",
        "Foreground ΔE",
        "與背景色的 LAB 距離超過此值的像素視為前景（盤子或食物）。紋理明顯的桌面需調高。",
        min=1.0,
        max=200.0,
        step=1.0,
        calibrate=True,
        group="segment",
    )
    morph_px: int = param(
        4,
        "形態學半徑",
        "Morphology radius",
        "前景遮罩先閉運算填補縫隙、再開運算去除細碎雜點的結構元素半徑（像素）；0 為不處理。"
        "過大會把斜拍小盤子的細窄盤緣切斷。",
        min=0,
        max=50,
        step=1,
        calibrate=True,
        group="segment",
    )
    # 框的篩選（crop_dishes）：依面積由大到小，先過濾面積比例、再以 IoU 去重複、最後取前幾個。
    # 須 min_dish_area_ratio <= max_dish_area_ratio；面積比例與縮放無關
    min_dish_area_ratio: float = param(
        0.005,
        "最小菜面積",
        "Min dish area",
        "框面積佔整張影像的比例低於此值時不採用（餐具、碎屑）；過大會漏掉小碟醬料或配菜。",
        min=0.0,
        max=1.0,
        step=0.005,
        calibrate=True,
        group="dish_filter",
    )
    max_dish_area_ratio: float = param(
        0.9,
        "最大菜面積",
        "Max dish area",
        "框面積比例高於此值時不採用：通常是背景估計失準、整張被當成前景。",
        min=0.0,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="dish_filter",
    )
    max_overlap: float = param(
        0.5,
        "最大重疊（IoU）",
        "Max overlap (IoU)",
        "兩個框的交集除以聯集超過此值時只保留較大者。",
        min=0.0,
        max=1.0,
        step=0.05,
        calibrate=True,
        group="dish_filter",
    )
    max_dishes: int = param(
        10,
        "最多菜數",
        "Max dishes",
        "依面積由大到小最多保留的框數。",
        min=1,
        max=50,
        step=1,
        group="dish_filter",
    )
    box_pad_ratio: float = param(
        0.05,
        "裁切外擴",
        "Box padding",
        "每個框向外擴張其邊長的比例（保留盤緣與周圍脈絡），超出影像的部分截掉。",
        min=0.0,
        max=0.5,
        step=0.01,
        group="dish_filter",
    )
    # 盤緣橢圓（detect_plate_ellipse，只在 enable_plate 時使用）：
    # 須 plate_canny_low <= plate_canny_high；plate_min_contour_points 不得低於 5
    # （cv2.fitEllipse 的下限）。殘差與覆蓋是互補的兩個條件：殘差看輪廓是否貼合橢圓，
    # 覆蓋看輪廓是否繞了大半圈，兩者都通過才採用
    plate_blur_ksize: int = param(
        5,
        "盤緣平滑大小",
        "Plate blur ksize",
        "Canny 前的高斯平滑核邊長（奇數，sigma 由核大小推算），壓掉食物紋理等細小邊緣；"
        "1 為不平滑。",
        min=1,
        max=31,
        step=2,
        group="plate",
    )
    plate_canny_low: int = param(
        40,
        "盤緣 Canny 低門檻",
        "Plate Canny low",
        "盤緣偵測的 Canny 低門檻。",
        min=0,
        max=500,
        step=5,
        calibrate=True,
        group="plate",
    )
    plate_canny_high: int = param(
        120,
        "盤緣 Canny 高門檻",
        "Plate Canny high",
        "盤緣偵測的 Canny 高門檻；須不小於低門檻。",
        min=1,
        max=1000,
        step=5,
        calibrate=True,
        group="plate",
    )
    plate_dilate_ksize: int = param(
        3,
        "盤緣膨脹大小",
        "Plate dilate ksize",
        "Canny 邊緣的方形膨脹核邊長（像素），把盤緣上斷開的邊緣接起來；1 為不膨脹。",
        min=1,
        max=15,
        step=1,
        group="plate",
    )
    plate_min_size_ratio: float = param(
        0.15,
        "最小盤徑",
        "Min plate size",
        "橢圓長軸至少為（縮小後）影像短邊的此比例。",
        min=0.01,
        max=1.0,
        step=0.01,
        calibrate=True,
        group="plate",
    )
    plate_min_axis_ratio: float = param(
        0.35,
        "最小短長軸比",
        "Min axis ratio",
        "短軸／長軸低於此值時不採用（拍攝角度過斜，或其實是長條物）。",
        min=0.05,
        max=1.0,
        step=0.05,
        calibrate=True,
        group="plate",
    )
    plate_max_residual: float = param(
        0.05,
        "最大擬合殘差",
        "Max fit residual",
        "輪廓點的正規化半徑與 1 的平均差；越小越要求輪廓接近完整橢圓。",
        min=0.001,
        max=0.5,
        step=0.005,
        calibrate=True,
        group="plate",
    )
    plate_min_coverage: float = param(
        0.7,
        "最小圓周覆蓋",
        "Min arc coverage",
        "輪廓點在橢圓周上涵蓋的角度比例；避免只憑一小段弧線擬合出大橢圓。",
        min=0.1,
        max=1.0,
        step=0.05,
        calibrate=True,
        group="plate",
    )
    plate_coverage_bins: int = param(
        36,
        "圓周覆蓋格數",
        "Coverage bins",
        "計算圓周覆蓋時把橢圓周分成的角度格數（36 格即每格 10°）；有點落入的格數比例為覆蓋率。",
        min=4,
        max=360,
        step=1,
        group="plate",
    )
    plate_dedup_radius: float = param(
        1.0,
        "盤緣去重半徑",
        "Dedup radius",
        "中心落在較大橢圓內、正規化半徑小於此值的候選視為同一個盤子而捨棄（1 為橢圓邊上）。"
        "調小可保留偏離中心的盤中盤，但同一盤的內圈也較容易被重複偵測。",
        min=0.0,
        max=2.0,
        step=0.05,
        group="plate",
    )
    plate_min_contour_points: int = param(
        20,
        "盤緣最少輪廓點",
        "Min contour points",
        "輪廓點數少於此值時不擬合橢圓（cv2.fitEllipse 至少需要 5 點；點太少的擬合不穩定）。",
        min=5,
        max=500,
        step=1,
        calibrate=True,
        group="plate",
    )
    # VLM 輸入（resize_for_vlm）：整張與各裁切共用同一組尺寸與品質；作用於原圖，
    # 與 detect_short_side 無關
    vlm_max_side: int = param(
        1024,
        "VLM 長邊",
        "VLM max side",
        "送給 VLM 前把長邊縮小到此值（像素；不放大）。不影響準確率的最小尺寸由 E2 決定。",
        min=64,
        max=4096,
        step=32,
        calibrate=True,
        group="vlm",
    )
    vlm_jpeg_quality: int = param(
        85,
        "JPEG 品質",
        "JPEG quality",
        "送給 VLM 的 JPEG 壓縮品質（1–100）；越低檔案越小、失真越多。由 E2 決定。",
        min=1,
        max=100,
        step=1,
        calibrate=True,
        group="vlm",
    )

    def __post_init__(self) -> None:
        """檢查數值範圍與欄位之間的大小關係；不合法時丟 ``ValueError``。"""
        check_finite(self)
        # 上下限與工作台表單一致（param 的 min／max）：避免過小無意義或過大耗盡記憶體
        for name, low in (("detect_short_side", 128), ("max_dishes", 1), ("vlm_max_side", 64)):
            if getattr(self, name) < low:
                raise ValueError(f"{name} 至少為 {low}，收到 {getattr(self, name)}")
        for name, high in (("detect_short_side", 2160), ("vlm_max_side", 4096)):
            if getattr(self, name) > high:
                raise ValueError(f"{name} 不得超過 {high}，收到 {getattr(self, name)}")
        # 邊寬須小於一半，否則上下（左右）兩條邊框會重疊、蓋滿整張影像
        if not 0 < self.bg_border_ratio < 0.5:
            raise ValueError("bg_border_ratio 必須介於 0 與 0.5（不含）")
        if self.bg_distance <= 0:
            raise ValueError("bg_distance 必須大於 0")
        # 核大小設上限（同表單 max）：過大的值會讓 OpenCV 配置巨大的核而記憶體不足
        if not 0 <= self.morph_px <= 50:
            raise ValueError(f"morph_px 必須介於 0 與 50，收到 {self.morph_px}")
        if not 0.0 <= self.min_dish_area_ratio <= self.max_dish_area_ratio <= 1.0:
            raise ValueError("須滿足 0 <= min_dish_area_ratio <= max_dish_area_ratio <= 1")
        if not 0.0 <= self.max_overlap <= 1.0:
            raise ValueError("max_overlap 必須介於 0 與 1")
        if not 0.0 <= self.box_pad_ratio <= 0.5:
            raise ValueError("box_pad_ratio 必須介於 0 與 0.5")
        if self.plate_canny_high < 1:
            raise ValueError(f"plate_canny_high 至少為 1，收到 {self.plate_canny_high}")
        if not 0 <= self.plate_canny_low <= self.plate_canny_high:
            raise ValueError("須滿足 0 <= plate_canny_low <= plate_canny_high")
        for name in ("plate_min_size_ratio", "plate_min_axis_ratio", "plate_min_coverage"):
            if not 0 < getattr(self, name) <= 1:
                raise ValueError(f"{name} 必須介於 0（不含）與 1")
        if self.plate_max_residual <= 0:
            raise ValueError("plate_max_residual 必須大於 0")
        if self.plate_min_contour_points < 5:
            raise ValueError("plate_min_contour_points 至少為 5（cv2.fitEllipse 的下限）")
        # cv2.GaussianBlur 要求正奇數的核邊長（1 等同不平滑）
        for name in ("bg_blur_ksize", "plate_blur_ksize"):
            value = getattr(self, name)
            if not 1 <= value <= 31 or value % 2 == 0:
                raise ValueError(f"{name} 必須為 1–31 的奇數，收到 {value}")
        if not 1 <= self.plate_dilate_ksize <= 15:
            raise ValueError(f"plate_dilate_ksize 必須介於 1 與 15，收到 {self.plate_dilate_ksize}")
        if self.plate_coverage_bins < 4:
            raise ValueError("plate_coverage_bins 至少為 4")
        if not 0.0 <= self.plate_dedup_radius <= 2.0:
            raise ValueError(f"plate_dedup_radius 必須介於 0 與 2，收到 {self.plate_dedup_radius}")
        if not 1 <= self.vlm_jpeg_quality <= 100:
            raise ValueError("vlm_jpeg_quality 必須介於 1 與 100")
