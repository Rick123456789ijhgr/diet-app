"""模組四：VLM 飲食辨識與校正（RAG、自我一致性、數值替換、統計校正）。"""

from dietai.recognition.calibration import (
    CalibrationFactor,
    CalibrationLevel,
    PortionCalibrator,
    PortionObservation,
    PortionObservationStore,
)
from dietai.recognition.config import (
    CalibrationConfig,
    ConsistencyConfig,
    RagConfig,
    RecognitionConfig,
)
from dietai.recognition.consistency import (
    ConsistencyResult,
    ConsistentItem,
    aggregate_responses,
    run_self_consistency,
)
from dietai.recognition.grounding import (
    ComputedNutrients,
    GroundedFoodItem,
    compute_nutrients_from_per_100,
    edible_grams_from_gross,
    ground_item,
)
from dietai.recognition.pipeline import (
    RecognitionResult,
    format_plate_context,
    merge_crop_results,
    recognize_food,
)
from dietai.recognition.rag import (
    COARSE_PROMPT_VERSION,
    RAG_PROMPT_VERSION,
    CatalogRetriever,
    FoodCandidate,
    FoodRetriever,
    MatchReason,
    build_coarse_prompt,
    build_rag_prompt,
    match_detected_item,
    retrieve_for_queries,
)

__all__ = [
    "COARSE_PROMPT_VERSION",
    "RAG_PROMPT_VERSION",
    "CalibrationConfig",
    "CalibrationFactor",
    "CalibrationLevel",
    "CatalogRetriever",
    "ComputedNutrients",
    "ConsistencyConfig",
    "ConsistencyResult",
    "ConsistentItem",
    "FoodCandidate",
    "FoodRetriever",
    "GroundedFoodItem",
    "MatchReason",
    "PortionCalibrator",
    "PortionObservation",
    "PortionObservationStore",
    "RagConfig",
    "RecognitionConfig",
    "RecognitionResult",
    "aggregate_responses",
    "build_coarse_prompt",
    "build_rag_prompt",
    "compute_nutrients_from_per_100",
    "edible_grams_from_gross",
    "format_plate_context",
    "ground_item",
    "match_detected_item",
    "merge_crop_results",
    "recognize_food",
    "retrieve_for_queries",
    "run_self_consistency",
]
