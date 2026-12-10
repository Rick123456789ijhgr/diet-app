"""dietai.devtools 的單元測試：設定覆寫驗證、表單結構、暫存區、合成場景、診斷檢視。"""

import json

import cv2
import numpy as np
import pytest

from dietai.devtools.configs import ConfigError, config_from_override
from dietai.devtools.degradations import Degradation
from dietai.devtools.scenes import SceneError, synthesize
from dietai.devtools.schema import SCHEMA_CLASSES, config_schemas
from dietai.devtools.store import ImageNotFoundError, ImageStore
from dietai.devtools.views import gray_histogram_counts
from dietai.preprocess import FoodConfig, LabelConfig, LadderConfig, QualityConfig


@pytest.mark.parametrize("override", [None, "", "{}", {}])
def test_override_empty_means_defaults(override):
    assert config_from_override(QualityConfig, override) == QualityConfig()


def test_override_converts_int_to_float_field():
    cfg = config_from_override(QualityConfig, '{"blur_min": 150}')
    assert cfg.blur_min == 150.0
    assert isinstance(cfg.blur_min, float)


@pytest.mark.parametrize(
    ("override", "field"),
    [
        ('{"nope": 1}', "nope"),
        ('{"blur_min": "x"}', "blur_min"),
        ('{"min_short_side": true}', "min_short_side"),  # bool 不當成 int
        ('{"min_short_side": 1.5}', "min_short_side"),
        ('{"dark_level": 250}', "dark_level"),  # __post_init__：dark_level <= bright_level
        ("[1, 2]", None),
        ("{bad json", None),
    ],
)
def test_override_errors_name_the_field(override, field):
    with pytest.raises(ConfigError) as info:
        config_from_override(QualityConfig, override)
    assert info.value.field == field


@pytest.mark.parametrize(
    ("cls", "override", "field"),
    [
        # JSON 讀得進 NaN／Infinity；單邊比較（x <= 0）擋不住，須由 check_finite 擋下
        (QualityConfig, '{"blur_min": NaN}', "blur_min"),
        (LabelConfig, '{"clahe_clip": Infinity}', "clahe_clip"),
        (LadderConfig, '{"sharpen_sigma": NaN}', "sharpen_sigma"),
        (LadderConfig, '{"scales": [2, NaN]}', "scales"),
        (FoodConfig, '{"bg_distance": NaN}', "bg_distance"),
        (FoodConfig, '{"bg_distance": Infinity}', "bg_distance"),
        (FoodConfig, '{"plate_max_residual": NaN}', "plate_max_residual"),
        # 核大小上限：過大會讓 OpenCV 記憶體不足，應在設定階段就指出欄位
        (FoodConfig, '{"morph_px": 1000000}', "morph_px"),
        (FoodConfig, '{"bg_blur_ksize": 33}', "bg_blur_ksize"),
        (FoodConfig, '{"plate_blur_ksize": 99}', "plate_blur_ksize"),
        (FoodConfig, '{"plate_dilate_ksize": 17}', "plate_dilate_ksize"),
        # 下限與表單一致
        (FoodConfig, '{"plate_canny_low": 0, "plate_canny_high": 0}', "plate_canny_high"),
        (FoodConfig, '{"detect_short_side": 64}', "detect_short_side"),
        (FoodConfig, '{"vlm_max_side": 32}', "vlm_max_side"),
    ],
)
def test_override_rejects_non_finite_and_out_of_range(cls, override, field):
    with pytest.raises(ConfigError) as info:
        config_from_override(cls, override)
    assert info.value.field == field


def test_degradation_moves_pixels_covers_every_geometry_field():
    from dietai.devtools.degradations import Degradation

    assert not Degradation().moves_pixels()
    assert not Degradation(blur_sigma=2, gain=1.5, seed=3).moves_pixels()
    for d in (Degradation(rotate_deg=5), Degradation(curvature=0.3), Degradation(scale=0.5)):
        assert d.moves_pixels()


def _float_fields():
    from dataclasses import fields
    from typing import get_type_hints

    from dietai.devtools.configs import CONFIG_CLASSES

    for cls in CONFIG_CLASSES:
        hints = get_type_hints(cls)
        for f in fields(cls):
            if hints[f.name] is float:
                yield pytest.param(cls, f.name, id=f"{cls.__name__}.{f.name}")


