"""設定 dataclass 的覆寫驗證與工作台註冊清單。

核心覆寫驗證實作位於 ``dietai.config_override``（供 ``evaluation`` 與 ``devtools`` 共用，
避免套件間循環依賴）；本模組維持原有匯出介面以保持相容。
"""

from __future__ import annotations

from typing import Any

from dietai.config_override import ConfigError, _field_in, config_from_override
from dietai.label_parsing.config import LabelReadConfig
from dietai.preprocess.config import (
    FoodConfig,
    LabelConfig,
    LadderConfig,
    QualityConfig,
    ZxingConfig,
)
from dietai.recognition.config import (
    CalibrationConfig,
    ConsistencyConfig,
    RagConfig,
    RecognitionConfig,
)

# 工作台會顯示的設定類別；之後各 Phase 新增的 XxxConfig 加到這裡。
CONFIG_CLASSES: tuple[type[Any], ...] = (
    QualityConfig,
    LadderConfig,
    ZxingConfig,
    LabelConfig,
    FoodConfig,
    LabelReadConfig,
    RagConfig,
    ConsistencyConfig,
    CalibrationConfig,
    RecognitionConfig,
)

__all__ = ["CONFIG_CLASSES", "ConfigError", "_field_in", "config_from_override"]
