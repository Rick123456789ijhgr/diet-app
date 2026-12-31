import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/foundation.dart' show kDebugMode;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/api/api_exception.dart';
import '../../../core/auth/auth_state.dart';
import '../../diary/data/http_diary_repository.dart';
import '../../diary/domain/diary_entry.dart';
import '../data/http_catalog_repository.dart';
import '../data/http_food_recognition_repository.dart';
import '../domain/catalog_item.dart';
import '../domain/food_recognition.dart';

/// 預設照片選取器：允許輸入本機 JPEG/PNG 檔案路徑，並在除錯模式下提供極小合法 JPEG 測試樣本。
/// 測試可透過 `ProviderScope.overrides` 直接注入假照片位元組。
final foodPhotoPickerProvider = Provider<FoodPhotoPicker>(
  (_) => _defaultFoodPhotoPicker,
);

/// 輪詢間隔設定，方便單元／Widget 測試縮短等待時間。
final jobPollIntervalProvider = Provider<Duration>(
  (_) => const Duration(seconds: 2),
);

// 1x1 合法 JPEG 測試樣本（除錯模式模擬器無實體相機相簿時可用）。
final Uint8List _debugSampleJpeg = Uint8List.fromList(const <int>[
  0xFF,
  0xD8,
  0xFF,
  0xE0,
  0x00,
  0x10,
  0x4A,
  0x46,
  0x49,
  0x46,
  0x00,
  0x01,
  0x01,
  0x00,
  0x00,
  0x01,
  0x00,
  0x01,
  0x00,
  0x00,
  0xFF,
  0xDB,
  0x00,
  0x43,
  0x00,
  0x08,
  0x06,
  0x06,
  0x07,
  0x06,
  0x05,
  0x08,
  0x07,
  0x07,
  0x07,
  0x09,
  0x09,
  0x08,
  0x0A,
  0x0C,
  0x14,
  0x0D,
  0x0C,
  0x0B,
  0x0B,
  0x0C,
  0x19,
  0x12,
  0x13,
  0x0F,
  0x14,
  0x1D,
  0x1A,
  0x1F,
  0x1E,
  0x1D,
  0x1A,
  0x1C,
  0x1C,
  0x20,
  0x24,
  0x2E,
  0x27,
  0x20,
  0x22,
  0x2C,
  0x23,
  0x1C,
  0x1C,
  0x28,
  0x37,
  0x29,
  0x2C,
  0x30,
  0x31,
  0x34,
  0x34,
  0x34,
  0x1F,
  0x27,
  0x39,
  0x3D,
  0x38,
  0x32,
  0x3C,
  0x2E,
  0x33,
  0x34,
  0x32,
  0xFF,
  0xC0,
  0x00,
  0x0B,
  0x08,
  0x00,
  0x01,
  0x00,
  0x01,
  0x01,
  0x01,
  0x11,
  0x00,
  0xFF,
  0xC4,
  0x00,
  0x14,
  0x00,
  0x01,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x09,
  0xFF,
  0xC4,
  0x00,
  0x14,
  0x10,
  0x01,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0x00,
  0xFF,
  0xDA,
  0x00,
  0x08,
  0x01,
  0x01,
  0x00,
  0x00,
  0x3F,
  0x00,
  0xD2,
  0xCF,
  0x20,
  0xFF,
  0xD9,
]);

const int _maxFoodPhotoBytes = 12 * 1024 * 1024;

bool _isSupportedImageBytes(Uint8List bytes) {
  if (bytes.length >= 3 &&
      bytes[0] == 0xFF &&
      bytes[1] == 0xD8 &&
      bytes[2] == 0xFF) {
    return true;
  }
  const pngHeader = <int>[0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A];
  if (bytes.length >= pngHeader.length) {
    for (var i = 0; i < pngHeader.length; i++) {
      if (bytes[i] != pngHeader[i]) return false;
    }
    return true;
  }
  return false;
}

Future<PickedFoodPhoto?> _defaultFoodPhotoPicker(BuildContext context) {
  return showDialog<PickedFoodPhoto>(
    context: context,
    builder: (_) => const _FoodPhotoPickerDialog(),
  );
}

/// 獨立 StatefulWidget 對話框，確保 `TextEditingController` 於退場動畫結束後由 `State.dispose()` 釋放。
class _FoodPhotoPickerDialog extends StatefulWidget {
  const _FoodPhotoPickerDialog();

  @override
  State<_FoodPhotoPickerDialog> createState() => _FoodPhotoPickerDialogState();
}

class _FoodPhotoPickerDialogState extends State<_FoodPhotoPickerDialog> {
  final _pathController = TextEditingController();
  String? _error;

