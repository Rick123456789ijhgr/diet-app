"""gRPC 服務測試：以真實連線呼叫 PreprocessService 與 WorkbenchService。"""

from __future__ import annotations

import json
import time

import grpc
import pytest
from google.rpc import error_details_pb2
from grpc_health.v1 import health_pb2, health_pb2_grpc
from grpc_status import rpc_status

from dietai.devtools.images import encode_png
from dietai.preprocess import QualityConfig, check_quality
from dietai.synthetic import label_perspective_scene, label_scene
from dietai.v1 import preprocess_pb2, preprocess_pb2_grpc, workbench_pb2, workbench_pb2_grpc

SMALL = label_scene(240, 320, seed=1)


def _expect_error(call, code: grpc.StatusCode, reason: str, field: str | None = None) -> None:
    with pytest.raises(grpc.RpcError) as exc:
        call()
    assert exc.value.code() == code
    status = rpc_status.from_call(exc.value)
    assert status is not None
    info = error_details_pb2.ErrorInfo()
    assert status.details[0].Unpack(info)
    assert info.reason == reason
    assert info.domain == "dietai"
    assert info.metadata.get("field") == field


@pytest.fixture(scope="module")
def wb(dev_server):
    return workbench_pb2_grpc.WorkbenchServiceStub(dev_server.channel)


@pytest.fixture(scope="module")
def pre(dev_server):
    return preprocess_pb2_grpc.PreprocessServiceStub(dev_server.channel)


@pytest.fixture(scope="module")
def uploaded(wb) -> workbench_pb2.ImageRef:
    resp = wb.PutImage(workbench_pb2.PutImageRequest(encoded=encode_png(SMALL), name="small.png"))
    return resp.image


def _quality(pre, image_id: str, config: dict | None = None):
    return pre.CheckQuality(
        preprocess_pb2.CheckQualityRequest(
            image=preprocess_pb2.ImageInput(image_id=image_id),
            config=preprocess_pb2.ConfigOverride(json=json.dumps(config) if config else ""),
        )
    )


def _degrade(wb, image_id: str, d: dict) -> workbench_pb2.ImageRef:
    req = workbench_pb2.DegradeRequest(image_id=image_id, degradation_json=json.dumps(d))
    return wb.Degrade(req).image


def _view(wb, image_id: str, view: str):
    return wb.RenderView(workbench_pb2.RenderViewRequest(image_id=image_id, view=view))


def test_health_reports_both_services(dev_server):
    stub = health_pb2_grpc.HealthStub(dev_server.channel)
    for name in ("", "dietai.v1.PreprocessService", "dietai.v1.WorkbenchService"):
        resp = stub.Check(health_pb2.HealthCheckRequest(service=name))
        assert resp.status == health_pb2.HealthCheckResponse.SERVING


def test_put_image(uploaded):
    assert (uploaded.width, uploaded.height) == (320, 240)
    assert uploaded.description == "small.png"
    assert uploaded.truth_json == ""


def test_put_image_rejects_test_split_photo(start_server, tmp_path):
    """上傳內容與測試集照片位元組相同時回 SPLIT_LOCKED；其他影像照常上傳（規則 7）。"""
    locked = encode_png(SMALL)
    folder = tmp_path / "splits" / "test" / "o_a01"
    folder.mkdir(parents=True)
    (folder / "x.png").write_bytes(locked)
    server = start_server(dev_tools=True, test_split_roots=(tmp_path,))
    stub = workbench_pb2_grpc.WorkbenchServiceStub(server.channel)
    _expect_error(
        lambda: stub.PutImage(workbench_pb2.PutImageRequest(encoded=locked)),
        grpc.StatusCode.PERMISSION_DENIED,
        "SPLIT_LOCKED",
    )
    other = encode_png(label_scene(240, 320, seed=2))
    assert stub.PutImage(workbench_pb2.PutImageRequest(encoded=other)).image.image_id


def test_put_image_rejects_garbage(wb):
    _expect_error(
        lambda: wb.PutImage(workbench_pb2.PutImageRequest(encoded=b"not an image")),
        grpc.StatusCode.INVALID_ARGUMENT,
        "IMAGE_DECODE_FAILED",
        "encoded",
    )


