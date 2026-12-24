"""WorkbenchService.GetCatalogItem 的 gRPC 測試（模組三 Phase 5）。"""

from __future__ import annotations

from collections.abc import Callable
from typing import Any

import grpc
import pytest
from google.rpc import error_details_pb2
from grpc_status import rpc_status

from dietai.adapters.db import InMemoryCatalog
from dietai.server.__main__ import catalog_from_env
from dietai.v1 import workbench_pb2, workbench_pb2_grpc


def _error_info(exc: grpc.RpcError) -> tuple[str, str]:
    status = rpc_status.from_call(exc)  # type: ignore[arg-type]
    assert status is not None
    for detail in status.details:
        info = error_details_pb2.ErrorInfo()
        if detail.Unpack(info):
            return info.reason, info.metadata.get("field", "")
    return "", ""


def test_get_catalog_item_product_and_food(start_server: Callable[..., Any]) -> None:
    sample = InMemoryCatalog.sample()
    server = start_server(dev_tools=True, catalog=sample)
    stub = workbench_pb2_grpc.WorkbenchServiceStub(server.channel)

    # 1. 有每 100 標示、ml、有別名的產品
    resp = stub.GetCatalogItem(
        workbench_pb2.GetCatalogItemRequest(
            kind="product", id="00000000-0000-4000-8000-000000000002"
        )
    )
    assert resp.found is True
    assert resp.item.name == "原味優酪乳"
    assert resp.item.brand == "示範牌"
    assert not resp.item.HasField("category")
    assert not resp.item.HasField("name_en")
    assert not resp.item.HasField("refuse_rate")
    assert not resp.item.HasField("data_category")
    assert resp.item.unit == "ml"
    assert resp.item.serving_size == "200"
    assert resp.item.per_100_source == "label"
    assert resp.item.per_100.energy_kcal == "68"
    assert resp.item.per_100.sugar_g == "7.9"
    assert list(resp.item.aliases) == ["優酪乳"]

    # 2. 無可用標示的產品：八項與 per_100_source 皆不設定
    bare = stub.GetCatalogItem(
        workbench_pb2.GetCatalogItemRequest(
            kind="product", id="00000000-0000-4000-8000-000000000007"
        )
    )
    assert bare.found is True
    assert not bare.item.HasField("per_100_source")
    assert not bare.item.per_100.HasField("energy_kcal")

    # 3. 食藥署食物：缺值欄位不設定（不是 "0"）
    banana = stub.GetCatalogItem(
        workbench_pb2.GetCatalogItemRequest(kind="food", id="00000000-0000-4000-9000-000000000003")
    )
    assert banana.found is True
    assert banana.item.name == "香蕉"
    assert banana.item.name_en == "Banana"
    assert banana.item.category == "水果類"
    assert banana.item.data_category == "sample_basic"
    assert banana.item.refuse_rate == "38"
    assert not banana.item.HasField("brand")
    assert not banana.item.HasField("gtin")
    assert banana.item.per_100.energy_kcal == "85"
    assert not banana.item.per_100.HasField("saturated_fat_g")
    assert not banana.item.per_100.HasField("trans_fat_g")
    assert list(banana.item.aliases) == ["芎蕉"]


def test_get_catalog_item_not_found_and_validation(start_server: Callable[..., Any]) -> None:
    server = start_server(dev_tools=True, catalog=InMemoryCatalog.sample())
    stub = workbench_pb2_grpc.WorkbenchServiceStub(server.channel)

    for kind, item_id in (
        ("product", "00000000-0000-4000-9000-000000000001"),  # 種類對調
        ("food", "not-a-uuid"),
        ("product", "00000000-0000-4000-8000-ffffffffffff"),
    ):
        resp = stub.GetCatalogItem(workbench_pb2.GetCatalogItemRequest(kind=kind, id=item_id))
        assert resp.found is False
        assert not resp.HasField("item")

    with pytest.raises(grpc.RpcError) as exc_info:
        stub.GetCatalogItem(
            workbench_pb2.GetCatalogItemRequest(
                kind="dish", id="00000000-0000-4000-9000-000000000001"
            )
        )
    assert exc_info.value.code() == grpc.StatusCode.INVALID_ARGUMENT
    assert _error_info(exc_info.value) == ("INVALID_PARAMS", "kind")


def test_get_catalog_item_db_unavailable(start_server: Callable[..., Any]) -> None:
    server = start_server(dev_tools=True, catalog=None, catalog_error="尚未設定 DATABASE_URL")
    stub = workbench_pb2_grpc.WorkbenchServiceStub(server.channel)

    with pytest.raises(grpc.RpcError) as exc_info:
        stub.GetCatalogItem(
            workbench_pb2.GetCatalogItemRequest(
                kind="food", id="00000000-0000-4000-9000-000000000001"
            )
        )
    assert exc_info.value.code() == grpc.StatusCode.UNAVAILABLE
    assert _error_info(exc_info.value) == ("DB_UNAVAILABLE", "")


def test_catalog_from_env() -> None:
    cat, err = catalog_from_env({})
    assert cat is None and "DATABASE_URL" in err

    cat2, err2 = catalog_from_env({"DATABASE_URL": "postgresql://ro:pw@localhost/diet"})
    assert cat2 is not None and err2 == ""
