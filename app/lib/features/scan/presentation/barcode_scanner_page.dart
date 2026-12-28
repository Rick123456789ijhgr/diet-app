import 'dart:math' as math;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

/// 啟動即時條碼掃描畫面並回傳掃到的條碼字串（取消則回傳 `null`）。
typedef BarcodeScannerLauncher = Future<String?> Function(BuildContext context);

/// 可於測試中 override 的條碼掃描啟動器。
final barcodeScannerLauncherProvider = Provider<BarcodeScannerLauncher>((ref) {
  return (context) => Navigator.of(context).push<String>(
    MaterialPageRoute<String>(builder: (_) => const BarcodeScannerPage()),
  );
});

/// 從多個偵測結果中取出第一個非空白的條碼值。
String? extractFirstBarcodeValue(Iterable<String?> rawValues) {
  for (final raw in rawValues) {
    final trimmed = raw?.trim();
    if (trimmed != null && trimmed.isNotEmpty) {
      return trimmed;
    }
  }
  return null;
}

/// 依 ADR 0004，即時條碼掃描直接使用手機端套件，不經伺服器端逐步升級。
class BarcodeScannerPage extends StatefulWidget {
  const BarcodeScannerPage({super.key});

  @override
  State<BarcodeScannerPage> createState() => _BarcodeScannerPageState();
}

class _BarcodeScannerPageState extends State<BarcodeScannerPage> {
  static const double _scanWindowWidth = 280;
  static const double _scanWindowHeight = 160;

  // 對齊模組一 RETAIL_FORMATS（排除易誤讀的 UPC-E）。
  final MobileScannerController _controller = MobileScannerController(
    detectionSpeed: DetectionSpeed.noDuplicates,
    formats: const [
      BarcodeFormat.ean13,
      BarcodeFormat.ean8,
      BarcodeFormat.upcA,
    ],
  );

  bool _hasReturned = false;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _onDetect(BarcodeCapture capture) {
    if (_hasReturned || !mounted) {
      return;
    }
    final code = extractFirstBarcodeValue(
      capture.barcodes.map((barcode) => barcode.rawValue),
    );
    if (code == null) {
      return;
    }
    _hasReturned = true;
    Navigator.of(context).pop(code);
  }

  Future<void> _runControllerAction(
    Future<void> Function() action,
    String failureMessage,
  ) async {
    try {
      await action();
    } on Exception {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(failureMessage)));
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: Colors.black,
      appBar: AppBar(
        backgroundColor: Colors.black,
        foregroundColor: Colors.white,
        title: const Text('掃描條碼 · Scan Barcode'),
        actions: [
          ValueListenableBuilder<MobileScannerState>(
            valueListenable: _controller,
            builder: (context, state, _) {
              if (state.torchState == TorchState.unavailable) {
                return const SizedBox.shrink();
              }
              final isOn = state.torchState == TorchState.on;
              return IconButton(
                tooltip: isOn ? '關閉閃光燈 · Torch Off' : '開啟閃光燈 · Torch On',
                onPressed: () =>
                    _runControllerAction(_controller.toggleTorch, '無法切換閃光燈'),
                icon: Icon(isOn ? Icons.flash_on : Icons.flash_off),
              );
            },
          ),
          IconButton(
            tooltip: '切換鏡頭 · Switch Camera',
            onPressed: () =>
                _runControllerAction(_controller.switchCamera, '無法切換相機鏡頭'),
            icon: const Icon(Icons.cameraswitch_outlined),
          ),
        ],
      ),
      body: LayoutBuilder(
        builder: (context, constraints) {
          final maxW = math.max(0.0, constraints.maxWidth - 32);
          final maxH = math.max(0.0, constraints.maxHeight - 120);
          final width = _scanWindowWidth.clamp(0.0, maxW);
          final height = _scanWindowHeight.clamp(0.0, maxH);
          final scanWindow = Rect.fromCenter(
            center: Offset(constraints.maxWidth / 2, constraints.maxHeight / 2),
            width: width,
            height: height,
          );

          return Stack(
            fit: StackFit.expand,
            children: [
              MobileScanner(
                controller: _controller,
                scanWindow: scanWindow,
                onDetect: _onDetect,
                errorBuilder: (context, error) => _ScannerErrorView(
                  error: error,
                  onRetry: () =>
                      _runControllerAction(_controller.start, '重新啟動相機失敗'),
                ),
              ),
              IgnorePointer(
                child: CustomPaint(
                  painter: _ScanWindowOverlayPainter(window: scanWindow),
                ),
              ),
              Positioned(
                left: 24,
                right: 24,
                bottom: 48,
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 14,
                        vertical: 8,
                      ),
                      decoration: BoxDecoration(
                        color: Colors.black.withValues(alpha: 0.65),
                        borderRadius: BorderRadius.circular(999),
                      ),
                      child: const Text(
                        '請將條碼對準框內 · Align barcode in frame',
                        textAlign: TextAlign.center,
                        style: TextStyle(color: Colors.white, fontSize: 13),
                      ),
                    ),
                    const SizedBox(height: 8),
                    const Text(
                      '支援 EAN-13 / EAN-8 / UPC-A',
                      style: TextStyle(color: Colors.white70, fontSize: 12),
                    ),
                  ],
                ),
              ),
            ],
          );
        },
      ),
    );
  }
}

