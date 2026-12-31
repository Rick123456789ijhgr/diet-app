"""RPC 共用處理：在執行緒中執行計算、記錄 request_id 與耗時、把例外轉成 gRPC 狀態。

錯誤以 gRPC 標準的 ``google.rpc.ErrorInfo`` 細節回傳：``reason`` 為英文錯誤代碼
（例如 ``IMAGE_NOT_FOUND``），``metadata["field"]`` 為出錯的欄位名稱。Go 端據此回應前端。
"""

from __future__ import annotations

import asyncio
import contextvars
import functools
import logging
import threading
import time
from collections.abc import AsyncIterator, Awaitable, Callable, Iterator
from concurrent.futures import Executor
from typing import Any, TypeVar

import grpc
from google.protobuf import any_pb2
from google.rpc import error_details_pb2, status_pb2
from grpc_status import rpc_status

from dietai.adapters.llm.litellm_client import VlmError
from dietai.devtools.configs import ConfigError
from dietai.devtools.images import PathNotFoundError
from dietai.devtools.scenes import SceneError
from dietai.devtools.store import ImageNotFoundError
from dietai.evaluation.manifest import SplitLockedError
from dietai.label_parsing.ocr import OcrUnavailableError
from dietai.preprocess.ops import InvalidImageError

logger = logging.getLogger("dietai.server")

# Go 端（aiclient）每次呼叫在 metadata 帶上的請求 ID，用來串起 Go 與 Python 兩邊的日誌
REQUEST_ID_KEY = "x-request-id"
# ErrorInfo.domain：錯誤代碼所屬的命名空間
ERROR_DOMAIN = "dietai"

Req = TypeVar("Req")
Resp = TypeVar("Resp")
S = TypeVar("S")


class RpcError(Exception):
    """由 servicer 明確丟出、要直接回給呼叫端的錯誤。

    ``reason`` 為英文錯誤代碼、``field`` 為出錯的欄位名稱（可省略），由 ``to_status``
    放進 ``ErrorInfo``；``message`` 為給人看的中文說明。
    """

    def __init__(
        self, code: grpc.StatusCode, reason: str, message: str, field: str | None = None
    ) -> None:
        super().__init__(message)
        self.code = code
        self.reason = reason
        self.field = field


def to_rpc_error(exc: Exception) -> RpcError:
    """把已知的領域例外對應成 ``RpcError``；未知例外回傳 ``INTERNAL``。"""
    if isinstance(exc, RpcError):
        return exc
    # 只對應「呼叫端的輸入有問題」的例外；ConfigError、SceneError 帶有 field，
    # 讓前端把錯誤標在對應的參數欄位上。ConfigError、SceneError、SplitLockedError、
    # InvalidImageError 都是 ValueError 的子類別，但各自比對，不會互相遮蔽
    if isinstance(exc, ConfigError):
        return RpcError(grpc.StatusCode.INVALID_ARGUMENT, "INVALID_CONFIG", str(exc), exc.field)
    if isinstance(exc, SceneError):
        return RpcError(grpc.StatusCode.INVALID_ARGUMENT, "INVALID_PARAMS", str(exc), exc.field)
    if isinstance(exc, ImageNotFoundError):
        return RpcError(grpc.StatusCode.NOT_FOUND, "IMAGE_NOT_FOUND", str(exc))
    if isinstance(exc, SplitLockedError):
        return RpcError(grpc.StatusCode.PERMISSION_DENIED, "SPLIT_LOCKED", str(exc))
    if isinstance(exc, PathNotFoundError):
        return RpcError(grpc.StatusCode.NOT_FOUND, "PATH_NOT_FOUND", str(exc))
    # 影像格式不符屬呼叫端的輸入問題；只對應這個專用例外，其他 ValueError 多半是程式錯誤，
    # 仍歸為 INTERNAL 並留下 traceback。沿用前端已有中文說明的 INVALID_PARAMS（沒有 field）
    if isinstance(exc, InvalidImageError):
        return RpcError(grpc.StatusCode.INVALID_ARGUMENT, "INVALID_PARAMS", str(exc))
    # OCR 逾時或工作行程結束：與輸入無關，呼叫端稍後重試即可（Go 端對應 503）
    if isinstance(exc, OcrUnavailableError):
        return RpcError(grpc.StatusCode.UNAVAILABLE, "OCR_UNAVAILABLE", str(exc))
    # VLM 依賴未安裝、呼叫逾時／失敗或回應格式無效：轉譯成結構化錯誤碼而非未分類 INTERNAL
    if isinstance(exc, VlmError):
        if exc.reason == "VLM_DEPENDENCY_MISSING":
            return RpcError(grpc.StatusCode.FAILED_PRECONDITION, exc.reason, str(exc))
        return RpcError(grpc.StatusCode.UNAVAILABLE, exc.reason, str(exc))
    # 未預期的例外：僅帶類別名稱方便除錯，不把底層例外細節（如連線字串或金鑰）外洩至 RPC 訊息；
    # 完整 traceback 由 unary／stream 寫入伺服器端日誌。
    return RpcError(grpc.StatusCode.INTERNAL, "INTERNAL", f"伺服器內部錯誤（{type(exc).__name__}）")