@pytest.mark.parametrize(("cls", "name"), list(_float_fields()))
@pytest.mark.parametrize("bad", [float("nan"), float("inf"), float("-inf")])
def test_every_config_float_field_rejects_non_finite(cls, name, bad):
    # 工作台的每個設定類別都要在 __post_init__ 呼叫 check_finite；新增類別時自動涵蓋
    with pytest.raises(ConfigError) as info:
        config_from_override(cls, {name: bad})
    assert info.value.field == name


def test_food_config_accepts_form_bounds():
    FoodConfig(morph_px=50, bg_blur_ksize=31, plate_blur_ksize=31, plate_dilate_ksize=15)
    FoodConfig(detect_short_side=128, vlm_max_side=64, plate_canny_low=0, plate_canny_high=1)


def test_field_in_matches_whole_identifiers():
    from dietai.devtools.configs import _field_in

    # a 是 a_max 的前綴：訊息只提到 a_max 時不可歸給 a（不論覆寫字典的順序）
    assert _field_in("a_max 必須大於 0", {"a": 1, "a_max": 2}) == "a_max"
    assert _field_in("a_max 必須大於 0", {"a_max": 2, "a": 1}) == "a_max"
    # 欄位名緊接中文也找得到；多個欄位時取訊息中最早出現者
    assert _field_in("須滿足 blur_min必須 ≤ x，dark_level", {"dark_level": 1, "blur_min": 2}) == (
        "blur_min"
    )
    assert _field_in("沒有提到", {"a": 1}) is None


def test_override_accepts_sequence_fields():
    cfg = config_from_override(LadderConfig, {"rungs": ["raw", "gray"], "scales": [2]})
    assert [r.value for r in cfg.rungs] == ["raw", "gray"]
    assert cfg.scales == (2.0,)


def test_schema_covers_every_param_field_and_is_json():
    schemas = config_schemas()
    json.dumps(schemas)  # 可直接序列化
    by_name = {c["name"]: c for c in schemas["classes"]}
    assert set(by_name) == {cls.__name__ for cls in SCHEMA_CLASSES}
    # 營養標示讀取的參數（巢狀的 preprocess 不產生表單，只出現在 defaults）
    read = by_name["LabelReadConfig"]
    assert {f["name"] for f in read["fields"]} >= {"line_overlap", "atwater_rel_tol"}
    assert "enable_rectify" in read["defaults"]["preprocess"]
    quality = {f["name"]: f for f in by_name["QualityConfig"]["fields"]}
    assert quality["blur_min"] == {
        "name": "blur_min",
        "type": "float",
        "default": 100.0,
        "label": "模糊下限",
        "label_en": "Blur min",
        "help": "拉普拉斯變異數低於此值視為過於模糊。",
        "calibrate": True,
        "group": "blur",
        "min": 0.0,
        "max": 2000.0,
        "step": 5.0,
    }
    # 序列欄位不產生表單，但預設值仍提供
    ladder = by_name["LadderConfig"]
    assert "rungs" not in {f["name"] for f in ladder["fields"]}
    assert ladder["defaults"]["rungs"][0] == "raw"
    assert "TOO_BLURRY" in schemas["enums"]["PreprocessWarning"]
    assert {f["name"] for f in by_name["Degradation"]["fields"]} >= {"blur_sigma", "seed"}


@pytest.mark.parametrize(
    "kwargs",
    [
        {"scale": 0},
        {"blur_sigma": -1},
        {"motion_len": -1},
        {"curvature": 1.0},
        {"contrast": 1.5},
        {"salt_pepper": 2.0},
        {"jpeg_quality": 101},
    ],
)
def test_degradation_rejects_invalid_values(kwargs):
    with pytest.raises(ValueError):
        Degradation(**kwargs)