  @override
  void dispose() {
    _pathController.dispose();
    super.dispose();
  }

  Future<void> _loadLocalFile() async {
    final rawPath = _pathController.text.trim();
    if (rawPath.isEmpty) {
      setState(() => _error = '請輸入檔案路徑');
      return;
    }
    try {
      final file = File(rawPath);
      if (!await file.exists()) {
        if (mounted) setState(() => _error = '找不到指定檔案');
        return;
      }
      final length = await file.length();
      if (length <= 0 || length > _maxFoodPhotoBytes) {
        if (mounted) setState(() => _error = '影像大小須介於 1 B 至 12 MB 之間');
        return;
      }
      final bytes = await file.readAsBytes();
      if (!_isSupportedImageBytes(bytes)) {
        if (mounted) setState(() => _error = '僅支援 JPEG 或 PNG 影像格式');
        return;
      }
      if (!mounted) return;
      Navigator.of(context).pop(
        PickedFoodPhoto(
          bytes: bytes,
          label: file.uri.pathSegments.isNotEmpty
              ? file.uri.pathSegments.last
              : rawPath,
        ),
      );
    } on Exception {
      if (mounted) setState(() => _error = '無法讀取檔案內容');
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('選擇食物照片 · Pick Food Photo'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (kDebugMode) ...[
            TextField(
              controller: _pathController,
              decoration: InputDecoration(
                labelText: '本機影像路徑（JPEG / PNG，除錯用）',
                hintText: '/sdcard/DCIM/meal.jpg',
                errorText: _error,
              ),
            ),
            const SizedBox(height: 12),
            OutlinedButton.icon(
              onPressed: () {
                Navigator.of(context).pop(
                  PickedFoodPhoto(
                    bytes: _debugSampleJpeg,
                    label: '除錯測試照片 (sample.jpg)',
                  ),
                );
              },
              icon: const Icon(Icons.science_outlined),
              label: const Text('使用除錯範例照片 · Use Debug Sample'),
            ),
          ] else
            const Text('正式版已停用手動本機路徑輸入，請透過系統相機或相簿選取食物照片。'),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('取消 · Cancel'),
        ),
        if (kDebugMode)
          FilledButton(
            onPressed: _loadLocalFile,
            child: const Text('讀取 · Load'),
          ),
      ],
    );
  }
}

class _EditableCandidate {
  _EditableCandidate({
    required this.nameController,
    required this.gramsController,
    this.itemKind,
    this.itemId,
    this.originalMatchedName,
    this.predictedGrams,
    this.sourceItem,
  });

  final TextEditingController nameController;
  final TextEditingController gramsController;
  String? itemKind;
  String? itemId;
  String? originalMatchedName;
  final String? predictedGrams;
  final RecognizedFoodItem? sourceItem;

  /// 是否仍維持與原本資料庫品項的綁定：若使用者把品名改成別的食物，自動解除舊綁定以免誤算營養素。
  bool get hasOriginalBinding => itemKind != null && itemId != null;

  bool get isDatabaseBindingActive {
    if (!hasOriginalBinding) return false;
    final orig = originalMatchedName?.trim();
    if (orig == null || orig.isEmpty) return true;
    return nameController.text.trim() == orig;
  }

  void bindCatalogItem(CatalogSearchItem item) {
    itemKind = item.kind;
    itemId = item.id;
    originalMatchedName = item.name;
    nameController.text = item.name;
  }

  void dispose() {
    nameController.dispose();
    gramsController.dispose();
  }
}

/// 模組四：食物照片辨識 → 任務輪詢 → 份量確認修正 → 寫入飲食紀錄（營養素由 Go 計算）。
class FoodRecognitionPage extends ConsumerStatefulWidget {
  const FoodRecognitionPage({super.key});

  @override
  ConsumerState<FoodRecognitionPage> createState() =>
      _FoodRecognitionPageState();
}

