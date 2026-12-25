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
  @override
  BarcodeLookupState build() => const BarcodeLookupState();

  /// 送出條碼查詢，更新載入與結果狀態。
  Future<void> lookup(String rawCode) async {
    final trimmed = rawCode.trim();
    if (trimmed.isEmpty) {
      state = const BarcodeLookupState(
        result: BarcodeFailure(code: 'INVALID_BARCODE', message: '請先輸入條碼數字。'),
      );
      return;
    }

    state = BarcodeLookupState(isLoading: true, lastQuery: trimmed);
    final repo = ref.read(productRepositoryProvider);
    final result = await repo.lookupByBarcode(trimmed);
    state = BarcodeLookupState(
      isLoading: false,
      lastQuery: trimmed,
      result: result,
    );
  }

  /// 清除查詢結果。
  void clear() {
    state = const BarcodeLookupState();
  }
}

final barcodeLookupProvider =
    NotifierProvider<BarcodeLookupNotifier, BarcodeLookupState>(
      BarcodeLookupNotifier.new,
    );