@pytest.mark.parametrize(
    ("kwargs", "changes_shape"),
    [
        ({"curvature": 0.5}, True),
        ({"motion_len": 9.0, "motion_angle": 30.0}, False),
        ({"contrast": 0.3}, False),
        ({"salt_pepper": 0.05}, False),
        ({"jpeg_quality": 30}, False),
    ],
)
def test_degradation_new_fields_apply(kwargs, changes_shape):
    from dietai.devtools.degradations import apply
    from dietai.synthetic import label_scene

    img = label_scene(seed=1)
    d = Degradation(**kwargs)
    assert d.active_count() == 1 and not d.is_identity()
    out = apply(img, d)
    assert (out.shape != img.shape) == changes_shape
    assert changes_shape or not np.array_equal(out, img)
    np.testing.assert_array_equal(apply(img, d), out)  # 相同參數相同結果


def test_degradation_motion_angle_alone_is_identity():
    assert Degradation(motion_angle=45.0).is_identity()


def _img(h=10, w=10):
    return np.zeros((h, w, 3), dtype=np.uint8)


def test_store_put_get_and_unknown_id():
    store = ImageStore()
    item = store.put(_img(), "測試")
    assert store.get(item.image_id) is item
    with pytest.raises(ImageNotFoundError):
        store.get("missing")


def test_store_evicts_least_recently_used_by_count():
    store = ImageStore(max_items=2)
    a = store.put(_img(), "a")
    b = store.put(_img(), "b")
    store.get(a.image_id)  # a 變成最近使用
    store.put(_img(), "c")
    assert len(store) == 2
    store.get(a.image_id)
    with pytest.raises(ImageNotFoundError):
        store.get(b.image_id)


def test_store_evicts_by_bytes_but_keeps_newest():
    store = ImageStore(max_bytes=500)
    store.put(_img(), "300 bytes")
    big = store.put(_img(20, 20), "1200 bytes")
    assert len(store) == 1
    assert store.get(big.image_id) is big


def test_store_derived_cache_follows_source_eviction():
    store = ImageStore(max_items=3)
    src = store.put(_img(), "src")
    d = store.put_derived(src.image_id, "k", _img(), "derived")
    assert store.derived(src.image_id, "k") is d
    assert store.derived(src.image_id, "other") is None
    for _ in range(3):
        store.put(_img(), "filler")
    assert store.derived(src.image_id, "k") is None


def test_store_detached_derived_survives_eviction_pass():
    # 來源鍵不是暫存影像 ID（如條碼掃描縮圖）：之後再存入其他影像、觸發淘汰檢查，對應仍在
    store = ImageStore(max_items=3)
    d = store.put_derived("barcode-sweep:1:3:0", "k", _img(), "thumb", detached=True)
    store.put(_img(), "other")
    assert store.derived("barcode-sweep:1:3:0", "k") is d
    # 衍生影像本身被淘汰後，對應一併清掉
    for _ in range(3):
        store.put(_img(), "filler")
    assert store.derived("barcode-sweep:1:3:0", "k") is None
    assert not store._detached


def test_decode_image_rejects_too_many_pixels(monkeypatch):
    from dietai.devtools import images

    data = images.encode_png(np.zeros((20, 30, 3), dtype=np.uint8))
    assert images.decode_image(data).shape == (20, 30, 3)
    monkeypatch.setattr(images, "MAX_DECODE_PIXELS", 599)
    with pytest.raises(ValueError, match="像素過多"):
        images.decode_image(data)


def test_header_size_reads_png_and_jpeg_without_decoding():
    from dietai.devtools import images

    img = np.zeros((20, 30, 3), dtype=np.uint8)
    assert images.header_size(images.encode_png(img)) == (30, 20)
    assert images.header_size(images.encode_jpeg(img)) == (30, 20)
    assert images.header_size(cv2.imencode(".bmp", img)[1].tobytes()) is None
    assert images.header_size(b"") is None
    assert images.header_size(b"\xff\xd8\xff") is None


def _png_header(width: int, height: int) -> bytes:
    """只有標頭（IHDR）的 PNG：宣稱的尺寸任意，沒有像素資料。"""
    ihdr = width.to_bytes(4, "big") + height.to_bytes(4, "big") + b"\x08\x02\x00\x00\x00"
    return b"\x89PNG\r\n\x1a\n" + (13).to_bytes(4, "big") + b"IHDR" + ihdr + b"\x00" * 4