def to_status(err: RpcError) -> grpc.Status:
    """``RpcError`` → ``grpc.Status``：狀態碼、訊息，以及打包成 ``Any`` 的 ``ErrorInfo``。"""
    info = error_details_pb2.ErrorInfo(reason=err.reason, domain=ERROR_DOMAIN)
    if err.field:
        info.metadata["field"] = err.field
    detail = any_pb2.Any()
    detail.Pack(info)
    # grpc.StatusCode 的 value 為 (數值, 名稱)；google.rpc.Status 需要數值
    code: int = err.code.value[0]
    proto = status_pb2.Status(code=code, message=str(err), details=[detail])
    # 把 google.rpc.Status 序列化進 trailing metadata（grpc-status-details-bin），
    # Go 端由 status 的 Details() 取出 ErrorInfo 的 reason 與 metadata["field"]
    return rpc_status.to_status(proto)


def request_id(context: grpc.aio.ServicerContext[Any, Any]) -> str:
    """取出呼叫端 metadata 的 ``x-request-id``；沒帶時回傳 ``"-"``，日誌格式仍一致。"""
    for key, value in context.invocation_metadata() or ():
        if key == REQUEST_ID_KEY:
            # 一般 metadata 值為 str，-bin 結尾的二進位鍵為 bytes；型別上兩者都可能
            return value if isinstance(value, str) else value.decode()
    return "-"


UnaryMethod = Callable[[S, Req, grpc.aio.ServicerContext[Req, Resp]], Awaitable[Resp]]


def unary(fn: Callable[[S, Req], Resp]) -> UnaryMethod[S, Req, Resp]:
    """把同步的處理函式包成 gRPC aio 的 unary 方法。

    計算在執行緒中執行，不卡住事件迴圈；例外依 ``to_rpc_error`` 轉成 gRPC 狀態。
    被包裝的 ``fn`` 只接收 ``(self, request)``、不接觸 ``context``，可當普通函式測試；
    請求 ID、耗時與結果（OK 或錯誤代碼）統一在這裡記錄日誌。
    """
    return _unary(fn, None)


def unary_on(
    executor: Executor,
) -> Callable[[Callable[[S, Req], Resp]], UnaryMethod[S, Req, Resp]]:
    """同 ``unary``，但計算改在 ``executor`` 中執行。

    可能長時間卡住的工作（例如 OCR）放在自己的、有上限的執行緒池：排隊的請求不佔執行緒，
    卡住時也不會用光事件迴圈的預設執行緒池，拖垮前處理等其他 RPC。
    """
    return lambda fn: _unary(fn, executor)


def _unary(fn: Callable[[S, Req], Resp], executor: Executor | None) -> UnaryMethod[S, Req, Resp]:
    @functools.wraps(fn)
    async def wrapper(self: S, request: Req, context: grpc.aio.ServicerContext[Req, Resp]) -> Resp:
        rid = request_id(context)
        start = time.perf_counter()
        try:
            # 未指定 executor 時 to_thread 使用事件迴圈的預設執行緒池。呼叫端取消或逾時時
            # 這裡的 await 被取消：還在排隊的工作不再執行，已開始的計算無法中斷，跑完後丟棄結果
            if executor is None:
                response = await asyncio.to_thread(fn, self, request)
            else:
                ctx = contextvars.copy_context()
                response = await asyncio.get_running_loop().run_in_executor(
                    executor, functools.partial(ctx.run, fn, self, request)
                )
        # 只攔 Exception：asyncio.CancelledError（呼叫端取消）屬 BaseException，照常往外傳
        except Exception as exc:
            err = to_rpc_error(exc)
            elapsed = (time.perf_counter() - start) * 1000
            # 未預期的錯誤記完整 traceback；已知的領域錯誤屬於呼叫端問題，只記錯誤代碼
            if err.code == grpc.StatusCode.INTERNAL:
                logger.exception("%s request_id=%s 失敗 %.1f ms", fn.__name__, rid, elapsed)
            else:
                logger.info("%s request_id=%s %s %.1f ms", fn.__name__, rid, err.reason, elapsed)
            status = to_status(err)
            # abort 以例外結束 RPC，狀態碼、訊息與含 ErrorInfo 的 trailing metadata 一併送出
            await context.abort(status.code, status.details, status.trailing_metadata)
            raise AssertionError("context.abort 不會返回") from exc  # pragma: no cover
        logger.info(
            "%s request_id=%s OK %.1f ms", fn.__name__, rid, (time.perf_counter() - start) * 1000
        )
        return response

    return wrapper


