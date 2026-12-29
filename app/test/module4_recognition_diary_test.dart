import 'dart:convert';
import 'dart:typed_data';

import 'package:diet_app/app.dart';
import 'package:diet_app/core/api/api_client.dart';
import 'package:diet_app/core/auth/auth_state.dart';
import 'package:diet_app/features/diary/data/http_diary_repository.dart';
import 'package:diet_app/features/diary/domain/diary_entry.dart';
import 'package:diet_app/features/scan/data/http_food_recognition_repository.dart';
import 'package:diet_app/features/scan/data/http_product_repository.dart';
import 'package:diet_app/features/scan/domain/food_recognition.dart';
import 'package:diet_app/features/scan/domain/product.dart';
import 'package:diet_app/features/scan/presentation/food_recognition_page.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:material_ui/material_ui.dart';

class _FakeProductRepository implements ProductRepository {
  _FakeProductRepository({this.foundProduct});

  final Product? foundProduct;

  @override
  Future<bool> checkHealth() async => true;

  @override
  Future<BarcodeLookupResult> lookupByBarcode(String code) async {
    if (foundProduct != null) {
      return BarcodeFound(foundProduct!);
    }
    return const BarcodeFailure(code: 'NOT_USED', message: 'unused');
  }
}

class _FakeAuthRepository implements AuthRepository {
  @override
  Future<AuthSession> login({
    required String username,
    required String password,
  }) async {
    return AuthSession(
      token: 'tok-test-alice',
      user: AuthUser(
        id: '11111111-1111-4111-8111-111111111111',
        username: username,
        displayName: 'Alice',
      ),
    );
  }

  @override
  Future<AuthUser> me() async => const AuthUser(
    id: '11111111-1111-4111-8111-111111111111',
    username: 'alice',
    displayName: 'Alice',
  );

  @override
  Future<void> logout() async {}
}

class _FakeFoodRecognitionRepository implements FoodRecognitionRepository {
  int pollCalls = 0;

  @override
  Future<RecognitionJob> submitFoodPhoto({
    required Uint8List imageBytes,
    String? hint,
  }) async {
    return RecognitionJob(
      id: '33333333-3333-4333-8333-333333333333',
      kind: 'food_recognition',
      status: RecognitionJobStatus.queued,
      createdAt: DateTime(2026, 12, 29, 12, 0),
      updatedAt: DateTime(2026, 12, 29, 12, 0),
    );
  }

  @override
  Future<RecognitionJob> getJob(String jobId) async {
    pollCalls++;
    if (pollCalls == 1) {
      return RecognitionJob(
        id: jobId,
        kind: 'food_recognition',
        status: RecognitionJobStatus.running,
        createdAt: DateTime(2026, 12, 29, 12, 0),
        updatedAt: DateTime(2026, 12, 29, 12, 0, 1),
      );
    }
    return RecognitionJob(
      id: jobId,
      kind: 'food_recognition',
      status: RecognitionJobStatus.succeeded,
      createdAt: DateTime(2026, 12, 29, 12, 0),
      updatedAt: DateTime(2026, 12, 29, 12, 0, 3),
      result: const RecognitionOutput(
        model: 'fake/vlm-v1',
        promptVersion: 'food-rag-v1',
        sampleCount: 3,
        warnings: ['MISSING_NUTRIENTS'],
        rawJson: {'model': 'fake/vlm-v1'},
        items: [
          RecognizedFoodItem(
            detectedName: '糙米飯',
            matchedKind: 'food',
            matchedId: '00000000-0000-4000-9000-000000000001',
            matchedName: '糙米飯',
            rawEstimatedGrams: '180',
            calibratedGrams: '200',
            calibration: CalibrationInfo(
              factor: '1.1111',
              level: 'item',
              sampleCount: 4,
            ),
            nutrients: RecognitionNutrients(
              energyKcal: '352.00',
              proteinG: '7.60',
              missingFields: ['trans_fat_g'],
            ),
            agreementRatio: 1.0,
            combinedConfidence: 0.92,
            warnings: ['MISSING_NUTRIENTS'],
          ),
        ],
      ),
    );
  }
}

