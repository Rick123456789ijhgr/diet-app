"""模組四（E4 食物辨識與校正）的消融評測、批次執行與統計彙整。

處理邏輯一律呼叫 ``dietai.preprocess.food`` 與 ``dietai.recognition``，這裡只負責
真值解析、單張判定、消融實驗批次執行、結果寫入與 Markdown 彙整報告。
測試集鎖定由 ``read_manifest`` 執行（根目錄 CLAUDE.md 規則 7）。
"""

from __future__ import annotations

import csv
import json
import time
from collections.abc import Callable, Mapping, Sequence
from dataclasses import asdict, dataclass
from datetime import UTC, datetime
from decimal import Decimal, InvalidOperation
from pathlib import Path
from typing import Any
from uuid import UUID

from dietai.devtools.configs import config_from_override
from dietai.domain.food import FoodCatalog, ItemKind, normalize_alias
from dietai.domain.recognition import VlmClient
from dietai.evaluation.barcode import new_run_dir
from dietai.evaluation.manifest import Manifest, read_image
from dietai.preprocess.food import preprocess_food
from dietai.recognition import (
    CatalogRetriever,
    PortionCalibrator,
    RecognitionConfig,
    RecognitionResult,
    compute_nutrients_from_per_100,
    format_plate_context,
    merge_crop_results,
    recognize_food,
)

RESULTS_FILE = "recognition_results.csv"
RUN_META_FILE = "run.json"


@dataclass(frozen=True)
class TruthFoodItem:
    """單張照片真值中的一道食物。"""

    name: str
    grams: Decimal
    item_kind: ItemKind | None = None
    item_id: UUID | None = None


@dataclass(frozen=True)
class RecognitionTruth:
    """單張食物照片的真值標註（對應 manifest 的 ``truth`` JSON）。"""

    items: tuple[TruthFoodItem, ...]
    hint: str | None = None


@dataclass(frozen=True)
class RecognitionArm:
    """一組消融實驗設定（對應 ``configs/*.json``）。"""

    name: str
    description: str
    config: RecognitionConfig


@dataclass(frozen=True)
class ItemMatchScore:
    """單一命中項目的份量與熱量誤差。"""

    truth_name: str
    predicted_name: str
    truth_grams: Decimal
    raw_grams: Decimal | None
    calibrated_grams: Decimal | None
    raw_abs_err_g: float | None
    raw_rel_err: float | None
    cal_abs_err_g: float | None
    cal_rel_err: float | None
    truth_kcal: Decimal | None
    pred_kcal: Decimal | None
    energy_abs_err_kcal: float | None
    energy_rel_err: float | None


@dataclass(frozen=True)
class ImageRecognitionScore:
    """單張照片在單一實驗組下的評測分數。"""

    tp: int
    fp: int
    fn: int
    predicted_count: int
    truth_count: int
    grounded_count: int
    matches: tuple[ItemMatchScore, ...]

    @property
    def precision(self) -> float:
        return (
            self.tp / self.predicted_count
            if self.predicted_count > 0
            else (1.0 if self.truth_count == 0 else 0.0)
        )

    @property
    def recall(self) -> float:
        return (
            self.tp / self.truth_count
            if self.truth_count > 0
            else (1.0 if self.predicted_count == 0 else 0.0)
        )

    @property
    def f1(self) -> float:
        p, r = self.precision, self.recall
        return 2 * p * r / (p + r) if (p + r) > 0 else 0.0

    @property
    def hallucination_rate(self) -> float:
        return self.fp / self.predicted_count if self.predicted_count > 0 else 0.0


@dataclass(frozen=True)
class ArmSummary:
    """單一實驗組的跨影像彙整統計。"""

    arm: str
    images: int
    errors: int
    tp: int
    fp: int
    fn: int
    micro_precision: float
    micro_recall: float
    micro_f1: float
    grounding_rate: float
    hallucination_rate: float
    raw_portion_mae_g: float | None
    raw_portion_mape: float | None
    cal_portion_mae_g: float | None
    cal_portion_mape: float | None
    energy_mae_kcal: float | None
    energy_mape: float | None
    avg_vlm_calls: float
    avg_latency_ms: float