def stream(
    fn: Callable[[S, Req], Iterator[Resp]],
) -> Callable[[S, Req, grpc.aio.ServicerContext[Req, Resp]], AsyncIterator[Resp]]:
    """把同步的產生器包成 gRPC aio 的 server streaming 方法。

    產生器全程在同一個執行緒中迭代，結果經佇列交給事件迴圈；呼叫端取消時設下停止旗標，
    該執行緒做完手上這一步後在同一個執行緒關閉產生器（不會在執行中被另一個執行緒關閉）。
    例外依 ``to_rpc_error`` 轉成 gRPC 狀態。
    """

    @functools.wraps(fn)
    async def wrapper(
        self: S, request: Req, context: grpc.aio.ServicerContext[Req, Resp]
    ) -> AsyncIterator[Resp]:
        rid = request_id(context)
        start = time.perf_counter()
        loop = asyncio.get_running_loop()
        # 佇列元素為 (kind, value)，kind 為 "item"、"done" 或 "error"。佇列不設上限，
        # 工作執行緒不會等呼叫端消化
        items: asyncio.Queue[tuple[str, Any]] = asyncio.Queue()
        stop = threading.Event()

        def put(kind: str, value: Any) -> None:
            """從工作執行緒交給事件迴圈。

            ``asyncio.Queue`` 不是執行緒安全的，必須經 ``call_soon_threadsafe`` 排進事件迴圈。
            """
            try:
                loop.call_soon_threadsafe(items.put_nowait, (kind, value))
            except RuntimeError:  # 伺服器關閉、事件迴圈已結束
                stop.set()

        def work() -> None:
            """在專用執行緒中迭代產生器；每一筆結果、正常結束或例外都送進佇列。"""
            it: Iterator[Resp] | None = None
            try:
                it = fn(self, request)
                for item in it:
                    if stop.is_set():
                        break
                    put("item", item)
                put("done", None)
            except Exception as exc:
                put("error", exc)
            finally:
                if it is not None and hasattr(it, "close"):
                    it.close()  # 與迭代同一個執行緒；產生器的 finally（例如中止 E1）在此執行

        # 不用 to_thread：產生器必須在同一個執行緒中迭代與關閉；
        # daemon 讓行程結束時不會被卡在執行中的產生器
        thread = threading.Thread(target=work, name=f"rpc-{fn.__name__}", daemon=True)
        thread.start()
        count = 0
        # 收到 "done" 或 "error" 時設為 True：工作執行緒送出 done 後才在 finally 關閉產生器，
        # 此時執行緒可能仍存活，不能只憑 is_alive() 判斷是否被取消
        ended = False
        try:
            while True:
                kind, value = await items.get()
                if kind == "item":
                    count += 1
                    yield value
                elif kind == "error":
                    ended = True
                    err = to_rpc_error(value)
                    if err.code == grpc.StatusCode.INTERNAL:
                        logger.error(
                            "%s request_id=%s 失敗",
                            fn.__name__,
                            rid,
                            exc_info=(type(value), value, value.__traceback__),
                        )
                    else:
                        logger.info("%s request_id=%s %s", fn.__name__, rid, err.reason)
                    status = to_status(err)
                    await context.abort(status.code, status.details, status.trailing_metadata)
                # "done"：產生器正常結束
                else:
                    ended = True
                    break
        # 正常結束、abort 或呼叫端取消（await 處拋出 CancelledError）都會到這裡，通知工作執行緒停止
        finally:
            stop.set()
            if not ended:
                logger.info("%s request_id=%s 已取消（%d 筆）", fn.__name__, rid, count)
        logger.info(
            "%s request_id=%s OK %d 筆 %.1f ms",
            fn.__name__,
            rid,
            count,
            (time.perf_counter() - start) * 1000,
        )

    return wrapper
