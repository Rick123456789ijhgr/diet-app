"""模組四（VLM 辨識與校正）的設定參數。

所有門檻與權重一律集中於 frozen dataclass，不寫死在函式內，
使消融實驗可透過組態切換比較各階段效果（見 ai/CLAUDE.md）。
每個純量欄位皆以 ``param()`` 宣告，供開發工作台自動產生參數表單。
"""

from __future__ import annotations

import math
from collections.abc import Mapping
from dataclasses import dataclass

from dietai.preprocess.config import FoodConfig, check_finite, param

MAX_RAG_TOP_K = 50
MAX_CONSISTENCY_SAMPLES = 10
MAX_CALIBRATION_MIN_SAMPLES = 10_000
MAX_CALIBRATION_SHRINKAGE_K = 1_000.0
MAX_CALIBRATION_FACTOR = 10.0


def _check_finite_range(
    name: str, value: float, lo: float, hi: float, *, lo_open: bool = False
) -> None:
    if not math.isfinite(value):
        raise ValueError(f"{name} 必須為有限數值，收到 {value}")
    if (value <= lo if lo_open else value < lo) or value > hi:
        bracket = "(" if lo_open else "["
        raise ValueError(f"{name} 必須介於 {bracket}{lo}, {hi}]，收到 {value}")


@dataclass(frozen=True)
class RagConfig:
    """RAG 食物檢索與候選對齊的設定。"""

    top_k: int = param(
        10,
        "候選上限",
        "RAG top-K",
        "注入 VLM 提示詞的資料庫候選食物數量上限。",
        min=1,
        max=MAX_RAG_TOP_K,
        step=1,
        calibrate=True,
        group="rag",
    )
    min_score: float = param(
        0.25,
        "檢索最低分數",
        "Retrieval min score",
        "低於此相似度的食物不納入候選清單。",
        min=0.0,
        max=1.0,
        step=0.05,
        calibrate=True,
        group="rag",
    )
    match_min_score: float = param(
        0.50,
        "對齊最低分數",
        "Match min score",
        "VLM 辨識品名事後對齊資料庫時，低於此分數視為未對齊（UNMATCHED_FOOD）。",
        min=0.0,
        max=1.0,
        step=0.05,
        calibrate=True,
        group="rag",
    )
    exact_name_score: float = param(
        1.00,
        "精準品名分數",
        "Exact name score",
        "正規化後與正式品名完全相符時的相似度分數。",
        min=0.0,
        max=1.0,
        step=0.01,
        group="rag_scoring",
    )
    exact_alias_score: float = param(
        0.98,
        "精準別名分數",
        "Exact alias score",
        "正規化後與俗名／別名或英文名完全相符時的相似度分數。",
        min=0.0,
        max=1.0,
        step=0.01,
        group="rag_scoring",
    )
    exact_brand_name_score: float = param(
        0.99,
        "精準品牌品名分數",
        "Exact brand+name score",
        "正規化後與品牌＋品名完全相符時的相似度分數。",
        min=0.0,
        max=1.0,
        step=0.01,
        group="rag_scoring",
    )
    substring_base_score: float = param(
        0.70,
        "子字串基礎分數",
        "Substring base score",
        "查詢與詞條互為子字串時的起始分數。",
        min=0.0,
        max=1.0,
        step=0.05,
        group="rag_scoring",
    )
    substring_length_bonus: float = param(
        0.20,
        "子字串重疊加權",
        "Substring overlap bonus",
        "依短長比給予的額外子字串加分上限。",
        min=0.0,
        max=1.0,
        step=0.05,
        group="rag_scoring",
    )
    prefix_bonus: float = param(
        0.05,
        "前綴加分",
        "Prefix bonus",
        "子字串同時為前綴時的額外加分。",
        min=0.0,
        max=1.0,
        step=0.01,
        group="rag_scoring",
    )
    char_ngram_weight: float = param(
        0.55,
        "字元 n-gram 權重",
        "Char n-gram weight",
        "模糊比對中字元 2-gram Dice 相似度的權重。",
        min=0.0,
        max=1.0,
        step=0.05,
        group="rag_scoring",
    )
    sequence_weight: float = param(
        0.45,
        "序列相似度權重",
        "SequenceMatcher weight",
        "模糊比對中字元序列相似度的權重。",
        min=0.0,
        max=1.0,
        step=0.05,
        group="rag_scoring",
    )

    def __post_init__(self) -> None:
        check_finite(self)
        if not 1 <= self.top_k <= MAX_RAG_TOP_K:
            raise ValueError(f"top_k 必須介於 1 與 {MAX_RAG_TOP_K}，收到 {self.top_k}")
        _check_finite_range("min_score", self.min_score, 0.0, 1.0)
        _check_finite_range("match_min_score", self.match_min_score, 0.0, 1.0)
        _check_finite_range("exact_name_score", self.exact_name_score, 0.0, 1.0)
        _check_finite_range("exact_alias_score", self.exact_alias_score, 0.0, 1.0)
        _check_finite_range("exact_brand_name_score", self.exact_brand_name_score, 0.0, 1.0)
        _check_finite_range("substring_base_score", self.substring_base_score, 0.0, 1.0)
        _check_finite_range("substring_length_bonus", self.substring_length_bonus, 0.0, 1.0)
        _check_finite_range("prefix_bonus", self.prefix_bonus, 0.0, 1.0)
        if self.char_ngram_weight < 0 or self.sequence_weight < 0:
            raise ValueError("char_ngram_weight 與 sequence_weight 不可為負數")
        if self.char_ngram_weight + self.sequence_weight <= 0:
            raise ValueError("char_ngram_weight 與 sequence_weight 總和須大於 0")