class _FoodRecognitionPageState extends ConsumerState<FoodRecognitionPage>
    with WidgetsBindingObserver {
  static final RegExp _positiveDecimalPattern = RegExp(r'^[0-9]+(\.[0-9]+)?$');
  static const int _maxPollAttempts = 60;

  final _hintController = TextEditingController();
  final _noteController = TextEditingController();
  final List<_EditableCandidate> _candidates = [];

  PickedFoodPhoto? _photo;
  RecognitionJob? _job;
  DiaryEntry? _savedEntry;
  MealType _mealType = MealType.lunch;
  bool _isSubmitting = false;
  bool _isPolling = false;
  bool _isSaving = false;
  String? _errorMessage;
  int _pollEpoch = 0;
  StreamSubscription<RecognitionJob>? _sseSubscription;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      _refreshInFlightJobOnResume();
    }
  }

  void _cancelSse() {
    final sub = _sseSubscription;
    _sseSubscription = null;
    if (sub != null) {
      unawaited(sub.cancel());
    }
  }

  /// 回到前景時以 `GET /jobs/{id}` 補齊未完成任務狀態（`app/CLAUDE.md` 規則）。
  void _refreshInFlightJobOnResume() {
    final activeJob = _job;
    if (!mounted ||
        activeJob == null ||
        activeJob.status.isTerminal ||
        _isSubmitting) {
      return;
    }
    _cancelSse();
    final epoch = ++_pollEpoch;
    unawaited(_pollJobUntilDone(activeJob.id, epoch));
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _pollEpoch++;
    _cancelSse();
    _hintController.dispose();
    _noteController.dispose();
    for (final c in _candidates) {
      c.dispose();
    }
    super.dispose();
  }

  void _clearCandidates() {
    for (final c in _candidates) {
      c.dispose();
    }
    _candidates.clear();
  }

  Future<void> _pickPhoto() async {
    final picker = ref.read(foodPhotoPickerProvider);
    final picked = await picker(context);
    if (!mounted || picked == null) {
      return;
    }
    setState(() {
      _photo = picked;
      _errorMessage = null;
      _savedEntry = null;
    });
  }

  Future<void> _submitRecognition() async {
    final photo = _photo;
    if (photo == null) {
      setState(() => _errorMessage = '請先選擇或拍攝食物照片。');
      return;
    }
    FocusScope.of(context).unfocus();
    _cancelSse();
    final epoch = ++_pollEpoch;
    setState(() {
      _isSubmitting = true;
      _isPolling = false;
      _errorMessage = null;
      _savedEntry = null;
      _job = null;
      _clearCandidates();
    });

    try {
      final repo = ref.read(foodRecognitionRepositoryProvider);
      final submitted = await repo.submitFoodPhoto(
        imageBytes: photo.bytes,
        hint: _hintController.text.trim(),
      );
      if (!mounted || epoch != _pollEpoch) return;
      setState(() {
        _isSubmitting = false;
        _job = submitted;
      });
      if (submitted.status.isTerminal) {
        _applyJobResult(submitted);
      } else {
        await _watchOrPollJob(submitted.id, epoch);
      }
    } on ApiException catch (e) {
      if (!mounted || epoch != _pollEpoch) return;
      if (e.statusCode == 401) {
        ref.read(authStateProvider.notifier).clearExpiredSession(e.message);
      }
      setState(() {
        _isSubmitting = false;
        _errorMessage = e.message;
      });
    } on Exception {
      if (!mounted || epoch != _pollEpoch) return;
      setState(() {
        _isSubmitting = false;
        _errorMessage = '送出食物辨識失敗，請稍後再試。';
      });
    }
  }

  /// 優先以 SSE（`GET /jobs/{id}/events`）接收即時進度；斷線、逾時或未達終態時自動退回 `GET /jobs/{id}` 輪詢。
  Future<void> _watchOrPollJob(String jobId, int epoch) async {
    _cancelSse();
    setState(() => _isPolling = true);
    final repo = ref.read(foodRecognitionRepositoryProvider);
    final done = Completer<void>();
    var reachedTerminal = false;
    var unauthorized = false;

    final sub = repo
        .watchJobEvents(jobId)
        .listen(
          (current) {
            if (!mounted || epoch != _pollEpoch) {
              _cancelSse();
              if (!done.isCompleted) done.complete();
              return;
            }
            setState(() => _job = current);
            if (current.status.isTerminal) {
              reachedTerminal = true;
              _cancelSse();
              setState(() => _isPolling = false);
              _applyJobResult(current);
              if (!done.isCompleted) done.complete();
            }
          },
          onError: (Object error, StackTrace _) {
            _cancelSse();
            if (mounted &&
                epoch == _pollEpoch &&
                error is ApiException &&
                error.statusCode == 401) {
              unauthorized = true;
              ref
                  .read(authStateProvider.notifier)
                  .clearExpiredSession(error.message);
              setState(() {
                _isPolling = false;
                _errorMessage = error.message;
              });
            }
            // 其他 SSE 連線錯誤或逾時退回輪詢補齊結果（app/CLAUDE.md）。
            if (!done.isCompleted) done.complete();
          },
          onDone: () {
            _sseSubscription = null;
            if (!done.isCompleted) done.complete();
          },
          cancelOnError: true,
        );
    _sseSubscription = sub;
    await done.future;

    if (!mounted || epoch != _pollEpoch || reachedTerminal || unauthorized) {
      return;
    }
    await _pollJobUntilDone(jobId, epoch);
  }

  Future<void> _pollJobUntilDone(String jobId, int epoch) async {
    setState(() => _isPolling = true);
    final repo = ref.read(foodRecognitionRepositoryProvider);
    final interval = ref.read(jobPollIntervalProvider);
    var consecutiveNetworkErrors = 0;

    for (var attempt = 0; attempt < _maxPollAttempts; attempt++) {
      if (attempt > 0) {
        await Future<void>.delayed(interval);
      }
      if (!mounted || epoch != _pollEpoch) return;
      try {
        final current = await repo.getJob(jobId);
        if (!mounted || epoch != _pollEpoch) return;
        consecutiveNetworkErrors = 0;
        setState(() => _job = current);
        if (current.status.isTerminal) {
          setState(() => _isPolling = false);
          _applyJobResult(current);
          return;
        }
      } on ApiException catch (e) {
        if (!mounted || epoch != _pollEpoch) return;
        if (e.statusCode == 401) {
          ref.read(authStateProvider.notifier).clearExpiredSession(e.message);
          setState(() {
            _isPolling = false;
            _errorMessage = e.message;
          });
          return;
        }
        final isTransient =
            e.code == 'NETWORK_ERROR' || e.code == 'NETWORK_TIMEOUT';
        if (isTransient && consecutiveNetworkErrors < 2) {
          consecutiveNetworkErrors++;
          continue;
        }
        setState(() {
          _isPolling = false;
          _errorMessage = e.message;
        });
        return;
      } on Exception {
        if (!mounted || epoch != _pollEpoch) return;
        if (consecutiveNetworkErrors < 2) {
          consecutiveNetworkErrors++;
          continue;
        }
        setState(() {
          _isPolling = false;
          _errorMessage = '查詢辨識任務失敗，可按「重新查詢」繼續取得結果。';
        });
        return;
      }
    }
    if (!mounted || epoch != _pollEpoch) return;
    setState(() {
      _isPolling = false;
      _errorMessage = '辨識仍在處理中，請稍後點擊「重新查詢」更新狀態。';
    });
  }

  Future<void> _refreshCurrentJob() async {
    final job = _job;
    if (job == null) return;
    final epoch = ++_pollEpoch;
    setState(() => _errorMessage = null);
    await _watchOrPollJob(job.id, epoch);
  }

  Future<void> _openCatalogSearchDialog(int index) async {
    if (index < 0 || index >= _candidates.length) return;
    final initialQuery = _candidates[index].nameController.text.trim();
    final selected = await showDialog<CatalogSearchItem>(
      context: context,
      builder: (_) => _CatalogSearchDialog(initialQuery: initialQuery),
    );
    if (!mounted || selected == null || index >= _candidates.length) return;
    setState(() {
      _candidates[index].bindCatalogItem(selected);
    });
  }

  void _applyJobResult(RecognitionJob job) {
    if (job.status == RecognitionJobStatus.failed) {
      setState(() => _errorMessage = job.error ?? '辨識任務失敗，請重新拍攝再試。');
      return;
    }
    final items = job.result?.items ?? const [];
    setState(() {
      _clearCandidates();
      for (final item in items) {
        _candidates.add(
          _EditableCandidate(
            nameController: TextEditingController(text: item.preferredName),
            gramsController: TextEditingController(text: item.preferredGrams),
            itemKind: item.matchedKind,
            itemId: item.matchedId,
            originalMatchedName: item.matchedId != null
                ? item.preferredName
                : null,
            predictedGrams: item.rawEstimatedGrams,
            sourceItem: item,
          ),
        );
      }
    });
  }

  void _addManualCandidate() {
    setState(() {
      _candidates.add(
        _EditableCandidate(
          nameController: TextEditingController(),
          gramsController: TextEditingController(text: '100'),
        ),
      );
    });
  }

  void _removeCandidate(int index) {
    setState(() {
      final removed = _candidates.removeAt(index);
      removed.dispose();
    });
  }

  Future<void> _confirmAndSave() async {
    if (_candidates.isEmpty) {
      setState(() => _errorMessage = '請至少保留或新增一筆食物項目再送出。');
      return;
    }

    final inputs = <CreateDiaryItemInput>[];
    for (var i = 0; i < _candidates.length; i++) {
      final c = _candidates[i];
      final name = c.nameController.text.trim();
      final grams = c.gramsController.text.trim();
      if (name.isEmpty) {
        setState(() => _errorMessage = '第 ${i + 1} 項食物品名不可為空。');
        return;
      }
      final parsed = double.tryParse(grams);
      if (!_positiveDecimalPattern.hasMatch(grams) ||
          parsed == null ||
          parsed <= 0) {
        setState(() => _errorMessage = '第 ${i + 1} 項「$name」的確認克數須為大於 0 的數字。');
        return;
      }
      final keepBinding = c.isDatabaseBindingActive;
      inputs.add(
        CreateDiaryItemInput(
          itemKind: keepBinding ? c.itemKind : null,
          itemId: keepBinding ? c.itemId : null,
          displayName: name,
          predictedGrams: keepBinding ? c.predictedGrams : null,
          confirmedGrams: grams,
        ),
      );
    }

    FocusScope.of(context).unfocus();
    setState(() {
      _isSaving = true;
      _errorMessage = null;
    });

    try {
      final entry = await ref
          .read(diaryRepositoryProvider)
          .createEntry(
            CreateDiaryEntryInput(
              mealType: _mealType,
              note: _noteController.text.trim(),
              jobId: _job?.id,
              rawRecognitionJson: _job?.result?.rawJson,
              items: inputs,
            ),
          );
      if (!mounted) return;
      ref.invalidate(diaryEntriesProvider);
      setState(() {
        _isSaving = false;
        _savedEntry = entry;
      });
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('已寫入飲食紀錄，營養素已由伺服器計算完成')));
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.statusCode == 401) {
        ref.read(authStateProvider.notifier).clearExpiredSession(e.message);
      }
      setState(() {
        _isSaving = false;
        _errorMessage = e.message;
      });
    } on Exception {
      if (!mounted) return;
      setState(() {
        _isSaving = false;
        _errorMessage = '儲存飲食紀錄失敗，請稍後再試。';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final auth = ref.watch(authStateProvider);
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Scaffold(
      appBar: AppBar(title: const Text('食物辨識 · Food Recognition')),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
        children: [
          if (!auth.isAuthenticated)
            Card(
              key: const Key('recognition_auth_required_card'),
              color: colors.secondaryContainer,
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '請先登入帳號 · Sign In Required',
                      style: theme.textTheme.titleMedium?.copyWith(
                        color: colors.onSecondaryContainer,
                      ),
                    ),
                    const SizedBox(height: 6),
                    Text(
                      '食物辨識與飲食紀錄需驗證身分，請先至「我的 · Profile」分頁登入。',
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: colors.onSecondaryContainer,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          if (!auth.isAuthenticated) const SizedBox(height: 12),
          Card(
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Text(
                    '1. 上傳食物照片 · Upload Food Photo',
                    style: theme.textTheme.titleMedium,
                  ),
                  const SizedBox(height: 6),
                  Text(
                    '系統會依資料庫候選與份量校正產生建議，最終營養素由 Go 依資料庫計算。',
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: colors.onSurfaceVariant,
                    ),
                  ),
                  const SizedBox(height: 12),
                  OutlinedButton.icon(
                    key: const Key('pick_food_photo_button'),
                    onPressed: (_isSubmitting || _isPolling)
                        ? null
                        : _pickPhoto,
                    icon: const Icon(Icons.add_a_photo_outlined),
                    label: Text(
                      _photo == null
                          ? '選擇食物照片 · Select Photo'
                          : '已選擇：${_photo!.label}',
                    ),
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    key: const Key('recognition_hint_input'),
                    controller: _hintController,
                    enabled: !_isSubmitting && !_isPolling,
                    decoration: const InputDecoration(
                      labelText: '補充線索（選填）· Hint',
                      hintText: '例如：便當、糙米飯、雞胸肉',
                    ),
                  ),
                  const SizedBox(height: 12),
                  FilledButton.icon(
                    key: const Key('submit_recognition_button'),
                    onPressed:
                        (!auth.isAuthenticated ||
                            _photo == null ||
                            _isSubmitting ||
                            _isPolling)
                        ? null
                        : _submitRecognition,
                    icon: const Icon(Icons.auto_awesome_outlined),
                    label: Text(
                      _isSubmitting ? '送出中...' : '開始辨識 · Recognize Food',
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (_errorMessage != null) ...[
            const SizedBox(height: 12),
            Card(
              key: const Key('recognition_error_card'),
              color: colors.errorContainer,
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: Text(
                  _errorMessage!,
                  style: TextStyle(color: colors.onErrorContainer),
                ),
              ),
            ),
          ],
          if (_job != null) ...[
            const SizedBox(height: 12),
            _JobStatusCard(
              job: _job!,
              isPolling: _isPolling,
              onRefresh: _refreshCurrentJob,
            ),
          ],
          if (_job?.status == RecognitionJobStatus.succeeded) ...[
            const SizedBox(height: 16),
            _ConfirmationSection(
              mealType: _mealType,
              onMealTypeChanged: (v) => setState(() => _mealType = v),
              candidates: _candidates,
              noteController: _noteController,
              isSaving: _isSaving,
              onAddManual: _addManualCandidate,
              onRemove: _removeCandidate,
              onMatchCatalog: _openCatalogSearchDialog,
              onCandidateChanged: () => setState(() {}),
              onConfirm: _confirmAndSave,
            ),
          ],
          if (_savedEntry != null) ...[
            const SizedBox(height: 16),
            _SavedEntrySummaryCard(entry: _savedEntry!),
          ],
        ],
      ),
    );
  }
}

class _JobStatusCard extends StatelessWidget {
  const _JobStatusCard({
    required this.job,
    required this.isPolling,
    required this.onRefresh,
  });

  final RecognitionJob job;
  final bool isPolling;
  final VoidCallback onRefresh;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final warnings = job.result?.warnings ?? const [];

    return Card(
      key: const Key('recognition_job_card'),
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                if (isPolling)
                  const Padding(
                    padding: EdgeInsets.only(right: 10),
                    child: SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                  ),
                Expanded(
                  child: Text(
                    '任務狀態 · ${job.status.displayLabel}',
                    style: theme.textTheme.titleSmall,
                  ),
                ),
                if (!job.status.isTerminal && !isPolling)
                  TextButton.icon(
                    key: const Key('refresh_job_button'),
                    onPressed: onRefresh,
                    icon: const Icon(Icons.refresh, size: 18),
                    label: const Text('重新查詢 · Refresh'),
                  ),
              ],
            ),
            if (job.result != null) ...[
              const SizedBox(height: 4),
              Text(
                '模型：${job.result!.model} · 取樣 ${job.result!.sampleCount} 次',
                style: theme.textTheme.bodySmall?.copyWith(
                  color: colors.onSurfaceVariant,
                ),
              ),
            ],
            if (warnings.isNotEmpty) ...[
              const SizedBox(height: 8),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: [
                  for (final w in warnings)
                    Chip(
                      label: Text(
                        recognitionWarningLabel(w),
                        style: theme.textTheme.labelSmall,
                      ),
                      visualDensity: VisualDensity.compact,
                    ),
                ],
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _ConfirmationSection extends StatelessWidget {
  const _ConfirmationSection({
    required this.mealType,
    required this.onMealTypeChanged,
    required this.candidates,
    required this.noteController,
    required this.isSaving,
    required this.onAddManual,
    required this.onRemove,
    required this.onMatchCatalog,
    required this.onCandidateChanged,
    required this.onConfirm,
  });

  final MealType mealType;
  final ValueChanged<MealType> onMealTypeChanged;
  final List<_EditableCandidate> candidates;
  final TextEditingController noteController;
  final bool isSaving;
  final VoidCallback onAddManual;
  final ValueChanged<int> onRemove;
  final ValueChanged<int> onMatchCatalog;
  final VoidCallback onCandidateChanged;
  final VoidCallback onConfirm;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Card(
      key: const Key('recognition_confirm_section'),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    '2. 確認品項與份量 · Confirm & Adjust',
                    style: theme.textTheme.titleMedium,
                  ),
                ),
                TextButton.icon(
                  key: const Key('add_manual_item_button'),
                  onPressed: isSaving ? null : onAddManual,
                  icon: const Icon(Icons.add, size: 18),
                  label: const Text('新增品項'),
                ),
              ],
            ),
            const SizedBox(height: 8),
            DropdownButtonFormField<MealType>(
              key: const Key('meal_type_dropdown'),
              initialValue: mealType,
              decoration: const InputDecoration(labelText: '餐別 · Meal Type'),
              items: [
                for (final mt in MealType.values)
                  DropdownMenuItem(value: mt, child: Text(mt.displayLabel)),
              ],
              onChanged: isSaving
                  ? null
                  : (v) {
                      if (v != null) onMealTypeChanged(v);
                    },
            ),
            const SizedBox(height: 12),
            if (candidates.isEmpty)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 12),
                child: Text(
                  '未偵測到候選食物，可點擊上方「新增品項」手動記錄。',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: colors.onSurfaceVariant,
                  ),
                ),
              ),
            for (var i = 0; i < candidates.length; i++) ...[
              if (i > 0) const SizedBox(height: 12),
              _CandidateEditorTile(
                index: i,
                candidate: candidates[i],
                enabled: !isSaving,
                onChanged: onCandidateChanged,
                onMatchCatalog: () => onMatchCatalog(i),
                onRemove: () => onRemove(i),
              ),
            ],
            const SizedBox(height: 12),
            TextField(
              key: const Key('diary_note_input'),
              controller: noteController,
              enabled: !isSaving,
              decoration: const InputDecoration(
                labelText: '備註（選填）· Note',
                hintText: '例如：少油、飯減半',
              ),
            ),
            const SizedBox(height: 16),
            FilledButton.icon(
              key: const Key('confirm_save_diary_button'),
              onPressed: isSaving ? null : onConfirm,
              icon: const Icon(Icons.check_circle_outline),
              label: Text(isSaving ? '計算並儲存中...' : '確認並寫入紀錄 · Confirm & Save'),
            ),
          ],
        ),
      ),
    );
  }
}