def test_check_quality_matches_library(pre, uploaded):
    # SMALL 低於預設解析度門檻，低解析度時不判模糊；放寬門檻以測模糊警告
    resp = _quality(pre, uploaded.image_id, {"blur_min": 5000, "min_short_side": 1})
    expected = check_quality(SMALL, QualityConfig(blur_min=5000.0, min_short_side=1))
    assert resp.blur_score == pytest.approx(expected.blur_score)
    assert resp.dark_ratio == pytest.approx(expected.exposure.dark_ratio)
    assert list(resp.warnings) == [w.value for w in expected.warnings]
    assert "TOO_BLURRY" in resp.warnings
    assert resp.passed is False
    assert [s.name for s in resp.steps] == [s.name for s in expected.steps]
    assert json.loads(resp.steps[1].params_json) == {"blur_short_side": 480, "blur_min": 5000.0}


def test_check_quality_with_encoded_image(pre):
    req = preprocess_pb2.CheckQualityRequest(
        image=preprocess_pb2.ImageInput(encoded=encode_png(SMALL))
    )
    assert pre.CheckQuality(req).blur_score == pytest.approx(check_quality(SMALL).blur_score)


def test_check_quality_errors(pre, uploaded):
    _expect_error(
        lambda: _quality(pre, uploaded.image_id, {"blur_min": "high"}),
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_CONFIG",
        "blur_min",
    )
    _expect_error(lambda: _quality(pre, "missing"), grpc.StatusCode.NOT_FOUND, "IMAGE_NOT_FOUND")
    _expect_error(
        lambda: pre.CheckQuality(preprocess_pb2.CheckQualityRequest()),
        grpc.StatusCode.INVALID_ARGUMENT,
        "IMAGE_REQUIRED",
        "image",
    )


def test_config_schemas(wb):
    data = json.loads(wb.GetConfigSchemas(workbench_pb2.GetConfigSchemasRequest()).json)
    names = [c["name"] for c in data["classes"]]
    assert "QualityConfig" in names
    assert "Degradation" in names


def test_synthesize_keeps_truth(wb):
    req = workbench_pb2.SynthesizeRequest(scene="nutrition", params_json='{"seed": 2}')
    assert len(json.loads(wb.Synthesize(req).image.truth_json)["quad"]) == 4
    _expect_error(
        lambda: wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="moon")),
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_PARAMS",
        "scene",
    )


def test_degrade_caches_results(wb, uploaded):
    assert _degrade(wb, uploaded.image_id, {}).image_id == uploaded.image_id  # 沒有退化
    blurred = _degrade(wb, uploaded.image_id, {"blur_sigma": 3})
    assert blurred.image_id != uploaded.image_id
    assert "退化 1 項" in blurred.description
    # 同樣的參數（3 與 3.0）直接重用
    assert _degrade(wb, uploaded.image_id, {"blur_sigma": 3.0}).image_id == blurred.image_id
    _expect_error(
        lambda: _degrade(wb, uploaded.image_id, {"scale": 0}),
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_CONFIG",
        "scale",
    )


def test_degrade_keeps_truth_only_without_geometry_change(wb):
    food = wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="food")).image
    assert _degrade(wb, food.image_id, {"gain": 0.5}).truth_json == food.truth_json
    assert _degrade(wb, food.image_id, {"scale": 0.5}).truth_json == ""


def test_degrade_with_geometry_keeps_position_free_truth(wb):
    # 旋轉或縮放後條碼內容仍成立，只拿掉與位置有關的鍵（review B6）
    code = wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="ean13")).image
    rotated = _degrade(wb, code.image_id, {"rotate_deg": 10})
    assert rotated.truth_json and json.loads(rotated.truth_json) == json.loads(code.truth_json)
    label = wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="nutrition")).image
    # 營養標示：欄位值與位置無關而保留，四角拿掉
    rotated_label = json.loads(_degrade(wb, label.image_id, {"rotate_deg": 10}).truth_json)
    assert "quad" not in rotated_label
    assert rotated_label["facts"] == json.loads(label.truth_json)["facts"]