@dataclass(frozen=True)
class ConsistencyConfig:
    """自我一致性（Self-Consistency）多次取樣與彙整的設定。"""

    num_samples: int = param(
        3,
        "取樣次數",
        "Sample count",
        "對同一張照片重複呼叫 VLM 進行多數決的次數。",
        min=1,
        max=MAX_CONSISTENCY_SAMPLES,
        step=1,
        calibrate=True,
        group="consistency",
    )
    temperature: float = param(
        0.4,
        "多次取樣溫度",
        "Sampling temperature",
        "num_samples > 1 時送給 VLM 的取樣溫度。",
        min=0.0,
        max=2.0,
        step=0.05,
        calibrate=True,
        group="consistency",
    )
    single_sample_temperature: float = param(
        0.0,
        "單次取樣溫度",
        "Single-sample temperature",
        "num_samples == 1 或粗辨識階段的取樣溫度。",
        min=0.0,
        max=2.0,
        step=0.05,
        group="consistency",
    )
    min_vote_ratio: float = param(
        0.5,
        "最低投票比例",
        "Min vote ratio",
        "出現比例低於此門檻的品項視為偶發幻覺並剔除。",
        min=0.1,
        max=1.0,
        step=0.05,
        calibrate=True,
        group="consistency",
    )
    low_confidence_threshold: float = param(
        0.6,
        "低信心門檻",
        "Low confidence threshold",
        "結合信心（投票比例 × 平均信心）低於此值時標記 LOW_CONFIDENCE。",
        min=0.0,
        max=1.0,
        step=0.05,
        calibrate=True,
        group="consistency",
    )
    portion_cv_threshold: float = param(
        0.35,
        "份量變異係數門檻",
        "Portion CV threshold",
        "多次取樣克數估計的變異係數超過此值時標記 PORTION_UNCERTAIN。",
        min=0.0,
        max=2.0,
        step=0.05,
        calibrate=True,
        group="consistency",
    )
    max_tokens: int = param(
        1024,
        "最大回應 Token 數",
        "Max output tokens",
        "單次 VLM 回應的 token 上限。",
        min=64,
        max=8192,
        step=64,
        group="consistency",
    )

    def __post_init__(self) -> None:
        check_finite(self)
        if not 1 <= self.num_samples <= MAX_CONSISTENCY_SAMPLES:
            raise ValueError(
                f"num_samples 必須介於 1 與 {MAX_CONSISTENCY_SAMPLES}，收到 {self.num_samples}"
            )
        _check_finite_range("temperature", self.temperature, 0.0, 2.0)
        _check_finite_range("single_sample_temperature", self.single_sample_temperature, 0.0, 2.0)
        _check_finite_range("min_vote_ratio", self.min_vote_ratio, 0.0, 1.0, lo_open=True)
        _check_finite_range("low_confidence_threshold", self.low_confidence_threshold, 0.0, 1.0)
        if self.portion_cv_threshold < 0.0:
            raise ValueError(
                f"portion_cv_threshold 必須為非負有限數值，收到 {self.portion_cv_threshold}"
            )
        if not 64 <= self.max_tokens <= 8192:
            raise ValueError(f"max_tokens 必須介於 64 與 8192，收到 {self.max_tokens}")


