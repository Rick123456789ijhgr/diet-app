import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../data/http_product_repository.dart';
import '../domain/product.dart';

/// 檢查 Go API 健康狀態（`GET /healthz`）。
final healthCheckProvider = FutureProvider<bool>((ref) {
  final repo = ref.watch(productRepositoryProvider);
  return repo.checkHealth();
});

class BarcodeLookupState {
  const BarcodeLookupState({
    this.isLoading = false,
    this.lastQuery,
    this.result,
  });

  final bool isLoading;
  final String? lastQuery;
  final BarcodeLookupResult? result;
}

class BarcodeLookupNotifier extends Notifier<BarcodeLookupState> {
  int _requestId = 0;

  @override
  BarcodeLookupState build() => const BarcodeLookupState();

  /// 送出條碼查詢，更新載入與結果狀態。以遞增序號避免舊回應覆寫較新的查詢或清除狀態。
  Future<void> lookup(String rawCode) async {
    final trimmed = rawCode.trim();
    if (trimmed.isEmpty) {
      _requestId++;
      state = const BarcodeLookupState(
        result: BarcodeFailure(code: 'INVALID_BARCODE', message: '請先輸入條碼數字。'),
      );
      return;
    }

    final reqId = ++_requestId;
    state = BarcodeLookupState(isLoading: true, lastQuery: trimmed);
    final repo = ref.read(productRepositoryProvider);
    try {
      final result = await repo.lookupByBarcode(trimmed);
      if (!ref.mounted || reqId != _requestId) {
        return;
      }
      state = BarcodeLookupState(
        isLoading: false,
        lastQuery: trimmed,
        result: result,
      );
    } on Exception {
      if (!ref.mounted || reqId != _requestId) {
        return;
      }
      state = BarcodeLookupState(
        isLoading: false,
        lastQuery: trimmed,
        result: const BarcodeFailure(
          code: 'UNEXPECTED_ERROR',
          message: '查詢時發生未預期的錯誤，請稍後再試。',
        ),
      );
    }
  }

  /// 清除查詢結果並使進行中的舊請求失效。
  void clear() {
    _requestId++;
    state = const BarcodeLookupState();
  }
}

final barcodeLookupProvider =
    NotifierProvider<BarcodeLookupNotifier, BarcodeLookupState>(
      BarcodeLookupNotifier.new,
    );