class _InMemoryDiaryRepository implements DiaryRepository {
  final List<DiaryEntry> entries = [];
  CreateDiaryEntryInput? lastInput;
  DateTime? lastFrom;
  DateTime? lastTo;

  @override
  Future<List<DiaryEntry>> listEntries({
    DateTime? from,
    DateTime? to,
    int limit = 50,
  }) async {
    lastFrom = from;
    lastTo = to;
    return List<DiaryEntry>.unmodifiable(entries);
  }

  @override
  Future<DiaryEntry> createEntry(CreateDiaryEntryInput input) async {
    lastInput = input;
    final created = DiaryEntry(
      id: '44444444-4444-4444-8444-444444444444',
      eatenAt: DateTime(2026, 12, 29, 12, 10),
      mealType: input.mealType,
      note: input.note,
      jobId: input.jobId,
      createdAt: DateTime(2026, 12, 29, 12, 10),
      items: [
        for (final it in input.items)
          DiaryEntryItem(
            id: '55555555-5555-4555-8555-555555555555',
            itemKind: it.itemKind,
            itemId: it.itemId,
            displayName: it.displayName,
            predictedGrams: it.predictedGrams,
            confirmedGrams: it.confirmedGrams,
            // 模擬 Go 後端依 150g 計算回傳的權威數值
            energyKcal: '264.00',
            proteinG: '5.70',
            carbohydrateG: '55.80',
            fatG: '1.80',
            sodiumMg: '4.50',
          ),
      ],
    );
    entries.insert(0, created);
    return created;
  }
}