def _jpeg_header(width: int, height: int) -> bytes:
    """SOI、一段 APP0、SOF0：宣稱的尺寸任意，沒有像素資料。"""
    app0 = b"\xff\xe0" + (16).to_bytes(2, "big") + b"JFIF\x00" + b"\x00" * 9
    sof = b"\xff\xc0" + (17).to_bytes(2, "big") + b"\x08"
    sof += height.to_bytes(2, "big") + width.to_bytes(2, "big") + b"\x03" + b"\x00" * 9
    return b"\xff\xd8" + app0 + sof


@pytest.mark.parametrize("make", [_png_header, _jpeg_header])
def test_decode_image_rejects_huge_header_before_decoding(make, monkeypatch):
    from dietai.devtools import images

    data = make(20000, 20000)
    assert images.header_size(data) == (20000, 20000)

    def no_decode(*_args):
        raise AssertionError("宣稱的像素數超過上限時不應解碼")

    monkeypatch.setattr(images.cv2, "imdecode", no_decode)
    with pytest.raises(ValueError, match="像素過多（20000×20000"):
        images.decode_image(data)


@pytest.mark.parametrize("data", [b"", b"not an image", b"\x89PNG\r\n\x1a\n"])
def test_decode_image_bad_bytes_raise_value_error(data):
    from dietai.devtools import images

    # 空的位元組等讓 OpenCV 丟 cv2.error 的輸入也是 ValueError（gRPC 回 IMAGE_DECODE_FAILED）
    with pytest.raises(ValueError):
        images.decode_image(data)


def _run(code: str, **env_patch: str) -> str:
    import os
    import subprocess
    import sys

    env = {k: v for k, v in os.environ.items() if k != "OPENCV_IO_MAX_IMAGE_PIXELS"}
    env.update(env_patch)
    return subprocess.run(
        [sys.executable, "-c", code], env=env, capture_output=True, text=True, check=True
    ).stdout.strip()


def test_server_package_sets_opencv_pixel_limit_before_cv2():
    from dietai import server
    from dietai.devtools import images

    assert server.OPENCV_MAX_IMAGE_PIXELS == images.MAX_DECODE_PIXELS
    # 載入 dietai.server 就設定環境變數，而且這時還沒載入 cv2（OpenCV 只在 import 時讀取）
    out = _run(
        "import sys, os, dietai.server\n"
        "print(os.environ['OPENCV_IO_MAX_IMAGE_PIXELS'], 'cv2' in sys.modules)"
    )
    assert out == f"{images.MAX_DECODE_PIXELS} False"


def test_opencv_pixel_limit_rejects_formats_without_header_check():
    # 以較小的上限驗證機制：BMP 沒有標頭檢查，由 OpenCV 擋下，cv2.error 轉成 ValueError
    out = _run(
        "import dietai.server, cv2, numpy as np\n"
        "from dietai.devtools.images import decode_image\n"
        "bmp = cv2.imencode('.bmp', np.zeros((101, 100, 3), np.uint8))[1].tobytes()\n"
        "try:\n"
        "    decode_image(bmp)\n"
        "    print('decoded')\n"
        "except ValueError:\n"
        "    print('rejected')\n",
        OPENCV_IO_MAX_IMAGE_PIXELS="10000",
    )
    assert out == "rejected"


def test_store_encodes_jpeg_once():
    store = ImageStore()
    item = store.put(_img(), "x")
    data, content_type = store.encoded(item.image_id)
    assert content_type == "image/jpeg"
    assert data[:2] == b"\xff\xd8"
    assert store.encoded(item.image_id)[0] is data


@pytest.mark.parametrize("scene", ["label", "ean13", "invoice", "nutrition", "food"])
def test_synthesize_every_scene(scene):
    result = synthesize(scene, {})
    assert result.image.dtype == np.uint8
    assert result.description


def test_synthesize_truth():
    assert len(synthesize("nutrition", {"seed": 1}).truth["quad"]) == 4
    # 營養標示也附欄位真值（與 E2 合成資料集相同），供工作台「營養標示讀取」評分
    nutrition = synthesize("nutrition", {}).truth
    assert nutrition["facts"]["protein"] == ["2.1 g", "7.0 g"]
    assert nutrition["columns"] == ["per_serving", "per_100g"]
    assert synthesize("ean13", {}).truth["format"] == "EAN13"
    assert synthesize("label", {"height": 64, "width": 96}).image.shape == (64, 96, 3)