class _CandidateEditorTile extends StatelessWidget {
  const _CandidateEditorTile({
    required this.index,
    required this.candidate,
    required this.enabled,
    required this.onChanged,
    required this.onMatchCatalog,
    required this.onRemove,
  });

  final int index;
  final _EditableCandidate candidate;
  final bool enabled;
  final VoidCallback onChanged;
  final VoidCallback onMatchCatalog;
  final VoidCallback onRemove;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final src = candidate.sourceItem;
    final bindingActive = candidate.isDatabaseBindingActive;
    final bindingDetached = candidate.hasOriginalBinding && !bindingActive;

    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        border: Border.all(
          color: bindingDetached ? colors.tertiary : colors.outlineVariant,
        ),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  bindingActive
                      ? '已對齊資料庫 (${candidate.itemKind})'
                      : bindingDetached
                      ? '品名已變更，將改存為自訂品項（不沿用舊營養資料）'
                      : '未對齊／手動品項',
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: bindingActive
                        ? colors.primary
                        : bindingDetached
                        ? colors.tertiary
                        : colors.onSurfaceVariant,
                  ),
                ),
              ),
              if (bindingDetached && candidate.originalMatchedName != null)
                TextButton(
                  key: Key('restore_binding_$index'),
                  onPressed: enabled
                      ? () {
                          candidate.nameController.text =
                              candidate.originalMatchedName!;
                          onChanged();
                        }
                      : null,
                  child: const Text('還原對齊'),
                ),
              IconButton(
                tooltip: '移除品項 · Remove',
                onPressed: enabled ? onRemove : null,
                icon: const Icon(Icons.delete_outline, size: 20),
                visualDensity: VisualDensity.compact,
              ),
            ],
          ),
          if (src != null) ...[
            if (src.rawEstimatedGrams != null ||
                (src.calibration?.isApplied ?? false))
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Text(
                  [
                    if (src.rawEstimatedGrams != null)
                      'AI 估計 ${src.rawEstimatedGrams} g',
                    if (src.calibration?.isApplied ?? false)
                      '統計校正 ×${src.calibration!.factor} (${src.calibration!.level})',
                    if (src.nutrients?.energyKcal != null)
                      '預覽 ${src.nutrients!.energyKcal} kcal',
                  ].join(' · '),
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: colors.onSurfaceVariant,
                  ),
                ),
              ),
            if (src.warnings.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  children: [
                    for (final w in src.warnings)
                      Chip(
                        label: Text(
                          recognitionWarningLabel(w),
                          style: theme.textTheme.labelSmall,
                        ),
                        visualDensity: VisualDensity.compact,
                      ),
                  ],
                ),
              ),
          ],
          TextField(
            key: Key('candidate_name_$index'),
            controller: candidate.nameController,
            enabled: enabled,
            onChanged: (_) => onChanged(),
            decoration: const InputDecoration(labelText: '食物品名 · Food Name'),
          ),
          const SizedBox(height: 8),
          TextField(
            key: Key('candidate_grams_$index'),
            controller: candidate.gramsController,
            enabled: enabled,
            keyboardType: const TextInputType.numberWithOptions(decimal: true),
            decoration: const InputDecoration(
              labelText: '確認克數 (g) · Confirmed Grams',
            ),
          ),
          const SizedBox(height: 8),
          Align(
            alignment: Alignment.centerLeft,
            child: OutlinedButton.icon(
              key: Key('match_catalog_$index'),
              onPressed: enabled ? onMatchCatalog : null,
              icon: const Icon(Icons.search, size: 18),
              label: const Text('搜尋對齊資料庫 · Match DB'),
            ),
          ),
        ],
      ),
    );
  }
}