def test_render_views_and_artifact(wb, uploaded):
    hist = _view(wb, uploaded.image_id, "histogram")
    assert sum(json.loads(hist.data_json)["counts"]) == 320 * 240
    assert not hist.HasField("image")

    lap = _view(wb, uploaded.image_id, "laplacian").image
    assert _view(wb, uploaded.image_id, "laplacian").image.image_id == lap.image_id  # 快取
    art = wb.GetArtifact(workbench_pb2.GetArtifactRequest(id=lap.image_id))
    assert art.content_type == "image/jpeg"
    assert art.encoded[:2] == b"\xff\xd8"

    _expect_error(
        lambda: _view(wb, uploaded.image_id, "nope"),
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_PARAMS",
        "view",
    )


def test_prod_mode_has_no_workbench(prod_server):
    wb = workbench_pb2_grpc.WorkbenchServiceStub(prod_server.channel)
    with pytest.raises(grpc.RpcError) as exc:
        wb.GetConfigSchemas(workbench_pb2.GetConfigSchemasRequest())
    assert exc.value.code() == grpc.StatusCode.UNIMPLEMENTED
    pre = preprocess_pb2_grpc.PreprocessServiceStub(prod_server.channel)
    _expect_error(
        lambda: _quality(pre, "anything"),
        grpc.StatusCode.FAILED_PRECONDITION,
        "DEV_TOOLS_DISABLED",
    )