@dataclass(frozen=True)
class RecognitionRunSummary:
    """一次完整消融實驗執行的摘要。"""

    out_dir: Path
    arms: tuple[str, ...]
    images: int
    errors: int
    duration_s: float


def parse_recognition_truth(raw: str, *, base_dir: Path | None = None) -> RecognitionTruth:
    """解析 manifest 的 ``truth`` 欄（JSON 字串或相對於 ``base_dir`` 的 JSON 檔案路徑）。"""
    text = raw.strip()
    if not text:
        return RecognitionTruth(items=(), hint=None)

    if not text.startswith("{") and not text.startswith("[") and base_dir is not None:
        candidate = (base_dir / text).resolve()
        if candidate.is_file():
            text = candidate.read_text(encoding="utf-8-sig").strip()

    try:
        payload = json.loads(text)
    except json.JSONDecodeError as exc:
        raise ValueError(f"truth 不是合法的 JSON：{exc}") from exc

    hint: str | None = None
    if isinstance(payload, dict):
        raw_items = payload.get("items", [])
        raw_hint = payload.get("hint")
        hint = str(raw_hint).strip() or None if raw_hint is not None else None
    elif isinstance(payload, list):
        raw_items = payload
    else:
        raise ValueError("truth JSON 必須為物件或陣列")

    if not isinstance(raw_items, list):
        raise ValueError("truth.items 必須為陣列")

    items: list[TruthFoodItem] = []
    for idx, entry in enumerate(raw_items):
        if not isinstance(entry, dict):
            raise ValueError(f"truth.items[{idx}] 必須為物件")
        name = str(entry.get("name", "")).strip()
        if not name:
            raise ValueError(f"truth.items[{idx}] 缺少有效的 name")
        try:
            grams = Decimal(str(entry["grams"]).strip())
        except (KeyError, InvalidOperation) as exc:
            raise ValueError(f"truth.items[{idx}] 缺少有效的 grams") from exc
        if not grams.is_finite() or grams <= 0:
            raise ValueError(f"truth.items[{idx}].grams 必須為正數，收到 {grams}")

        kind_raw = entry.get("item_kind")
        id_raw = entry.get("item_id")
        kind: ItemKind | None = None
        uid: UUID | None = None
        if kind_raw is not None or id_raw is not None:
            if kind_raw not in ("product", "food"):
                raise ValueError(f"truth.items[{idx}].item_kind 無效：{kind_raw!r}")
            kind = kind_raw
            uid = UUID(str(id_raw))
        items.append(TruthFoodItem(name=name, grams=grams, item_kind=kind, item_id=uid))
    return RecognitionTruth(items=tuple(items), hint=hint)


def load_recognition_arm(path: Path) -> RecognitionArm:
    """從單一 JSON 檔載入實驗組設定。"""
    data = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(data, dict):
        raise ValueError(f"實驗組設定必須是 JSON 物件：{path}")
    name = str(data.get("name") or path.stem).strip()
    description = str(data.get("description") or "").strip()
    cfg_raw = data.get("config", {})
    cfg = config_from_override(RecognitionConfig, cfg_raw)
    return RecognitionArm(name=name, description=description, config=cfg)


def load_recognition_arms(
    configs_dir: Path,
    only: Sequence[str] = (),
) -> tuple[RecognitionArm, ...]:
    """載入資料夾中全部（或 ``only`` 指定的）消融實驗組設定。"""
    files = sorted(configs_dir.glob("*.json"))
    if not files:
        raise ValueError(f"找不到任何實驗組設定檔：{configs_dir}")
    by_name = {arm.name: arm for arm in (load_recognition_arm(p) for p in files)}
    if not only:
        return tuple(by_name[k] for k in sorted(by_name))
    selected: list[RecognitionArm] = []
    for name in only:
        if name not in by_name:
            raise ValueError(f"找不到實驗組 {name!r}，可用：{', '.join(sorted(by_name))}")
        selected.append(by_name[name])
    return tuple(selected)


