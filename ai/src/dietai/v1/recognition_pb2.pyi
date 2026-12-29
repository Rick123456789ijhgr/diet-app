from dietai.v1 import preprocess_pb2 as _preprocess_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class RecognizeFoodRequest(_message.Message):
    __slots__ = ("image", "hint", "config", "seed")
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    HINT_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    image: _preprocess_pb2.ImageInput
    hint: str
    config: _preprocess_pb2.ConfigOverride
    seed: int
    def __init__(self, image: _Optional[_Union[_preprocess_pb2.ImageInput, _Mapping]] = ..., hint: _Optional[str] = ..., config: _Optional[_Union[_preprocess_pb2.ConfigOverride, _Mapping]] = ..., seed: _Optional[int] = ...) -> None: ...

class ComputedNutrients(_message.Message):
    __slots__ = ("energy_kcal", "protein_g", "fat_g", "saturated_fat_g", "trans_fat_g", "carbohydrate_g", "sugar_g", "sodium_mg", "missing_fields")
    ENERGY_KCAL_FIELD_NUMBER: _ClassVar[int]
    PROTEIN_G_FIELD_NUMBER: _ClassVar[int]
    FAT_G_FIELD_NUMBER: _ClassVar[int]
    SATURATED_FAT_G_FIELD_NUMBER: _ClassVar[int]
    TRANS_FAT_G_FIELD_NUMBER: _ClassVar[int]
    CARBOHYDRATE_G_FIELD_NUMBER: _ClassVar[int]
    SUGAR_G_FIELD_NUMBER: _ClassVar[int]
    SODIUM_MG_FIELD_NUMBER: _ClassVar[int]
    MISSING_FIELDS_FIELD_NUMBER: _ClassVar[int]
    energy_kcal: str
    protein_g: str
    fat_g: str
    saturated_fat_g: str
    trans_fat_g: str
    carbohydrate_g: str
    sugar_g: str
    sodium_mg: str
    missing_fields: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, energy_kcal: _Optional[str] = ..., protein_g: _Optional[str] = ..., fat_g: _Optional[str] = ..., saturated_fat_g: _Optional[str] = ..., trans_fat_g: _Optional[str] = ..., carbohydrate_g: _Optional[str] = ..., sugar_g: _Optional[str] = ..., sodium_mg: _Optional[str] = ..., missing_fields: _Optional[_Iterable[str]] = ...) -> None: ...

class CalibrationInfo(_message.Message):
    __slots__ = ("factor", "level", "sample_count")
    FACTOR_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    factor: str
    level: str
    sample_count: int
    def __init__(self, factor: _Optional[str] = ..., level: _Optional[str] = ..., sample_count: _Optional[int] = ...) -> None: ...

class GroundedFoodItem(_message.Message):
    __slots__ = ("detected_name", "matched_kind", "matched_id", "matched_name", "match_reason", "match_score", "raw_estimated_grams", "calibrated_grams", "calibration", "nutrients", "agreement_ratio", "combined_confidence", "warnings", "notes")
    DETECTED_NAME_FIELD_NUMBER: _ClassVar[int]
    MATCHED_KIND_FIELD_NUMBER: _ClassVar[int]
    MATCHED_ID_FIELD_NUMBER: _ClassVar[int]
    MATCHED_NAME_FIELD_NUMBER: _ClassVar[int]
    MATCH_REASON_FIELD_NUMBER: _ClassVar[int]
    MATCH_SCORE_FIELD_NUMBER: _ClassVar[int]
    RAW_ESTIMATED_GRAMS_FIELD_NUMBER: _ClassVar[int]
    CALIBRATED_GRAMS_FIELD_NUMBER: _ClassVar[int]
    CALIBRATION_FIELD_NUMBER: _ClassVar[int]
    NUTRIENTS_FIELD_NUMBER: _ClassVar[int]
    AGREEMENT_RATIO_FIELD_NUMBER: _ClassVar[int]
    COMBINED_CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    detected_name: str
    matched_kind: str
    matched_id: str
    matched_name: str
    match_reason: str
    match_score: float
    raw_estimated_grams: str
    calibrated_grams: str
    calibration: CalibrationInfo
    nutrients: ComputedNutrients
    agreement_ratio: float
    combined_confidence: float
    warnings: _containers.RepeatedScalarFieldContainer[str]
    notes: str
    def __init__(self, detected_name: _Optional[str] = ..., matched_kind: _Optional[str] = ..., matched_id: _Optional[str] = ..., matched_name: _Optional[str] = ..., match_reason: _Optional[str] = ..., match_score: _Optional[float] = ..., raw_estimated_grams: _Optional[str] = ..., calibrated_grams: _Optional[str] = ..., calibration: _Optional[_Union[CalibrationInfo, _Mapping]] = ..., nutrients: _Optional[_Union[ComputedNutrients, _Mapping]] = ..., agreement_ratio: _Optional[float] = ..., combined_confidence: _Optional[float] = ..., warnings: _Optional[_Iterable[str]] = ..., notes: _Optional[str] = ...) -> None: ...

class RecognizeFoodResponse(_message.Message):
    __slots__ = ("items", "warnings", "prompt_version", "model", "sample_count")
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    PROMPT_VERSION_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[GroundedFoodItem]
    warnings: _containers.RepeatedScalarFieldContainer[str]
    prompt_version: str
    model: str
    sample_count: int
    def __init__(self, items: _Optional[_Iterable[_Union[GroundedFoodItem, _Mapping]]] = ..., warnings: _Optional[_Iterable[str]] = ..., prompt_version: _Optional[str] = ..., model: _Optional[str] = ..., sample_count: _Optional[int] = ...) -> None: ...