class _CatalogSearchDialog extends ConsumerStatefulWidget {
  const _CatalogSearchDialog({required this.initialQuery});

  final String initialQuery;

  @override
  ConsumerState<_CatalogSearchDialog> createState() =>
      _CatalogSearchDialogState();
}

class _CatalogSearchDialogState extends ConsumerState<_CatalogSearchDialog> {
  late final TextEditingController _queryController;
  List<CatalogSearchItem> _results = const [];
  bool _isLoading = true;
  String? _error;
  int _searchRequestId = 0;

  @override
  void initState() {
    super.initState();
    _queryController = TextEditingController(text: widget.initialQuery);
    unawaited(Future<void>.microtask(_search));
  }

  @override
  void dispose() {
    _searchRequestId++;
    _queryController.dispose();
    super.dispose();
  }

  Future<void> _search() async {
    final reqId = ++_searchRequestId;
    if (mounted) {
      setState(() {
        _isLoading = true;
        _error = null;
      });
    }
    try {
      final items = await ref
          .read(catalogRepositoryProvider)
          .search(query: _queryController.text.trim());
      if (!mounted || reqId != _searchRequestId) return;
      setState(() {
        _results = items;
        _isLoading = false;
      });
    } on ApiException catch (e) {
      if (!mounted || reqId != _searchRequestId) return;
      setState(() {
        _isLoading = false;
        _error = e.message;
      });
    } on Exception {
      if (!mounted || reqId != _searchRequestId) return;
      setState(() {
        _isLoading = false;
        _error = '搜尋食物清單失敗，請稍後再試。';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('搜尋食物資料庫 · Search Catalog'),
      content: SizedBox(
        width: 360,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: TextField(
                    key: const Key('catalog_search_input'),
                    controller: _queryController,
                    textInputAction: TextInputAction.search,
                    onSubmitted: (_) => _search(),
                    decoration: const InputDecoration(
                      labelText: '品名／別名／品牌 · Keyword',
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                IconButton(
                  key: const Key('catalog_search_submit'),
                  tooltip: '搜尋 · Search',
                  onPressed: _isLoading ? null : _search,
                  icon: const Icon(Icons.search),
                ),
              ],
            ),
            const SizedBox(height: 12),
            if (_isLoading)
              const Padding(
                padding: EdgeInsets.all(16),
                child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
              )
            else if (_error != null)
              Text(
                _error!,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              )
            else if (_results.isEmpty)
              const Padding(
                padding: EdgeInsets.all(12),
                child: Text('查無相符品項，可調整關鍵字重試。'),
              )
            else
              ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 260),
                child: ListView.separated(
                  shrinkWrap: true,
                  itemCount: _results.length,
                  separatorBuilder: (_, _) => const Divider(height: 1),
                  itemBuilder: (_, idx) {
                    final item = _results[idx];
                    final subtitleParts = <String>[
                      item.kind == 'product' ? '包裝產品' : '食藥署食物',
                      if (item.brand != null) item.brand!,
                      if (item.category != null) item.category!,
                      if (item.energyKcal != null)
                        '每 100${item.unit} ${item.energyKcal} kcal',
                    ];
                    return ListTile(
                      key: Key('catalog_result_$idx'),
                      dense: true,
                      title: Text(item.name),
                      subtitle: Text(subtitleParts.join(' · ')),
                      onTap: () => Navigator.of(context).pop(item),
                    );
                  },
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('關閉 · Close'),
        ),
      ],
    );
  }
}

class _SavedEntrySummaryCard extends StatelessWidget {
  const _SavedEntrySummaryCard({required this.entry});

  final DiaryEntry entry;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;

    return Card(
      key: const Key('saved_diary_summary_card'),
      color: colors.primaryContainer,
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '已儲存飲食紀錄 · Saved (${entry.mealType.displayLabel})',
              style: theme.textTheme.titleMedium?.copyWith(
                color: colors.onPrimaryContainer,
              ),
            ),
            const SizedBox(height: 8),
            for (final item in entry.items)
              Padding(
                padding: const EdgeInsets.only(bottom: 4),
                child: Text(
                  '• ${item.displayName}（${item.confirmedGrams} g）'
                  '${item.energyKcal != null ? '：${item.energyKcal} kcal' : '（未連結營養資料）'}'
                  '${item.proteinG != null ? ' · 蛋白質 ${item.proteinG} g' : ''}',
                  style: theme.textTheme.bodyMedium?.copyWith(
                    color: colors.onPrimaryContainer,
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}
