"""E4 食物辨識與校正消融實驗執行腳本。

    python run.py --manifest synthetic/manifest.csv --fake --label dryrun
    python run.py --manifest data/manifest.csv --model gemini/gemini-2.5-flash --label dev1
    python run.py --manifest data/manifest.csv --model ... --include-test --label final

所有處理、判定與統計都在 ``dietai.evaluation.recognition``，這裡只解析參數。
"""

from __future__ import annotations

import argparse
import os
import sys
from decimal import Decimal
from pathlib import Path
from uuid import UUID

from dietai.adapters.cache import FileCache
from dietai.adapters.db import InMemoryCatalog, PostgresCatalog, PostgresPortionStore
from dietai.adapters.llm import CachedVlmClient, FakeVlmClient, LiteLlmVlmClient
from dietai.domain.food import FoodCatalog
from dietai.domain.recognition import VlmClient, VlmDetectedItem, VlmRequest, VlmResponse
from dietai.evaluation.manifest import read_manifest
from dietai.evaluation.recognition import (
    load_recognition_arms,
    new_run_dir,
    read_recognition_run,
    recognition_report_markdown,
    run_recognition_ablation,
)
from dietai.recognition import CalibrationConfig, PortionCalibrator, PortionObservation

HERE = Path(__file__).resolve().parent


def _make_fake_client() -> VlmClient:
    """離線試跑用的假 VLM：模擬穩定 1.25 倍低估與偶發幻覺，驗證消融流程。"""
    call_idx = [0]

    def _handler(req: VlmRequest) -> VlmResponse:
        call_idx[0] += 1
        items = [
            VlmDetectedItem(
                name="白飯",
                estimated_grams=Decimal("160"),
                confidence=0.9,
                matched_candidate_index=0 if "[0]" in req.prompt else None,
            )
        ]
        if req.temperature > 0 and call_idx[0] % 3 == 1:
            items.append(
                VlmDetectedItem(name="偶發幻覺菜色", estimated_grams=Decimal("90"), confidence=0.55)
            )
        return VlmResponse(
            items=tuple(items),
            model="fake/e4-dryrun",
            prompt_version=req.prompt_version,
        )

    return FakeVlmClient(handler=_handler, model_name="fake/e4-dryrun")


def _make_fake_calibrator() -> PortionCalibrator:
    rice_id = UUID("00000000-0000-4000-9000-000000000001")
    obs = [
        PortionObservation(
            predicted_grams=Decimal("160"),
            actual_grams=Decimal("200"),
            item_key=("food", rice_id),
            category="穀物類",
        )
        for _ in range(5)
    ]
    return PortionCalibrator.fit(obs, CalibrationConfig(min_samples_item=3, shrinkage_k=1.0))


def main(argv: list[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")  # type: ignore[union-attr]
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawTextHelpFormatter)
    p.add_argument("--manifest", type=Path, required=True, help="manifest CSV（truth 為真值 JSON）")
    p.add_argument("--configs", type=Path, default=HERE / "configs", help="消融實驗組設定資料夾")
    p.add_argument("--only", default="", help="只跑指定的實驗組（逗號分隔）")
    p.add_argument(
        "--model", default="", help="LiteLLM 模型名稱（未填且未加 --fake 時讀 LLM_MODEL）"
    )
    p.add_argument(
        "--fake", action="store_true", help="使用離線假 VLM 與示範食物清單（端到端試跑）"
    )
    p.add_argument("--seed", type=int, default=0, help="隨機種子")
    p.add_argument("--cache", type=Path, default=HERE / ".vlm_cache", help="VLM 回應快取資料夾")
    p.add_argument("--out", type=Path, default=HERE / "runs", help="執行結果上層資料夾")
    p.add_argument("--label", default="", help="執行名稱")
    p.add_argument(
        "--include-test", action="store_true", help="納入測試集（只限正式實驗，會記錄在 run.json）"
    )
    args = p.parse_args(argv)

    only = [s.strip() for s in args.only.split(",") if s.strip()]
    try:
        arms = load_recognition_arms(args.configs, only)
        manifest = read_manifest(args.manifest, include_test=args.include_test)
    except (OSError, ValueError) as exc:
        p.error(str(exc))

    if manifest.excluded_test:
        print(f"測試集已鎖定：排除 {manifest.excluded_test} 張（正式實驗請加 --include-test）")
    if not manifest.items:
        p.error("manifest 沒有可執行的影像")

    catalog: FoodCatalog
    calibrator: PortionCalibrator | None = None
    if args.fake:
        client = _make_fake_client()
        catalog = InMemoryCatalog.sample()
        calibrator = _make_fake_calibrator()
    else:
        model = args.model.strip() or os.environ.get("LLM_MODEL", "").strip()
        if not model:
            p.error("請指定 --model、設定 LLM_MODEL，或使用 --fake 進行離線試跑")
        raw_client = LiteLlmVlmClient(
            model,
            api_key=os.environ.get("LLM_API_KEY", "").strip() or None,
            api_base=os.environ.get("LLM_API_BASE", "").strip() or None,
        )
        client = CachedVlmClient(raw_client, FileCache(args.cache))
        dsn = os.environ.get("DATABASE_URL", "").strip()
        if dsn:
            catalog = PostgresCatalog(dsn)
            obs = PostgresPortionStore(dsn).observations()
            if obs:
                calibrator = PortionCalibrator.fit(obs)
        else:
            catalog = InMemoryCatalog.sample()

    out = new_run_dir(args.out, args.label)
    print(f"{len(manifest.items)} 張影像 × {len(arms)} 組消融 → {out}")
    summary = run_recognition_ablation(
        manifest,
        client,
        catalog,
        arms,
        out,
        calibrator=calibrator,
        seed=args.seed,
        include_test=args.include_test,
        label=args.label,
    )
    meta, rows = read_recognition_run(out)
    (out / "summary.md").write_text(recognition_report_markdown(meta, rows), encoding="utf-8")
    print(f"完成（{summary.duration_s:.2f} 秒，錯誤 {summary.errors} 次）")
    print(f"摘要：{out / 'summary.md'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