class _ScanWindowOverlayPainter extends CustomPainter {
  const _ScanWindowOverlayPainter({required this.window});

  final Rect window;

  @override
  void paint(Canvas canvas, Size size) {
    final background = Path()
      ..addRect(Offset.zero & size)
      ..addRRect(RRect.fromRectAndRadius(window, const Radius.circular(16)))
      ..fillType = PathFillType.evenOdd;

    canvas.drawPath(
      background,
      Paint()..color = Colors.black.withValues(alpha: 0.5),
    );

    canvas.drawRRect(
      RRect.fromRectAndRadius(window, const Radius.circular(16)),
      Paint()
        ..color = Colors.white
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2.5,
    );
  }

  @override
  bool shouldRepaint(covariant _ScanWindowOverlayPainter oldDelegate) {
    return oldDelegate.window != window;
  }
}

class _ScannerErrorView extends StatelessWidget {
  const _ScannerErrorView({required this.error, required this.onRetry});

  final MobileScannerException error;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final (title, description) = switch (error.errorCode) {
      MobileScannerErrorCode.permissionDenied => (
        '未取得相機權限 · Permission Denied',
        '請至系統設定開啟相機權限，或返回上一頁手動輸入條碼。',
      ),
      MobileScannerErrorCode.unsupported => (
        '此裝置不支援相機掃描 · Unsupported',
        '請返回上一頁改用手動輸入條碼查詢。',
      ),
      _ => (
        '無法啟動相機 · Camera Error',
        error.errorDetails?.message ?? '請稍後再試，或返回上一頁手動輸入條碼。',
      ),
    };

    return ColoredBox(
      color: Colors.black,
      child: Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Icon(
                Icons.videocam_off_outlined,
                color: Colors.white70,
                size: 48,
              ),
              const SizedBox(height: 16),
              Text(
                title,
                textAlign: TextAlign.center,
                style: const TextStyle(
                  color: Colors.white,
                  fontSize: 18,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 8),
              Text(
                description,
                textAlign: TextAlign.center,
                style: const TextStyle(color: Colors.white70),
              ),
              const SizedBox(height: 20),
              Wrap(
                spacing: 12,
                children: [
                  OutlinedButton(
                    style: OutlinedButton.styleFrom(
                      foregroundColor: Colors.white,
                      side: const BorderSide(color: Colors.white54),
                    ),
                    onPressed: () => Navigator.of(context).pop(),
                    child: const Text('返回輸入 · Back'),
                  ),
                  FilledButton(
                    onPressed: onRetry,
                    child: const Text('重試 · Retry'),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}
