from dietai.v1 import label_pb2 as _label_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ImageRef(_message.Message):
    __slots__ = ("image_id", "width", "height", "description", "truth_json")
    IMAGE_ID_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    TRUTH_JSON_FIELD_NUMBER: _ClassVar[int]
    image_id: str
    width: int
    height: int
    description: str
    truth_json: str
    def __init__(self, image_id: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., description: _Optional[str] = ..., truth_json: _Optional[str] = ...) -> None: ...

class GetConfigSchemasRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetConfigSchemasResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class PutImageRequest(_message.Message):
    __slots__ = ("encoded", "name")
    ENCODED_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    encoded: bytes
    name: str
    def __init__(self, encoded: _Optional[bytes] = ..., name: _Optional[str] = ...) -> None: ...

class PutImageResponse(_message.Message):
    __slots__ = ("image",)
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    image: ImageRef
    def __init__(self, image: _Optional[_Union[ImageRef, _Mapping]] = ...) -> None: ...

class SynthesizeRequest(_message.Message):
    __slots__ = ("scene", "params_json")
    SCENE_FIELD_NUMBER: _ClassVar[int]
    PARAMS_JSON_FIELD_NUMBER: _ClassVar[int]
    scene: str
    params_json: str
    def __init__(self, scene: _Optional[str] = ..., params_json: _Optional[str] = ...) -> None: ...

class SynthesizeResponse(_message.Message):
    __slots__ = ("image",)
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    image: ImageRef
    def __init__(self, image: _Optional[_Union[ImageRef, _Mapping]] = ...) -> None: ...

class DegradeRequest(_message.Message):
    __slots__ = ("image_id", "degradation_json")
    IMAGE_ID_FIELD_NUMBER: _ClassVar[int]
    DEGRADATION_JSON_FIELD_NUMBER: _ClassVar[int]
    image_id: str
    degradation_json: str
    def __init__(self, image_id: _Optional[str] = ..., degradation_json: _Optional[str] = ...) -> None: ...

class DegradeResponse(_message.Message):
    __slots__ = ("image",)
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    image: ImageRef
    def __init__(self, image: _Optional[_Union[ImageRef, _Mapping]] = ...) -> None: ...

class RenderViewRequest(_message.Message):
    __slots__ = ("image_id", "view", "config_json")
    IMAGE_ID_FIELD_NUMBER: _ClassVar[int]
    VIEW_FIELD_NUMBER: _ClassVar[int]
    CONFIG_JSON_FIELD_NUMBER: _ClassVar[int]
    image_id: str
    view: str
    config_json: str
    def __init__(self, image_id: _Optional[str] = ..., view: _Optional[str] = ..., config_json: _Optional[str] = ...) -> None: ...

class RenderViewResponse(_message.Message):
    __slots__ = ("image", "data_json")
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    DATA_JSON_FIELD_NUMBER: _ClassVar[int]
    image: ImageRef
    data_json: str
    def __init__(self, image: _Optional[_Union[ImageRef, _Mapping]] = ..., data_json: _Optional[str] = ...) -> None: ...

class GetArtifactRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetArtifactResponse(_message.Message):
    __slots__ = ("encoded", "content_type")
    ENCODED_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    encoded: bytes
    content_type: str
    def __init__(self, encoded: _Optional[bytes] = ..., content_type: _Optional[str] = ...) -> None: ...

class SweepRequest(_message.Message):
    __slots__ = ("target", "params_json")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PARAMS_JSON_FIELD_NUMBER: _ClassVar[int]
    target: str
    params_json: str
    def __init__(self, target: _Optional[str] = ..., params_json: _Optional[str] = ...) -> None: ...

class SweepResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class RunBatchRequest(_message.Message):
    __slots__ = ("folder", "recursive", "limit", "config_json")
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    RECURSIVE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    CONFIG_JSON_FIELD_NUMBER: _ClassVar[int]
    folder: str
    recursive: bool
    limit: int
    config_json: str
    def __init__(self, folder: _Optional[str] = ..., recursive: _Optional[bool] = ..., limit: _Optional[int] = ..., config_json: _Optional[str] = ...) -> None: ...

class RunBatchResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class ListE1RunsRequest(_message.Message):
    __slots__ = ("root",)
    ROOT_FIELD_NUMBER: _ClassVar[int]
    root: str
    def __init__(self, root: _Optional[str] = ...) -> None: ...

class ListE1RunsResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class GetE1RunRequest(_message.Message):
    __slots__ = ("run_dir",)
    RUN_DIR_FIELD_NUMBER: _ClassVar[int]
    run_dir: str
    def __init__(self, run_dir: _Optional[str] = ...) -> None: ...

class GetE1RunResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class StartE1RunRequest(_message.Message):
    __slots__ = ("arms", "n_codes", "root")
    ARMS_FIELD_NUMBER: _ClassVar[int]
    N_CODES_FIELD_NUMBER: _ClassVar[int]
    ROOT_FIELD_NUMBER: _ClassVar[int]
    arms: _containers.RepeatedScalarFieldContainer[str]
    n_codes: int
    root: str
    def __init__(self, arms: _Optional[_Iterable[str]] = ..., n_codes: _Optional[int] = ..., root: _Optional[str] = ...) -> None: ...

class StartE1RunResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class ListBestFlowPresetsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListBestFlowPresetsResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class StartBestFlowRunRequest(_message.Message):
    __slots__ = ("folder", "image_ids", "recursive", "limit", "root", "arm_json", "preset_id")
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    IMAGE_IDS_FIELD_NUMBER: _ClassVar[int]
    RECURSIVE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    ROOT_FIELD_NUMBER: _ClassVar[int]
    ARM_JSON_FIELD_NUMBER: _ClassVar[int]
    PRESET_ID_FIELD_NUMBER: _ClassVar[int]
    folder: str
    image_ids: _containers.RepeatedScalarFieldContainer[str]
    recursive: bool
    limit: int
    root: str
    arm_json: str
    preset_id: str
    def __init__(self, folder: _Optional[str] = ..., image_ids: _Optional[_Iterable[str]] = ..., recursive: _Optional[bool] = ..., limit: _Optional[int] = ..., root: _Optional[str] = ..., arm_json: _Optional[str] = ..., preset_id: _Optional[str] = ...) -> None: ...

class StartBestFlowRunResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class GetBestFlowRunRequest(_message.Message):
    __slots__ = ("run_dir", "min_gain", "max_new_wrong", "max_mean_ms")
    RUN_DIR_FIELD_NUMBER: _ClassVar[int]
    MIN_GAIN_FIELD_NUMBER: _ClassVar[int]
    MAX_NEW_WRONG_FIELD_NUMBER: _ClassVar[int]
    MAX_MEAN_MS_FIELD_NUMBER: _ClassVar[int]
    run_dir: str
    min_gain: int
    max_new_wrong: int
    max_mean_ms: float
    def __init__(self, run_dir: _Optional[str] = ..., min_gain: _Optional[int] = ..., max_new_wrong: _Optional[int] = ..., max_mean_ms: _Optional[float] = ...) -> None: ...

class GetBestFlowRunResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class SetBestFlowTruthRequest(_message.Message):
    __slots__ = ("run_dir", "truths_json", "min_gain", "max_new_wrong", "max_mean_ms")
    RUN_DIR_FIELD_NUMBER: _ClassVar[int]
    TRUTHS_JSON_FIELD_NUMBER: _ClassVar[int]
    MIN_GAIN_FIELD_NUMBER: _ClassVar[int]
    MAX_NEW_WRONG_FIELD_NUMBER: _ClassVar[int]
    MAX_MEAN_MS_FIELD_NUMBER: _ClassVar[int]
    run_dir: str
    truths_json: str
    min_gain: int
    max_new_wrong: int
    max_mean_ms: float
    def __init__(self, run_dir: _Optional[str] = ..., truths_json: _Optional[str] = ..., min_gain: _Optional[int] = ..., max_new_wrong: _Optional[int] = ..., max_mean_ms: _Optional[float] = ...) -> None: ...

class SetBestFlowTruthResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class ImageNamingOptions(_message.Message):
    __slots__ = ("folder", "category", "batch", "start", "width", "order", "include_unknown", "no_code")
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    BATCH_FIELD_NUMBER: _ClassVar[int]
    START_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    ORDER_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    NO_CODE_FIELD_NUMBER: _ClassVar[int]
    folder: str
    category: str
    batch: str
    start: int
    width: int
    order: str
    include_unknown: bool
    no_code: str
    def __init__(self, folder: _Optional[str] = ..., category: _Optional[str] = ..., batch: _Optional[str] = ..., start: _Optional[int] = ..., width: _Optional[int] = ..., order: _Optional[str] = ..., include_unknown: _Optional[bool] = ..., no_code: _Optional[str] = ...) -> None: ...

class PreviewImageNamesRequest(_message.Message):
    __slots__ = ("options",)
    OPTIONS_FIELD_NUMBER: _ClassVar[int]
    options: ImageNamingOptions
    def __init__(self, options: _Optional[_Union[ImageNamingOptions, _Mapping]] = ...) -> None: ...

class PreviewImageNamesResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class ApplyImageNamesRequest(_message.Message):
    __slots__ = ("options",)
    OPTIONS_FIELD_NUMBER: _ClassVar[int]
    options: ImageNamingOptions
    def __init__(self, options: _Optional[_Union[ImageNamingOptions, _Mapping]] = ...) -> None: ...

class ApplyImageNamesResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class UndoImageNamesRequest(_message.Message):
    __slots__ = ("folder",)
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    folder: str
    def __init__(self, folder: _Optional[str] = ...) -> None: ...

class UndoImageNamesResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class ListFoldersRequest(_message.Message):
    __slots__ = ("path",)
    PATH_FIELD_NUMBER: _ClassVar[int]
    path: str
    def __init__(self, path: _Optional[str] = ...) -> None: ...

class ListFoldersResponse(_message.Message):
    __slots__ = ("json",)
    JSON_FIELD_NUMBER: _ClassVar[int]
    json: str
    def __init__(self, json: _Optional[str] = ...) -> None: ...

class ReadLabelRequest(_message.Message):
    __slots__ = ("image_id", "config_json")
    IMAGE_ID_FIELD_NUMBER: _ClassVar[int]
    CONFIG_JSON_FIELD_NUMBER: _ClassVar[int]
    image_id: str
    config_json: str
    def __init__(self, image_id: _Optional[str] = ..., config_json: _Optional[str] = ...) -> None: ...

class LabelTruthCell(_message.Message):
    __slots__ = ("field", "column", "expected", "got", "correct")
    FIELD_FIELD_NUMBER: _ClassVar[int]
    COLUMN_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_FIELD_NUMBER: _ClassVar[int]
    GOT_FIELD_NUMBER: _ClassVar[int]
    CORRECT_FIELD_NUMBER: _ClassVar[int]
    field: str
    column: str
    expected: _label_pb2.LabelQuantity
    got: _label_pb2.LabelQuantity
    correct: bool
    def __init__(self, field: _Optional[str] = ..., column: _Optional[str] = ..., expected: _Optional[_Union[_label_pb2.LabelQuantity, _Mapping]] = ..., got: _Optional[_Union[_label_pb2.LabelQuantity, _Mapping]] = ..., correct: _Optional[bool] = ...) -> None: ...

class LabelTruthScore(_message.Message):
    __slots__ = ("columns", "correct", "total", "cells")
    COLUMNS_FIELD_NUMBER: _ClassVar[int]
    CORRECT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    CELLS_FIELD_NUMBER: _ClassVar[int]
    columns: _containers.RepeatedScalarFieldContainer[str]
    correct: int
    total: int
    cells: _containers.RepeatedCompositeFieldContainer[LabelTruthCell]
    def __init__(self, columns: _Optional[_Iterable[str]] = ..., correct: _Optional[int] = ..., total: _Optional[int] = ..., cells: _Optional[_Iterable[_Union[LabelTruthCell, _Mapping]]] = ...) -> None: ...

