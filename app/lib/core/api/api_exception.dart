/// 對應 `openapi/openapi.yaml` 的錯誤回應結構。
class ApiException implements Exception {
  const ApiException({
    required this.code,
    required this.message,
    this.statusCode,
    this.field,
    this.gtin,
  });

  /// 英文錯誤代碼，例如 `INVALID_BARCODE`、`PRODUCT_NOT_FOUND`、`BARCODE_STORE_CODE`。
  final String code;

  /// 給開發者或日誌看的訊息。
  final String message;

  /// HTTP 狀態碼；網路錯誤或逾時時為 `null`。
  final int? statusCode;

  /// 出錯欄位（如 `gtin`、`left`）。
  final String? field;

  /// 404 `PRODUCT_NOT_FOUND` 時後端回傳的 14 碼正規化 GTIN。
  final String? gtin;

  @override
  String toString() => 'ApiException($statusCode, $code): $message';
}