def score_recognition(
    result: RecognitionResult,
    truth: RecognitionTruth,
    catalog: FoodCatalog,
) -> ImageRecognitionScore:
    """將單張辨識結果與真值逐項配對，計算 F1、幻覺率、份量誤差與熱量誤差。"""
    remaining = list(truth.items)
    matches: list[ItemMatchScore] = []
    grounded_count = sum(1 for it in result.items if it.matched_item is not None)

    for pred in result.items:
        matched_idx = _find_matching_truth_index(pred, remaining)
        if matched_idx is None:
            continue
        t_item = remaining.pop(matched_idx)

        raw_abs, raw_rel = _decimal_errors(pred.raw_estimated_grams, t_item.grams)
        cal_abs, cal_rel = _decimal_errors(pred.calibrated_grams, t_item.grams)

        truth_kcal = _truth_energy_kcal(t_item, catalog)
        pred_kcal = pred.nutrients.energy_kcal if pred.nutrients is not None else None
        e_abs, e_rel = _decimal_errors(pred_kcal, truth_kcal)

        matches.append(
            ItemMatchScore(
                truth_name=t_item.name,
                predicted_name=pred.detected_name,
                truth_grams=t_item.grams,
                raw_grams=pred.raw_estimated_grams,
                calibrated_grams=pred.calibrated_grams,
                raw_abs_err_g=raw_abs,
                raw_rel_err=raw_rel,
                cal_abs_err_g=cal_abs,
                cal_rel_err=cal_rel,
                truth_kcal=truth_kcal,
                pred_kcal=pred_kcal,
                energy_abs_err_kcal=e_abs,
                energy_rel_err=e_rel,
            )
        )

    tp = len(matches)
    fp = len(result.items) - tp
    fn = len(remaining)
    return ImageRecognitionScore(
        tp=tp,
        fp=fp,
        fn=fn,
        predicted_count=len(result.items),
        truth_count=len(truth.items),
        grounded_count=grounded_count,
        matches=tuple(matches),
    )


