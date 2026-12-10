"""模擬退化後合成影像的真值：會移動像素的退化拿掉與位置有關的鍵（review B6、第二輪 AI-8）。

獨立成一個模組（各自的開發伺服器）：這裡合成的影像較大，放在 test_server.py 會把
該模組共用的暫存影像擠出 LRU。
"""

from __future__ import annotations

import json

import pytest

from dietai.v1 import workbench_pb2, workbench_pb2_grpc


@pytest.fixture(scope="module")
def wb(dev_server):
    return workbench_pb2_grpc.WorkbenchServiceStub(dev_server.channel)


def _degrade(wb, image_id: str, d: dict) -> workbench_pb2.ImageRef:
    req = workbench_pb2.DegradeRequest(image_id=image_id, degradation_json=json.dumps(d))
    return wb.Degrade(req).image


@pytest.mark.parametrize("override", [{"rotate_deg": 10}, {"curvature": 0.3}, {"scale": 0.5}])
def test_degrade_geometry_drops_positional_truth(wb, override):
    # 旋轉、曲面、縮小都會移動像素（review B6；曲面是第二輪審查 AI-8 補上的）
    label = wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="nutrition")).image
    truth = json.loads(_degrade(wb, label.image_id, override).truth_json)
    assert "quad" not in truth
    assert truth["facts"] == json.loads(label.truth_json)["facts"]
    food = wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="food")).image
    assert {"plates", "plate_boxes"} <= json.loads(food.truth_json).keys()
    food_truth = json.loads(_degrade(wb, food.image_id, override).truth_json or "{}")
    assert not {"plates", "plate_boxes"} & food_truth.keys()


def test_degrade_without_geometry_keeps_positional_truth(wb):
    label = wb.Synthesize(workbench_pb2.SynthesizeRequest(scene="nutrition")).image
    truth = json.loads(_degrade(wb, label.image_id, {"blur_sigma": 1.5}).truth_json)
    assert truth == json.loads(label.truth_json)