void main() {
  test(
    'HTTP repositories attach Bearer token and parse Module 4 responses',
    () async {
      final seenAuthHeaders = <String?>[];
      final mockClient = MockClient((request) async {
        seenAuthHeaders.add(request.headers['Authorization']);
        if (request.method == 'POST' &&
            request.url.path == '/recognition/food') {
          return http.Response(
            jsonEncode({
              'id': '33333333-3333-4333-8333-333333333333',
              'kind': 'food_recognition',
              'status': 'queued',
              'created_at': '2026-12-29T12:00:00Z',
              'updated_at': '2026-12-29T12:00:00Z',
            }),
            202,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.method == 'GET' && request.url.path == '/diary/entries') {
          expect(request.url.queryParameters['limit'], '20');
          return http.Response(
            jsonEncode([
              {
                'id': '44444444-4444-4444-8444-444444444444',
                'eaten_at': '2026-12-29T12:10:00Z',
                'meal_type': 'lunch',
                'created_at': '2026-12-29T12:10:00Z',
                'items': [
                  {
                    'id': '55555555-5555-4555-8555-555555555555',
                    'item_kind': 'food',
                    'item_id': '00000000-0000-4000-9000-000000000001',
                    'display_name': '糙米飯',
                    'confirmed_grams': '150',
                    'energy_kcal': '264.00',
                  },
                ],
              },
            ]),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 404);
      });

      final api = ApiClient(
        baseUrl: 'http://localhost:8080',
        httpClient: mockClient,
        tokenGetter: () => 'secret-bearer',
      );
      final recRepo = HttpFoodRecognitionRepository(api);
      final diaryRepo = HttpDiaryRepository(api);

      final job = await recRepo.submitFoodPhoto(
        imageBytes: Uint8List.fromList([0xFF, 0xD8, 0xFF, 0xE0]),
        hint: '糙米飯',
      );
      expect(job.status, RecognitionJobStatus.queued);

      final entries = await diaryRepo.listEntries(limit: 20);
      expect(entries, hasLength(1));
      expect(entries.first.items.first.energyKcal, '264.00');
      expect(seenAuthHeaders, everyElement('Bearer secret-bearer'));
    },
  );

  testWidgets(
    'end-to-end login, photo recognition, portion edit, and diary display',
    (tester) async {
      final diaryRepo = _InMemoryDiaryRepository();
      final recRepo = _FakeFoodRecognitionRepository();

      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            productRepositoryProvider.overrideWithValue(
              _FakeProductRepository(),
            ),
            authRepositoryProvider.overrideWithValue(_FakeAuthRepository()),
            foodRecognitionRepositoryProvider.overrideWithValue(recRepo),
            diaryRepositoryProvider.overrideWithValue(diaryRepo),
            jobPollIntervalProvider.overrideWithValue(Duration.zero),
            foodPhotoPickerProvider.overrideWithValue(
              (_) async => PickedFoodPhoto(
                bytes: Uint8List.fromList([0xFF, 0xD8, 0xFF, 0xE0]),
                label: 'lunch.jpg',
              ),
            ),
          ],
          child: const DietApp(),
        ),
      );
      await tester.pumpAndSettle();

      // 1. 到 Profile 登入
      await tester.tap(find.text('我的 · Profile'));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const Key('auth_username_input')),
        'alice',
      );
      await tester.enterText(
        find.byKey(const Key('auth_password_input')),
        'valid-password-123',
      );
      await tester.tap(find.byKey(const Key('auth_login_button')));
      await tester.pumpAndSettle();
      expect(find.text('Alice'), findsOneWidget);

      // 2. 切回掃描頁開啟食物照片辨識
      await tester.tap(find.text('掃描 · Scan'));
      await tester.pumpAndSettle();
      final recCard = find.byKey(const Key('open_food_recognition_card'));
      await tester.ensureVisible(recCard);
      await tester.pumpAndSettle();
      await tester.tap(recCard);
      await tester.pumpAndSettle();

      // 3. 選照片、填線索並送出辨識（自動輪詢至完成）
      await tester.tap(find.byKey(const Key('pick_food_photo_button')));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const Key('recognition_hint_input')),
        '糙米飯',
      );
      await tester.tap(find.byKey(const Key('submit_recognition_button')));
      await tester.pumpAndSettle();

      expect(recRepo.pollCalls, 2);
      expect(
        find.byKey(const Key('recognition_confirm_section')),
        findsOneWidget,
      );
      expect(find.text('已選擇：lunch.jpg'), findsOneWidget);

      // 4. 修改確認克數為 150 並送出確認儲存
      final gramsField = find.byKey(const Key('candidate_grams_0'));
      await tester.ensureVisible(gramsField);
      await tester.pumpAndSettle();
      await tester.enterText(gramsField, '150');
      final saveButton = find.byKey(const Key('confirm_save_diary_button'));
      await tester.ensureVisible(saveButton);
      await tester.pumpAndSettle();
      await tester.tap(saveButton);
      await tester.pumpAndSettle();

      expect(diaryRepo.lastInput?.items.first.confirmedGrams, '150');
      expect(diaryRepo.lastInput?.items.first.predictedGrams, '180');
      expect(find.byKey(const Key('saved_diary_summary_card')), findsOneWidget);
      expect(find.textContaining('264.00 kcal'), findsOneWidget);

      // 5. 返回主畫面切換至紀錄分頁，看到 Go 計算後的飲食紀錄並驗證日期篩選
      await tester.pageBack();
      await tester.pumpAndSettle();
      await tester.tap(find.text('紀錄 · Diary'));
      await tester.pumpAndSettle();
      expect(find.text('糙米飯'), findsOneWidget);
      expect(find.text('264.00 kcal'), findsOneWidget);
      expect(diaryRepo.lastFrom, isNull);

      await tester.tap(find.text('今日 · Today'));
      await tester.pumpAndSettle();
      expect(diaryRepo.lastFrom, isNotNull);
      expect(diaryRepo.lastTo, isNotNull);
    },
  );

  testWidgets(
    'editing matched candidate name detaches DB binding until restored',
    (tester) async {
      final diaryRepo = _InMemoryDiaryRepository();
      final recRepo = _FakeFoodRecognitionRepository();

      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            productRepositoryProvider.overrideWithValue(
              _FakeProductRepository(),
            ),
            authRepositoryProvider.overrideWithValue(_FakeAuthRepository()),
            foodRecognitionRepositoryProvider.overrideWithValue(recRepo),
            diaryRepositoryProvider.overrideWithValue(diaryRepo),
            jobPollIntervalProvider.overrideWithValue(Duration.zero),
            foodPhotoPickerProvider.overrideWithValue(
              (_) async => PickedFoodPhoto(
                bytes: Uint8List.fromList([0xFF, 0xD8, 0xFF, 0xE0]),
                label: 'lunch.jpg',
              ),
            ),
          ],
          child: const DietApp(),
        ),
      );
      await tester.pumpAndSettle();

      // 登入並進入辨識頁
      await tester.tap(find.text('我的 · Profile'));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const Key('auth_username_input')),
        'alice',
      );
      await tester.enterText(
        find.byKey(const Key('auth_password_input')),
        'valid-password-123',
      );
      await tester.tap(find.byKey(const Key('auth_login_button')));
      await tester.pumpAndSettle();

      await tester.tap(find.text('掃描 · Scan'));
      await tester.pumpAndSettle();
      final recCard = find.byKey(const Key('open_food_recognition_card'));
      await tester.ensureVisible(recCard);
      await tester.pumpAndSettle();
      await tester.tap(recCard);
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('pick_food_photo_button')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('submit_recognition_button')));
      await tester.pumpAndSettle();

      // 修改品名：應自動解除原 itemKind/itemId 綁定並顯示還原按鈕
      final nameField = find.byKey(const Key('candidate_name_0'));
      await tester.ensureVisible(nameField);
      await tester.pumpAndSettle();
      await tester.enterText(nameField, '香煎雞腿排');
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('restore_binding_0')), findsOneWidget);

      final saveButton = find.byKey(const Key('confirm_save_diary_button'));
      await tester.ensureVisible(saveButton);
      await tester.pumpAndSettle();
      await tester.tap(saveButton);
      await tester.pumpAndSettle();

      expect(diaryRepo.lastInput?.items.first.displayName, '香煎雞腿排');
      expect(diaryRepo.lastInput?.items.first.itemKind, isNull);
      expect(diaryRepo.lastInput?.items.first.itemId, isNull);
    },
  );

  testWidgets('barcode lookup product can be logged directly to diary', (
    tester,
  ) async {
    final diaryRepo = _InMemoryDiaryRepository();
    const sampleProduct = Product(
      id: '99999999-9999-4999-8999-999999999999',
      gtin: '04710088431234',
      barcode: '4710088431234',
      name: '無糖豆漿',
      brand: '測試品牌',
      netContent: '400',
      contentUnit: 'ml',
      servingSize: '200',
      servingsPerPackage: '2',
      nutrition: [
        NutritionFacts(
          basis: NutritionBasis.per100,
          energyKcal: '36',
          proteinG: '3.4',
          fatG: '1.8',
          saturatedFatG: '0.3',
          transFatG: '0',
          carbohydrateG: '1.6',
          sugarG: '0.5',
          sodiumMg: '15',
        ),
      ],
    );

    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          productRepositoryProvider.overrideWithValue(
            _FakeProductRepository(foundProduct: sampleProduct),
          ),
          authRepositoryProvider.overrideWithValue(_FakeAuthRepository()),
          diaryRepositoryProvider.overrideWithValue(diaryRepo),
        ],
        child: const DietApp(),
      ),
    );
    await tester.pumpAndSettle();

    // 登入
    await tester.tap(find.text('我的 · Profile'));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const Key('auth_username_input')),
      'alice',
    );
    await tester.enterText(
      find.byKey(const Key('auth_password_input')),
      'valid-password-123',
    );
    await tester.tap(find.byKey(const Key('auth_login_button')));
    await tester.pumpAndSettle();

    // 查詢條碼並加入飲食紀錄
    await tester.tap(find.text('掃描 · Scan'));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const Key('barcode_input')),
      '4710088431234',
    );
    await tester.tap(find.byKey(const Key('barcode_submit_button')));
    await tester.pumpAndSettle();

    final logBtn = find.byKey(const Key('barcode_log_to_diary_button'));
    await tester.dragUntilVisible(
      logBtn,
      find.byType(ListView),
      const Offset(0, -200),
    );
    await tester.ensureVisible(logBtn);
    await tester.pumpAndSettle();
    await tester.tap(logBtn);
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('barcode_log_confirm_button')));
    await tester.pumpAndSettle();

    expect(diaryRepo.lastInput?.items.first.itemKind, 'product');
    expect(diaryRepo.lastInput?.items.first.itemId, sampleProduct.id);
    expect(diaryRepo.lastInput?.items.first.confirmedGrams, '200');
  });
}