def run_recognition_ablation(
    manifest: Manifest,
    client: VlmClient,
    catalog: FoodCatalog,
    arms: Sequence[RecognitionArm],
    out_dir: Path,
    *,
    calibrator: PortionCalibrator | None = None,
    seed: int = 0,
    include_test: bool = False,
    label: str = "",
    progress: Callable[[int, int], None] | None = None,
) -> RecognitionRunSummary:
    """對 manifest 的每張影像執行所有消融實驗組。

    結果輸出至 ``out_dir`` 的 ``recognition_results.csv`` 與 ``run.json``。
    """
    if not arms:
        raise ValueError("arms 不可為空")
    out_dir.mkdir(parents=True, exist_ok=True)
    base_dir = manifest.path.parent

    t0 = time.perf_counter()
    retrievers = {arm.name: CatalogRetriever(catalog, arm.config.rag) for arm in arms}
    total = len(manifest.items) * len(arms)
    done = 0
    errors = 0

    fieldnames = [
        "arm",
        "id",
        "split",
        "error",
        "tp",
        "fp",
        "fn",
        "predicted_count",
        "truth_count",
        "grounded_count",
        "raw_portion_mae_g",
        "raw_portion_mape",
        "cal_portion_mae_g",
        "cal_portion_mape",
        "energy_mae_kcal",
        "energy_mape",
        "vlm_calls",
        "latency_ms",
        "warnings",
        *manifest.tag_columns,
    ]

    csv_path = out_dir / RESULTS_FILE
    with csv_path.open("w", encoding="utf-8", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=fieldnames)
        writer.writeheader()

        for item in manifest.items:
            truth = parse_recognition_truth(item.truth, base_dir=base_dir)
            try:
                img = read_image(item.image)
                img_err = ""
            except Exception as exc:
                img = None
                img_err = str(exc)

            for arm in arms:
                row: dict[str, Any] = {
                    "arm": arm.name,
                    "id": item.id,
                    "split": item.split,
                    **{col: item.tags.get(col, "") for col in manifest.tag_columns},
                }
                if img is None:
                    errors += 1
                    row.update(_error_row(img_err))
                    writer.writerow(row)
                    done += 1
                    if progress is not None:
                        progress(done, total)
                    continue

                start = time.perf_counter()
                try:
                    res = _run_single_image(
                        img,
                        client,
                        retrievers[arm.name],
                        hint=truth.hint,
                        calibrator=calibrator,
                        seed=seed,
                        cfg=arm.config,
                    )
                    latency_ms = (time.perf_counter() - start) * 1000.0
                    score = score_recognition(res, truth, catalog)
                    vlm_calls = len(res.consistency.responses) + (
                        1 if res.coarse_response is not None else 0
                    )
                    row.update(
                        {
                            "error": "",
                            "tp": score.tp,
                            "fp": score.fp,
                            "fn": score.fn,
                            "predicted_count": score.predicted_count,
                            "truth_count": score.truth_count,
                            "grounded_count": score.grounded_count,
                            "raw_portion_mae_g": _mean_str(
                                [m.raw_abs_err_g for m in score.matches]
                            ),
                            "raw_portion_mape": _mean_str([m.raw_rel_err for m in score.matches]),
                            "cal_portion_mae_g": _mean_str(
                                [m.cal_abs_err_g for m in score.matches]
                            ),
                            "cal_portion_mape": _mean_str([m.cal_rel_err for m in score.matches]),
                            "energy_mae_kcal": _mean_str(
                                [m.energy_abs_err_kcal for m in score.matches]
                            ),
                            "energy_mape": _mean_str([m.energy_rel_err for m in score.matches]),
                            "vlm_calls": vlm_calls,
                            "latency_ms": f"{latency_ms:.2f}",
                            "warnings": "|".join(w.value for w in res.warnings),
                        }
                    )
                except Exception as exc:
                    errors += 1
                    row.update(_error_row(str(exc)))
                writer.writerow(row)
                done += 1
                if progress is not None:
                    progress(done, total)

    duration_s = time.perf_counter() - t0
    meta = {
        "experiment": "e4_recognition",
        "created_at": datetime.now(UTC).isoformat(),
        "label": label,
        "model": client.model_name,
        "seed": seed,
        "include_test": include_test,
        "duration_s": round(duration_s, 3),
        "manifest": {
            "path": str(manifest.path),
            "sha256": manifest.sha256,
            "count": len(manifest.items),
            "excluded_test": manifest.excluded_test,
            "tag_columns": list(manifest.tag_columns),
        },
        "arms": [
            {
                "name": a.name,
                "description": a.description,
                "config": asdict(a.config),
            }
            for a in arms
        ],
    }
    (out_dir / RUN_META_FILE).write_text(
        json.dumps(meta, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    return RecognitionRunSummary(
        out_dir=out_dir,
        arms=tuple(a.name for a in arms),
        images=len(manifest.items),
        errors=errors,
        duration_s=duration_s,
    )


def read_recognition_run(run_dir: Path) -> tuple[dict[str, Any], list[dict[str, str]]]:
    """讀回 ``run.json`` 與 ``recognition_results.csv``。"""
    meta = json.loads((run_dir / RUN_META_FILE).read_text(encoding="utf-8"))
    with (run_dir / RESULTS_FILE).open("r", encoding="utf-8", newline="") as f:
        rows = list(csv.DictReader(f))
    return meta, rows


def summarize_recognition(rows: Sequence[Mapping[str, str]]) -> tuple[ArmSummary, ...]:
    """依實驗組彙整辨識 F1、對齊率、幻覺率、份量與熱量誤差。"""
    by_arm: dict[str, list[Mapping[str, str]]] = {}
    for row in rows:
        by_arm.setdefault(row["arm"], []).append(row)

    summaries: list[ArmSummary] = []
    for arm, group in by_arm.items():
        ok_rows = [r for r in group if not r.get("error")]
        errors = len(group) - len(ok_rows)
        tp = sum(int(r["tp"]) for r in ok_rows)
        fp = sum(int(r["fp"]) for r in ok_rows)
        fn = sum(int(r["fn"]) for r in ok_rows)
        pred_total = sum(int(r["predicted_count"]) for r in ok_rows)
        grounded_total = sum(int(r["grounded_count"]) for r in ok_rows)

        prec = tp / pred_total if pred_total > 0 else 0.0
        rec = tp / (tp + fn) if (tp + fn) > 0 else 0.0
        f1 = 2 * prec * rec / (prec + rec) if (prec + rec) > 0 else 0.0
        grounding_rate = grounded_total / pred_total if pred_total > 0 else 0.0
        hallucination_rate = fp / pred_total if pred_total > 0 else 0.0

        avg_calls = sum(int(r["vlm_calls"]) for r in ok_rows) / len(ok_rows) if ok_rows else 0.0
        avg_lat = sum(float(r["latency_ms"]) for r in ok_rows) / len(ok_rows) if ok_rows else 0.0
        summaries.append(
            ArmSummary(
                arm=arm,
                images=len(group),
                errors=errors,
                tp=tp,
                fp=fp,
                fn=fn,
                micro_precision=prec,
                micro_recall=rec,
                micro_f1=f1,
                grounding_rate=grounding_rate,
                hallucination_rate=hallucination_rate,
                raw_portion_mae_g=_col_mean(ok_rows, "raw_portion_mae_g"),
                raw_portion_mape=_col_mean(ok_rows, "raw_portion_mape"),
                cal_portion_mae_g=_col_mean(ok_rows, "cal_portion_mae_g"),
                cal_portion_mape=_col_mean(ok_rows, "cal_portion_mape"),
                energy_mae_kcal=_col_mean(ok_rows, "energy_mae_kcal"),
                energy_mape=_col_mean(ok_rows, "energy_mape"),
                avg_vlm_calls=avg_calls,
                avg_latency_ms=avg_lat,
            )
        )
    return tuple(summaries)


def recognition_report_markdown(
    meta: Mapping[str, Any],
    rows: Sequence[Mapping[str, str]],
) -> str:
    """產出 E4 食物辨識消融實驗的 Markdown 摘要報告。"""
    summaries = summarize_recognition(rows)
    lines = [
        "# E4 食物辨識與校正消融報告",
        "",
        f"- 模型：`{meta.get('model', '')}`",
        f"- 隨機種子：`{meta.get('seed', '')}`",
        f"- 納入測試集：`{meta.get('include_test', False)}`",
        f"- 樣本數：{meta.get('manifest', {}).get('count', 0)}"
        f"（排除測試集：{meta.get('manifest', {}).get('excluded_test', 0)}）",
        "",
        (
            "| 實驗組 | Precision | Recall | F1 | 對齊率 | 幻覺率 "
            "| 校正前 MAE (g) | 校正後 MAE (g) | 校正後 MAPE | 熱量 MAE (kcal) | 平均 VLM 呼叫 |"
        ),
        "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |",
    ]
    for s in summaries:
        lines.append(
            f"| `{s.arm}` | {s.micro_precision:.1%} | {s.micro_recall:.1%} | {s.micro_f1:.1%} | "
            f"{s.grounding_rate:.1%} | {s.hallucination_rate:.1%} | "
            f"{_fmt_opt(s.raw_portion_mae_g, '.1f')} | {_fmt_opt(s.cal_portion_mae_g, '.1f')} | "
            f"{_fmt_opt(s.cal_portion_mape, '.1%')} | {_fmt_opt(s.energy_mae_kcal, '.1f')} | "
            f"{s.avg_vlm_calls:.2f} |"
        )
    lines.append("")
    return "\n".join(lines)


# ---------------------------------------------------------------- 內部輔助函式


def _run_single_image(
    img: Any,
    client: VlmClient,
    retriever: CatalogRetriever,
    *,
    hint: str | None,
    calibrator: PortionCalibrator | None,
    seed: int,
    cfg: RecognitionConfig,
) -> RecognitionResult:
    prep = preprocess_food(img, cfg.food)
    plate_context = format_plate_context(prep.plates, (img.shape[0], img.shape[1]))
    if cfg.food.enable_crop and prep.crops:
        crop_results = [
            recognize_food(
                crop.jpeg,
                client,
                retriever,
                hint=hint,
                plate_context=plate_context,
                calibrator=calibrator,
                seed=seed + idx * 100,
                cfg=cfg,
            )
            for idx, crop in enumerate(prep.crops)
        ]
        return merge_crop_results(crop_results)
    return recognize_food(
        prep.whole.jpeg,
        client,
        retriever,
        hint=hint,
        plate_context=plate_context,
        calibrator=calibrator,
        seed=seed,
        cfg=cfg,
    )


def _find_matching_truth_index(
    pred: Any,
    remaining: Sequence[TruthFoodItem],
) -> int | None:
    if pred.matched_item is not None:
        for i, t in enumerate(remaining):
            if (
                t.item_kind is not None
                and t.item_id is not None
                and pred.matched_item.kind == t.item_kind
                and pred.matched_item.id == t.item_id
            ):
                return i

    pred_norms = {normalize_alias(pred.detected_name)}
    if pred.matched_item is not None:
        pred_norms.add(normalize_alias(pred.matched_item.name))
    pred_norms.discard("")
    for i, t in enumerate(remaining):
        t_norm = normalize_alias(t.name)
        if t_norm and t_norm in pred_norms:
            return i
    return None


def _truth_energy_kcal(t_item: TruthFoodItem, catalog: FoodCatalog) -> Decimal | None:
    if t_item.item_kind is None or t_item.item_id is None:
        return None
    food = catalog.get(t_item.item_kind, t_item.item_id)
    if food is None or food.per_100_source is None:
        return None
    return compute_nutrients_from_per_100(food.per_100, t_item.grams).energy_kcal


def _decimal_errors(
    pred: Decimal | None,
    truth: Decimal | None,
) -> tuple[float | None, float | None]:
    if pred is None or truth is None:
        return None, None
    abs_err = abs(float(pred - truth))
    rel_err = abs_err / float(truth) if truth > 0 else None
    return abs_err, rel_err


def _error_row(message: str) -> dict[str, Any]:
    return {
        "error": message,
        "tp": 0,
        "fp": 0,
        "fn": 0,
        "predicted_count": 0,
        "truth_count": 0,
        "grounded_count": 0,
        "raw_portion_mae_g": "",
        "raw_portion_mape": "",
        "cal_portion_mae_g": "",
        "cal_portion_mape": "",
        "energy_mae_kcal": "",
        "energy_mape": "",
        "vlm_calls": 0,
        "latency_ms": "0.00",
        "warnings": "",
    }


def _mean_str(values: Sequence[float | None]) -> str:
    valid = [v for v in values if v is not None]
    if not valid:
        return ""
    return f"{sum(valid) / len(valid):.4f}"


def _col_mean(rows: Sequence[Mapping[str, str]], col: str) -> float | None:
    vals = [float(r[col]) for r in rows if r.get(col, "").strip() != ""]
    if not vals:
        return None
    return sum(vals) / len(vals)


def _fmt_opt(value: float | None, spec: str) -> str:
    return "—" if value is None else format(value, spec)


__all__ = [
    "RESULTS_FILE",
    "RUN_META_FILE",
    "ArmSummary",
    "ImageRecognitionScore",
    "ItemMatchScore",
    "RecognitionArm",
    "RecognitionRunSummary",
    "RecognitionTruth",
    "TruthFoodItem",
    "load_recognition_arm",
    "load_recognition_arms",
    "new_run_dir",
    "parse_recognition_truth",
    "read_recognition_run",
    "recognition_report_markdown",
    "run_recognition_ablation",
    "score_recognition",
    "summarize_recognition",
]