@pytest.mark.slow
def test_tuning_round_trip_is_fast(wb, pre):
    """1080p 合成影像調參一次（退化＋品質檢查）的 Python 端耗時。

    ADR 0003 的目標 200 ms 含 Go 與前端，Python 端須留足餘裕。
    """
    base = wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="label")).image
    timings = []
    for sigma in (1.0, 1.5, 2.0, 2.5, 3.0):
        start = time.perf_counter()
        ref = _degrade(wb, base.image_id, {"blur_sigma": sigma})
        _quality(pre, ref.image_id)
        timings.append((time.perf_counter() - start) * 1000)
    assert sorted(timings)[len(timings) // 2] < 150, timings


def _synth(wb, scene: str, params: dict | None = None) -> workbench_pb2.ImageRef:
    req = workbench_pb2.SynthesizeRequest(scene=scene, params_json=json.dumps(params or {}))
    return wb.Synthesize(req).image


def _by_id(image_id: str) -> preprocess_pb2.ImageInput:
    return preprocess_pb2.ImageInput(image_id=image_id)


def test_decode_barcode_ladder(wb, pre):
    ref = _synth(wb, "ean13", {"code": "4710088410108"})
    resp = pre.DecodeBarcode(preprocess_pb2.DecodeBarcodeRequest(image=_by_id(ref.image_id)))
    assert resp.success
    assert resp.success_index >= 0
    assert resp.hits[0].text == "4710088410108"
    assert resp.hits[0].format == "EAN13"
    assert len(resp.hits[0].corners) == 4
    assert resp.attempts[resp.success_index].rung == resp.success_rung

    # 只用原圖（E1 的對照組）：rungs 由覆寫指定
    only_raw = preprocess_pb2.DecodeBarcodeRequest(
        image=_by_id(ref.image_id), ladder=preprocess_pb2.ConfigOverride(json='{"rungs": ["raw"]}')
    )
    assert [a.rung for a in pre.DecodeBarcode(only_raw).attempts] == ["raw"]


def test_decode_barcode_failure_keeps_index_negative(wb, pre):
    ref = _synth(wb, "label", {"height": 120, "width": 160})
    resp = pre.DecodeBarcode(preprocess_pb2.DecodeBarcodeRequest(image=_by_id(ref.image_id)))
    assert not resp.success
    assert resp.success_index == -1
    assert "BARCODE_NOT_FOUND" in resp.warnings


def test_locate_invoice_qr_keeps_raw_bytes(wb, pre):
    ref = _synth(wb, "invoice")
    truth = json.loads(ref.truth_json)
    resp = pre.LocateInvoiceQr(preprocess_pb2.LocateInvoiceQrRequest(image=_by_id(ref.image_id)))
    assert resp.HasField("left") and resp.HasField("right")
    # 中文以 Big5 位元組原樣傳回，由 Go 解碼
    assert resp.left.raw == truth["left"].encode("big5")
    assert resp.right.raw == truth["right"].encode("big5")


def test_preprocess_label_outputs_artifact_once(wb, pre):
    ref = _synth(wb, "nutrition", {"seed": 3})
    req = preprocess_pb2.PreprocessLabelRequest(image=_by_id(ref.image_id))
    first = pre.PreprocessLabel(req)
    assert len(first.quad) == 4
    assert first.quad_method in ("contour", "hough")
    assert first.image.WhichOneof("data") == "artifact_id"
    art = wb.GetArtifact(workbench_pb2.GetArtifactRequest(id=first.image.artifact_id))
    assert art.content_type == "image/png"
    # 同一組參數重跑時沿用同一個暫存結果
    assert pre.PreprocessLabel(req).image.artifact_id == first.image.artifact_id
    # 關閉光斑步驟時 glare_ratio 為 -1
    off = preprocess_pb2.PreprocessLabelRequest(
        image=_by_id(ref.image_id),
        config=preprocess_pb2.ConfigOverride(json='{"enable_glare": false}'),
    )
    assert pre.PreprocessLabel(off).glare_ratio == -1


def test_preprocess_food_vlm_bytes_are_exact(wb, pre):
    ref = _synth(wb, "food", {"n_dishes": 2})
    resp = pre.PreprocessFood(preprocess_pb2.PreprocessFoodRequest(image=_by_id(ref.image_id)))
    assert resp.dishes_enabled
    assert len(resp.dishes) == len(resp.crops) >= 1
    whole = wb.GetArtifact(workbench_pb2.GetArtifactRequest(id=resp.whole.image.artifact_id))
    # 前端看到的就是送給 VLM 的 JPEG 原檔
    assert len(whole.encoded) == resp.whole.num_bytes
    assert whole.content_type == "image/jpeg"
    assert len(json.loads(ref.truth_json)["plate_boxes"]) == 2


@pytest.mark.parametrize("mode", ["prod", "dev"])
def test_label_output_image_is_not_attached_for_encoded_input(mode, prod_server, dev_server):
    """營養標示前處理的輸出影像只供工作台檢視：直接附上檔案的請求（Go 冷啟動，正式或開發模式）
    只回寬高、不附影像，避免高解析度照片的 PNG 超過 gRPC 訊息上限。"""
    server = prod_server if mode == "prod" else dev_server
    pre = preprocess_pb2_grpc.PreprocessServiceStub(server.channel)
    img, _ = label_perspective_scene(seed=1)
    req = preprocess_pb2.PreprocessLabelRequest(
        image=preprocess_pb2.ImageInput(encoded=encode_png(img))
    )
    resp = pre.PreprocessLabel(req)
    assert resp.image.WhichOneof("data") is None
    assert resp.image.width > 0 and resp.image.height > 0
    assert len(resp.quad) == 4


def test_stage2_views(wb):
    ean = _synth(wb, "ean13")

    def view(image_id: str, name: str, config: dict | None = None):
        req = workbench_pb2.RenderViewRequest(
            image_id=image_id, view=name, config_json=json.dumps(config) if config else ""
        )
        return wb.RenderView(req)

    first = view(ean.image_id, "ladder_variant", {"index": 0})
    assert json.loads(first.data_json)["rung"] == "raw"
    assert first.image.width == ean.width
    _expect_error(
        lambda: view(ean.image_id, "ladder_variant", {"index": 5, "ladder": {"rungs": ["raw"]}}),
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_PARAMS",
        "index",
    )
    # 多尺度階依倍率各算一次：raw＋multiscale(2 個倍率) 共 3 次，index 2 存在
    multi = {"rungs": ["raw", "multiscale"], "scales": [2.0, 0.5]}
    third = view(ean.image_id, "ladder_variant", {"index": 2, "ladder": multi})
    assert json.loads(third.data_json)["rung"] == "multiscale"
    # 同樣的請求沿用快取，參數資料一併保留
    again = view(ean.image_id, "ladder_variant", {"index": 2, "ladder": multi})
    assert again.image.image_id == third.image.image_id
    assert again.data_json == third.data_json
    with pytest.raises(grpc.RpcError) as exc:
        view(ean.image_id, "ladder_variant", {"index": 3, "ladder": multi})
    assert "共 3 次" in exc.value.details()

    label = _synth(wb, "nutrition")
    assert view(label.image_id, "label_edges").image.image_id
    glare = view(label.image_id, "glare_mask")
    assert json.loads(glare.data_json)["enabled"] is True
    assert glare.image.image_id
    cached = view(label.image_id, "glare_mask")
    assert cached.image.image_id == glare.image.image_id
    assert cached.data_json == glare.data_json  # 命中快取時光斑比例仍在
    off = view(label.image_id, "glare_mask", {"enable_glare": False})
    assert json.loads(off.data_json) == {"enabled": False}
    assert not off.HasField("image")

    food = _synth(wb, "food")
    assert view(food.image_id, "food_mask").image.height > 0


def test_sweep_quality_and_barcode(wb):
    # 自己上傳：測試伺服器的暫存區只有 16 格，共用的 uploaded 可能已被淘汰
    fresh = wb.PutImage(workbench_pb2.PutImageRequest(encoded=encode_png(SMALL))).image

    def run(target: str, params: dict) -> dict:
        req = workbench_pb2.SweepRequest(target=target, params_json=json.dumps(params))
        return json.loads(wb.Sweep(req).json)

    q = run("quality", {"axis": "blur_sigma", "lo": 0, "hi": 6, "n": 4, "image_id": fresh.image_id})
    assert len(q["rows"]) == 4
    assert "TOO_BLURRY" in q["triggers"]
    thumb = q["thumbs"][0]
    art = wb.GetArtifact(workbench_pb2.GetArtifactRequest(id=thumb["image_id"]))
    assert art.content_type == "image/jpeg"
    # 只改品質參數時縮圖不變，沿用暫存區中的同一批（不新增影像）
    again = run(
        "quality",
        {
            "axis": "blur_sigma",
            "lo": 0,
            "hi": 6,
            "n": 4,
            "image_id": fresh.image_id,
            "config": {"blur_min": 50},
        },
    )
    assert [t["image_id"] for t in again["thumbs"]] == [t["image_id"] for t in q["thumbs"]]

    b = run("barcode", {"axis": "rotate_deg", "lo": 0, "hi": 45, "n": 3, "samples": 1})
    assert set(b["overall"]) == {"raw", "ladder"}
    assert set(b["alarms"]) == {"retake", "false_alarm", "missed_alarm", "ok"}
    assert len(b["thumbs"]) == 3
    # 條碼掃描縮圖的來源鍵不是暫存影像 ID，仍要能重用（只改階梯設定時不新增影像）
    b2 = run(
        "barcode",
        {"axis": "rotate_deg", "lo": 0, "hi": 45, "n": 3, "samples": 1, "ladder": {"min_agree": 1}},
    )
    assert [t["image_id"] for t in b2["thumbs"]] == [t["image_id"] for t in b["thumbs"]]

    _expect_error(
        lambda: run("moon", {}), grpc.StatusCode.INVALID_ARGUMENT, "INVALID_PARAMS", "target"
    )
    _expect_error(
        lambda: run("quality", {"image_id": "missing"}),
        grpc.StatusCode.NOT_FOUND,
        "IMAGE_NOT_FOUND",
    )
    lab = run("label", {"axis": "perspective", "lo": 0, "hi": 0.2, "n": 3, "samples": 1})
    assert set(lab["overall"]) == {"correct", "off", "missed"}
    assert lab["tol"] == 0.03
    assert len(lab["thumbs"]) == 3
    _expect_error(
        lambda: run("label", {"n": 3, "samples": 1, "label": {"canny_low": "x"}}),
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_CONFIG",
        "canny_low",
    )
    _expect_error(
        lambda: run("label", {"n": 3, "tol": 1}),
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_PARAMS",
        "tol",
    )
    # 條碼掃描也收 QualityConfig 覆寫（品質門檻對照），不合法時指出欄位
    _expect_error(
        lambda: run("barcode", {"n": 3, "samples": 1, "config": {"blur_min": "high"}}),
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_CONFIG",
        "blur_min",
    )


def test_run_batch_streams_rows(wb, tmp_path):
    for i in range(2):
        (tmp_path / f"p{i}.png").write_bytes(encode_png(label_scene(500, 600, seed=i)))
    events = [
        json.loads(m.json)
        for m in wb.RunBatch(workbench_pb2.RunBatchRequest(folder=str(tmp_path), limit=10))
    ]
    assert [e["type"] for e in events] == ["start", "row", "row", "summary"]
    assert events[-1]["pass_rate"] == 1.0

    # 單一檔案：影像存進暫存區，可以取得
    single = [
        json.loads(m.json)
        for m in wb.RunBatch(workbench_pb2.RunBatchRequest(folder=str(tmp_path / "p0.png")))
    ]
    image_id = single[1]["image_id"]
    assert wb.GetArtifact(workbench_pb2.GetArtifactRequest(id=image_id)).encoded


def test_run_batch_errors(wb, tmp_path):
    locked = tmp_path / "splits" / "test"
    locked.mkdir(parents=True)
    _expect_error(
        lambda: list(wb.RunBatch(workbench_pb2.RunBatchRequest(folder=str(locked)))),
        grpc.StatusCode.PERMISSION_DENIED,
        "SPLIT_LOCKED",
    )
    _expect_error(
        lambda: list(wb.RunBatch(workbench_pb2.RunBatchRequest(folder=str(tmp_path / "nope")))),
        grpc.StatusCode.NOT_FOUND,
        "PATH_NOT_FOUND",
    )


@pytest.mark.slow
def test_e1_stream_and_results(wb, tmp_path, monkeypatch):
    import shutil

    from dietai.devtools import e1

    root = tmp_path / "e1_barcode"
    shutil.copytree(e1.E1_DIR / "configs", root / "configs")
    monkeypatch.setattr(e1, "E1_DIR", root)
    monkeypatch.setattr(e1, "DEFAULT_ROOT", root / "runs")

    req = workbench_pb2.StartE1RunRequest(arms=["a0_raw"], n_codes=1)
    events = [json.loads(m.json) for m in wb.StartE1Run(req)]
    assert events[0]["type"] == "start" and events[-1]["type"] == "done"

    listed = json.loads(wb.ListE1Runs(workbench_pb2.ListE1RunsRequest()).json)
    assert listed["runs"][0]["name"] == events[-1]["name"]
    run = json.loads(wb.GetE1Run(workbench_pb2.GetE1RunRequest(run_dir=events[-1]["name"])).json)
    assert run["arms"] == ["a0_raw"]
    _expect_error(
        lambda: wb.GetE1Run(workbench_pb2.GetE1RunRequest(run_dir="missing")),
        grpc.StatusCode.NOT_FOUND,
        "PATH_NOT_FOUND",
    )


def test_run_batch_cancel_mid_stream(wb, tmp_path, dev_server):
    for i in range(12):
        (tmp_path / f"p{i:02d}.png").write_bytes(encode_png(label_scene(500, 600, seed=i)))
    call = wb.RunBatch(workbench_pb2.RunBatchRequest(folder=str(tmp_path)))
    first = json.loads(next(call).json)
    assert first["type"] == "start"
    call.cancel()  # 使用者按「停止」
    with pytest.raises(grpc.RpcError) as exc:
        list(call)
    assert exc.value.code() == grpc.StatusCode.CANCELLED
    # 伺服器仍正常服務其他請求
    assert wb.GetConfigSchemas(workbench_pb2.GetConfigSchemasRequest()).json


def test_to_rpc_error_only_maps_user_paths_to_not_found():
    """使用者指定的路徑不存在回 PATH_NOT_FOUND；程式內部缺檔仍是 INTERNAL（會記錄 traceback）。"""
    from dietai.devtools.images import PathNotFoundError
    from dietai.server.rpc import to_rpc_error

    assert to_rpc_error(PathNotFoundError("x")).reason == "PATH_NOT_FOUND"
    assert to_rpc_error(FileNotFoundError("configs")).reason == "INTERNAL"
    assert to_rpc_error(NotADirectoryError("configs")).reason == "INTERNAL"


def test_to_rpc_error_maps_invalid_image_to_invalid_argument():
    """影像格式不符屬輸入問題；一般 ValueError 視為程式錯誤，仍是 INTERNAL。"""
    from dietai.devtools.configs import ConfigError
    from dietai.evaluation.manifest import SplitLockedError
    from dietai.preprocess.ops import InvalidImageError
    from dietai.server.rpc import to_rpc_error

    err = to_rpc_error(InvalidImageError("影像必須是 uint8"))
    assert (err.code, err.reason, str(err)) == (
        grpc.StatusCode.INVALID_ARGUMENT,
        "INVALID_PARAMS",
        "影像必須是 uint8",
    )
    assert to_rpc_error(ConfigError("x", "blur_min")).reason == "INVALID_CONFIG"
    assert to_rpc_error(SplitLockedError("x")).reason == "SPLIT_LOCKED"
    assert to_rpc_error(RuntimeError("x")).code == grpc.StatusCode.INTERNAL
    assert to_rpc_error(ValueError("x")).code == grpc.StatusCode.INTERNAL


def test_stream_normal_completion_is_not_logged_as_cancelled(caplog):
    """工作執行緒送出 done 後才關閉產生器；即使此時執行緒仍存活，也不應記成已取消。"""
    import asyncio
    import logging
    from types import SimpleNamespace

    from dietai.server.rpc import stream

    class SlowClose:
        """迭代完後 close() 仍要一段時間：工作執行緒在事件迴圈收到 done 時仍存活。"""

        def __init__(self) -> None:
            self._it = iter(range(3))

        def __iter__(self):
            return self

        def __next__(self) -> int:
            return next(self._it)

        def close(self) -> None:
            time.sleep(0.3)

    class Svc:
        @stream
        def Run(self, request):
            return SlowClose()

    context = SimpleNamespace(invocation_metadata=lambda: ())

    async def collect() -> list[int]:
        return [x async for x in Svc().Run(None, context)]

    with caplog.at_level(logging.INFO, logger="dietai.server"):
        assert asyncio.run(collect()) == [0, 1, 2]
    messages = [r.getMessage() for r in caplog.records]
    assert not any("已取消" in m for m in messages)
    assert any("OK 3 筆" in m for m in messages)


def test_best_flow_upload_truth_and_thumbs(wb, tmp_path, monkeypatch):
    import shutil

    from dietai.devtools import best_flow, e1

    root = tmp_path / "e1_barcode"
    shutil.copytree(e1.E1_DIR / "configs", root / "configs")
    for mod in (e1, best_flow):
        monkeypatch.setattr(mod, "E1_DIR", root)
    monkeypatch.setattr(e1, "DEFAULT_ROOT", root / "runs")

    ref = wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="ean13")).image
    req = workbench_pb2.StartBestFlowRunRequest(image_ids=[ref.image_id, ref.image_id])
    events = [json.loads(m.json) for m in wb.StartBestFlowRun(req)]
    assert events[0] == {"type": "start", "total": 2}
    name = events[-1]["name"]

    listed = json.loads(wb.ListE1Runs(workbench_pb2.ListE1RunsRequest()).json)
    assert [r["name"] for r in listed["best_flow_runs"]] == [name]
    run = json.loads(wb.GetBestFlowRun(workbench_pb2.GetBestFlowRunRequest(run_dir=name)).json)
    assert run["counts"]["auto"] == 2
    assert run["result"]["greedy"]["order"] == ["raw"]
    thumb = run["images"][0]["thumb_id"]
    assert wb.GetArtifact(workbench_pb2.GetArtifactRequest(id=thumb)).encoded

    first = run["images"][0]["id"]
    set_req = workbench_pb2.SetBestFlowTruthRequest(
        run_dir=name, truths_json=json.dumps({first: ""})
    )
    after = json.loads(wb.SetBestFlowTruth(set_req).json)
    assert after["counts"]["negatives"] == 1
    for truths in ({first: 123}, {first: "4710088410109"}, {"nope": None}):
        bad = workbench_pb2.SetBestFlowTruthRequest(run_dir=name, truths_json=json.dumps(truths))
        _expect_error(
            lambda bad=bad: wb.SetBestFlowTruth(bad),
            grpc.StatusCode.INVALID_ARGUMENT,
            "INVALID_PARAMS",
            "truths",
        )
    _expect_error(
        lambda: wb.StartBestFlowRun(
            workbench_pb2.StartBestFlowRunRequest(image_ids=["missing"])
        ).next(),
        grpc.StatusCode.NOT_FOUND,
        "IMAGE_NOT_FOUND",
    )

    presets = json.loads(wb.ListBestFlowPresets(workbench_pb2.ListBestFlowPresetsRequest()).json)[
        "presets"
    ]
    raw_only = next(p for p in presets if p["id"] == "raw_only")
    req = workbench_pb2.StartBestFlowRunRequest(
        image_ids=[ref.image_id], arm_json=json.dumps(raw_only["arm"]), preset_id="raw_only"
    )
    events = [json.loads(m.json) for m in wb.StartBestFlowRun(req)]
    run = json.loads(
        wb.GetBestFlowRun(workbench_pb2.GetBestFlowRunRequest(run_dir=events[-1]["name"])).json
    )
    assert run["meta"]["preset_id"] == "raw_only"
    for arm_json in ("[1]", json.dumps({"ladder": {"rungs": ["nope"]}})):
        bad_req = workbench_pb2.StartBestFlowRunRequest(image_ids=[ref.image_id], arm_json=arm_json)
        _expect_error(
            lambda r=bad_req: wb.StartBestFlowRun(r).next(),
            grpc.StatusCode.INVALID_ARGUMENT,
            "INVALID_PARAMS",
            "arm",
        )