class ReadLabelResponse(_message.Message):
    __slots__ = ("reading", "truth", "truth_error")
    READING_FIELD_NUMBER: _ClassVar[int]
    TRUTH_FIELD_NUMBER: _ClassVar[int]
    TRUTH_ERROR_FIELD_NUMBER: _ClassVar[int]
    reading: _label_pb2.ParseLabelResponse
    truth: LabelTruthScore
    truth_error: str
    def __init__(self, reading: _Optional[_Union[_label_pb2.ParseLabelResponse, _Mapping]] = ..., truth: _Optional[_Union[LabelTruthScore, _Mapping]] = ..., truth_error: _Optional[str] = ...) -> None: ...

class GetCatalogItemRequest(_message.Message):
    __slots__ = ("kind", "id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class CatalogPer100(_message.Message):
    __slots__ = ("energy_kcal", "protein_g", "fat_g", "saturated_fat_g", "trans_fat_g", "carbohydrate_g", "sugar_g", "sodium_mg")
    ENERGY_KCAL_FIELD_NUMBER: _ClassVar[int]
    PROTEIN_G_FIELD_NUMBER: _ClassVar[int]
    FAT_G_FIELD_NUMBER: _ClassVar[int]
    SATURATED_FAT_G_FIELD_NUMBER: _ClassVar[int]
    TRANS_FAT_G_FIELD_NUMBER: _ClassVar[int]
    CARBOHYDRATE_G_FIELD_NUMBER: _ClassVar[int]
    SUGAR_G_FIELD_NUMBER: _ClassVar[int]
    SODIUM_MG_FIELD_NUMBER: _ClassVar[int]
    energy_kcal: str
    protein_g: str
    fat_g: str
    saturated_fat_g: str
    trans_fat_g: str
    carbohydrate_g: str
    sugar_g: str
    sodium_mg: str
    def __init__(self, energy_kcal: _Optional[str] = ..., protein_g: _Optional[str] = ..., fat_g: _Optional[str] = ..., saturated_fat_g: _Optional[str] = ..., trans_fat_g: _Optional[str] = ..., carbohydrate_g: _Optional[str] = ..., sugar_g: _Optional[str] = ..., sodium_mg: _Optional[str] = ...) -> None: ...

class CatalogItem(_message.Message):
    __slots__ = ("kind", "id", "name", "brand", "category", "gtin", "unit", "serving_size", "per_100", "per_100_source", "aliases", "name_en", "refuse_rate", "data_category")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    BRAND_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    GTIN_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    SERVING_SIZE_FIELD_NUMBER: _ClassVar[int]
    PER_100_FIELD_NUMBER: _ClassVar[int]
    PER_100_SOURCE_FIELD_NUMBER: _ClassVar[int]
    ALIASES_FIELD_NUMBER: _ClassVar[int]
    NAME_EN_FIELD_NUMBER: _ClassVar[int]
    REFUSE_RATE_FIELD_NUMBER: _ClassVar[int]
    DATA_CATEGORY_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    name: str
    brand: str
    category: str
    gtin: str
    unit: str
    serving_size: str
    per_100: CatalogPer100
    per_100_source: str
    aliases: _containers.RepeatedScalarFieldContainer[str]
    name_en: str
    refuse_rate: str
    data_category: str
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., name: _Optional[str] = ..., brand: _Optional[str] = ..., category: _Optional[str] = ..., gtin: _Optional[str] = ..., unit: _Optional[str] = ..., serving_size: _Optional[str] = ..., per_100: _Optional[_Union[CatalogPer100, _Mapping]] = ..., per_100_source: _Optional[str] = ..., aliases: _Optional[_Iterable[str]] = ..., name_en: _Optional[str] = ..., refuse_rate: _Optional[str] = ..., data_category: _Optional[str] = ...) -> None: ...

class GetCatalogItemResponse(_message.Message):
    __slots__ = ("found", "item")
    FOUND_FIELD_NUMBER: _ClassVar[int]
    ITEM_FIELD_NUMBER: _ClassVar[int]
    found: bool
    item: CatalogItem
    def __init__(self, found: _Optional[bool] = ..., item: _Optional[_Union[CatalogItem, _Mapping]] = ...) -> None: ...