@dataclass(frozen=True)
class CalibrationConfig:
    """份量統計校正（階層中位數比例＋向 1.0 收縮）的設定。"""

    min_samples_item: int = param(
        3,
        "單品最少樣本數",
        "Item min samples",
        "單一食物累積達此修正筆數才啟用 item 層校正倍率。",
        min=1,
        max=MAX_CALIBRATION_MIN_SAMPLES,
        step=1,
        calibrate=True,
        group="calibration",
    )
    min_samples_category: int = param(
        5,
        "分類最少樣本數",
        "Category min samples",
        "同一食品分類累積達此筆數才啟用 category 層校正倍率。",
        min=1,
        max=MAX_CALIBRATION_MIN_SAMPLES,
        step=1,
        calibrate=True,
        group="calibration",
    )
    min_samples_global: int = param(
        5,
        "全域最少樣本數",
        "Global min samples",
        "整體歷史修正累積達此筆數才啟用 global 層校正倍率。",
        min=1,
        max=MAX_CALIBRATION_MIN_SAMPLES,
        step=1,
        calibrate=True,
        group="calibration",
    )
    shrinkage_k: float = param(
        2.0,
        "收縮平滑係數 k",
        "Shrinkage k",
        "向 1.0 收縮的先驗權重，樣本越少時越保守接近原估計。",
        min=0.0,
        max=MAX_CALIBRATION_SHRINKAGE_K,
        step=0.5,
        calibrate=True,
        group="calibration",
    )
    min_factor: float = param(
        0.5,
        "校正倍率下限",
        "Min factor",
        "防止歷史異常值將估計克數過度縮小的安全下界。",
        min=0.1,
        max=MAX_CALIBRATION_FACTOR,
        step=0.05,
        group="calibration",
    )
    max_factor: float = param(
        2.0,
        "校正倍率上限",
        "Max factor",
        "防止歷史異常值將估計克數過度放大的安全上界。",
        min=0.1,
        max=MAX_CALIBRATION_FACTOR,
        step=0.05,
        group="calibration",
    )

    def __post_init__(self) -> None:
        check_finite(self)
        if not 1 <= self.min_samples_item <= MAX_CALIBRATION_MIN_SAMPLES:
            raise ValueError(
                f"min_samples_item 必須介於 1 與 {MAX_CALIBRATION_MIN_SAMPLES}，"
                f"收到 {self.min_samples_item}"
            )
        if not 1 <= self.min_samples_category <= MAX_CALIBRATION_MIN_SAMPLES:
            raise ValueError(
                f"min_samples_category 必須介於 1 與 {MAX_CALIBRATION_MIN_SAMPLES}，"
                f"收到 {self.min_samples_category}"
            )
        if not 1 <= self.min_samples_global <= MAX_CALIBRATION_MIN_SAMPLES:
            raise ValueError(
                f"min_samples_global 必須介於 1 與 {MAX_CALIBRATION_MIN_SAMPLES}，"
                f"收到 {self.min_samples_global}"
            )
        _check_finite_range("shrinkage_k", self.shrinkage_k, 0.0, MAX_CALIBRATION_SHRINKAGE_K)
        _check_finite_range(
            "min_factor", self.min_factor, 0.0, MAX_CALIBRATION_FACTOR, lo_open=True
        )
        _check_finite_range(
            "max_factor", self.max_factor, 0.0, MAX_CALIBRATION_FACTOR, lo_open=True
        )
        if self.max_factor < self.min_factor:
            raise ValueError(
                f"校正倍率範圍不合法：min_factor={self.min_factor}, max_factor={self.max_factor}"
            )


@dataclass(frozen=True)
class RecognitionConfig:
    """模組四端到端辨識管線的總設定；各 ``enable_*`` 開關供消融實驗切換。"""

    enable_rag: bool = param(
        True,
        "啟用 RAG 候選約束",
        "Enable RAG",
        "將資料庫候選清單注入提示詞以約束 VLM 辨識品名。",
        group="ablation",
    )
    enable_two_stage_rag: bool = param(
        True,
        "無提示時啟用兩階段 RAG",
        "Enable two-stage RAG",
        "使用者未輸入補充線索時，先做一次粗辨識再檢索候選清單約束主辨識。",
        group="ablation",
    )
    enable_self_consistency: bool = param(
        True,
        "啟用自我一致性",
        "Enable self-consistency",
        "對同一張照片多次取樣並以多數決與中位數彙整；關閉時改為單次取樣。",
        group="ablation",
    )
    enable_calibration: bool = param(
        True,
        "啟用份量統計校正",
        "Enable portion calibration",
        "依歷史使用者修正紀錄套用階層式比例校正倍率。",
        group="ablation",
    )
    rag: RagConfig = RagConfig()
    consistency: ConsistencyConfig = ConsistencyConfig()
    calibration: CalibrationConfig = CalibrationConfig()
    food: FoodConfig = FoodConfig(enable_crop=False, enable_plate=False)

    def __post_init__(self) -> None:
        if isinstance(self.rag, Mapping):
            object.__setattr__(self, "rag", RagConfig(**self.rag))
        elif not isinstance(self.rag, RagConfig):
            raise TypeError(f"rag 必須是物件，收到 {self.rag!r}")

        if isinstance(self.consistency, Mapping):
            object.__setattr__(self, "consistency", ConsistencyConfig(**self.consistency))
        elif not isinstance(self.consistency, ConsistencyConfig):
            raise TypeError(f"consistency 必須是物件，收到 {self.consistency!r}")

        if isinstance(self.calibration, Mapping):
            object.__setattr__(self, "calibration", CalibrationConfig(**self.calibration))
        elif not isinstance(self.calibration, CalibrationConfig):
            raise TypeError(f"calibration 必須是物件，收到 {self.calibration!r}")

        if isinstance(self.food, Mapping):
            object.__setattr__(self, "food", FoodConfig(**self.food))
        elif not isinstance(self.food, FoodConfig):
            raise TypeError(f"food 必須是物件，收到 {self.food!r}")