@pytest.mark.parametrize(
    ("scene", "params", "field"),
    [
        ("nope", {}, "scene"),
        ("label", {"nope": 1}, "nope"),
        ("invoice", {"left": "中文", "encoding": "ascii"}, "encoding"),
    ],
)
def test_synthesize_errors(scene, params, field):
    with pytest.raises(SceneError) as info:
        synthesize(scene, params)
    assert info.value.field == field


def test_histogram_counts_every_pixel():
    img = np.zeros((4, 5, 3), dtype=np.uint8)
    img[0, 0] = 255
    counts = gray_histogram_counts(img)
    assert len(counts) == 256
    assert counts[0] == 19 and counts[255] == 1


def test_store_encodes_lazily_and_counts_encoded_bytes():
    store = ImageStore()
    calls = []

    def encode():
        calls.append(1)
        return b"x" * 1000, "image/png"

    item = store.put(_img(), "x", encode=encode, meta={"k": 1})
    assert calls == []  # 存入時不編碼
    before = store.total_bytes
    assert store.encoded(item.image_id) == (b"x" * 1000, "image/png")
    assert store.encoded(item.image_id)[1] == "image/png"
    assert calls == [1]  # 只編一次
    assert store.total_bytes == before + 1000  # 編碼後的檔案計入記憶體上限
    assert item.meta == {"k": 1}


def test_glare_overlay_matches_label_pipeline():
    from dataclasses import replace

    from dietai.devtools.views import glare_overlay, mask_overlay
    from dietai.preprocess import LabelConfig, preprocess_label
    from dietai.synthetic import add_glare, label_perspective_scene

    img, _ = label_perspective_scene(seed=2)
    img = add_glare(img, 0.15, seed=1)
    cfg = LabelConfig()
    full = preprocess_label(img, cfg)
    assert full.glare is not None
    before = preprocess_label(img, replace(cfg, enable_glare=False, enable_contrast=False)).image
    overlay, ratio = glare_overlay(img, cfg)
    assert ratio == pytest.approx(full.glare.ratio)
    np.testing.assert_array_equal(overlay, mask_overlay(before, full.glare.mask))
    assert glare_overlay(img, replace(cfg, enable_glare=False)) is None


# ---- 開發用設定的工程防護上限（第二輪審查 AI-7） ----


@pytest.mark.parametrize("value", [63, 2161, 2_000_000])
def test_quality_config_blur_short_side_range(value):
    with pytest.raises(ValueError, match="blur_short_side"):
        QualityConfig(blur_short_side=value)


def test_quality_config_blur_short_side_bounds_accepted():
    assert QualityConfig(blur_short_side=64).blur_short_side == 64
    assert QualityConfig(blur_short_side=2160).blur_short_side == 2160


@pytest.mark.parametrize(
    "kwargs",
    [
        {"rotate_deg": float("nan")},
        {"blur_sigma": float("nan")},
        {"gain": float("inf")},
        {"blur_sigma": 1000.0},
        {"motion_len": 10_000.0},
        {"gain": 50.0},
        {"rotate_deg": 120.0},
    ],
)
def test_degradation_rejects_non_finite_and_out_of_range(kwargs):
    from dietai.devtools.degradations import Degradation

    with pytest.raises(ValueError, match=next(iter(kwargs))):
        Degradation(**kwargs)


def test_degradation_form_range_matches_validation():
    # 表單範圍的兩端都必須能建立；種子不受表單上限限制（批次會用到更大的種子）
    from dietai.devtools.degradations import Degradation
    from dietai.preprocess.config import param_info

    for name, info in param_info(Degradation).items():
        if name == "scale":
            continue  # scale 的下限 0 不含（0 倍沒有意義），另有檢查
        for bound in (info.min, info.max):
            if bound is not None:
                kind = type(getattr(Degradation(), name))
                Degradation(**{name: kind(bound)})
    assert Degradation(seed=1_000_000).seed == 1_000_000