def test_image_naming_preview_apply_undo(wb, tmp_path):
    code = "4710088410108"
    (tmp_path / f"{code}.jpg").write_bytes(b"x")
    (tmp_path / "IMG_1.jpg").write_bytes(b"x")
    opts = workbench_pb2.ImageNamingOptions(folder=str(tmp_path), category="f", batch="a01")

    preview = json.loads(
        wb.PreviewImageNames(workbench_pb2.PreviewImageNamesRequest(options=opts)).json
    )
    assert preview["counts"] == {"rename": 1, "same": 0, "skip": 1}
    dst = {i["src"]: i["dst"] for i in preview["items"]}
    assert dst == {f"{code}.jpg": f"f_a01_001_{code}.jpg", "IMG_1.jpg": ""}
    assert (tmp_path / f"{code}.jpg").is_file()  # 預覽不動檔案

    done = json.loads(wb.ApplyImageNames(workbench_pb2.ApplyImageNamesRequest(options=opts)).json)
    assert done["renamed"] == 1
    assert (tmp_path / f"f_a01_001_{code}.jpg").is_file()

    undo = json.loads(
        wb.UndoImageNames(workbench_pb2.UndoImageNamesRequest(folder=str(tmp_path))).json
    )
    assert undo == {"restored": 1, "problems": []}

    for bad, field in (
        (
            workbench_pb2.ImageNamingOptions(folder=str(tmp_path), category="F", batch="a01"),
            "category",
        ),
        (
            workbench_pb2.ImageNamingOptions(
                folder=str(tmp_path), category="f", batch="a01", order="x"
            ),
            "order",
        ),
        (workbench_pb2.ImageNamingOptions(category="f", batch="a01"), "folder"),
    ):
        _expect_error(
            lambda bad=bad: wb.PreviewImageNames(
                workbench_pb2.PreviewImageNamesRequest(options=bad)
            ),
            grpc.StatusCode.INVALID_ARGUMENT,
            "INVALID_PARAMS",
            field,
        )
    missing = workbench_pb2.ImageNamingOptions(
        folder=str(tmp_path / "nope"), category="f", batch="a01"
    )
    _expect_error(
        lambda: wb.PreviewImageNames(workbench_pb2.PreviewImageNamesRequest(options=missing)),
        grpc.StatusCode.NOT_FOUND,
        "PATH_NOT_FOUND",
    )


def test_list_folders(wb, tmp_path):
    (tmp_path / "food").mkdir()
    (tmp_path / "food" / "a.jpg").write_bytes(b"x")
    out = json.loads(wb.ListFolders(workbench_pb2.ListFoldersRequest(path=str(tmp_path))).json)
    assert [(f["name"], f["images"]) for f in out["folders"]] == [("food", 1)]
    _expect_error(
        lambda: wb.ListFolders(workbench_pb2.ListFoldersRequest(path=str(tmp_path / "nope"))),
        grpc.StatusCode.NOT_FOUND,
        "PATH_NOT_FOUND",
    )
    locked = tmp_path / "splits" / "test"
    locked.mkdir(parents=True)
    _expect_error(
        lambda: wb.ListFolders(workbench_pb2.ListFoldersRequest(path=str(locked))),
        grpc.StatusCode.PERMISSION_DENIED,
        "SPLIT_LOCKED",
    )
