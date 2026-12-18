import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:predavka_display/api.dart';
import 'package:predavka_display/l10n/gen/app_localizations.dart';
import 'package:predavka_display/models.dart';
import 'package:predavka_display/screens/floor.dart';
import 'package:predavka_display/screens/kitchen.dart';
import 'package:predavka_display/screens/pass.dart';
import 'package:predavka_display/settings.dart';

import 'models_test.dart' show sampleSnapshot;

PredavkaClient _client() {
  final c = PredavkaClient('http://localhost:1');
  c.snapshot = (ServerMessage.fromJson(jsonDecode(sampleSnapshot)) as SnapshotMessage).snapshot;
  return c;
}

/// A snapshot with [n] tables (labels 101, 102, …) in mixed states, for the compact floor display.
PredavkaClient _clientWithTables(int n) {
  final msg = jsonDecode(sampleSnapshot) as Map<String, dynamic>;
  const states = ['ready', 'partial', 'cooking', 'waiting', 'hold'];
  (msg['data'] as Map<String, dynamic>)['tables'] = [
    for (var i = 1; i <= n; i++)
      {
        'table': '${100 + i}',
        'status': states[i % states.length],
        'eta_min': i,
        'course': 1,
        'items_total': 2,
        'items_ready': 1,
        'ready_wait_s': i.isEven ? 200 : 0,
        'alert': i % 4 == 0 ? 'warn' : 'none',
        'items': [
          {'name': 'Hovězí steak s pepřovou omáčkou', 'qty': 2, 'status': 'NEW'},
          {'name': 'Hranolky', 'qty': 1, 'status': 'NEW'},
        ],
      },
  ];
  final c = PredavkaClient('http://localhost:1');
  c.snapshot = (ServerMessage.fromJson(msg) as SnapshotMessage).snapshot;
  return c;
}

/// Every table has its own cell and the whole cell lies on the screen, above the caption strip.
void _expectAllTablesVisible(WidgetTester tester, int n, Size screen) {
  expect(find.byType(FloorCell), findsNWidgets(n));
  expect(find.byType(Scrollable), findsNothing);
  for (var i = 1; i <= n; i++) {
    final label = find.text('${100 + i}');
    expect(label, findsOneWidget, reason: 'table ${100 + i} is not shown');
    final cell = tester.getRect(find.ancestor(of: label, matching: find.byType(FloorCell)));
    expect(
      cell.left >= 0 &&
          cell.top >= 0 &&
          cell.right <= screen.width &&
          cell.bottom <= screen.height - floorCaptionRoom + 0.01,
      isTrue,
      reason: 'table ${100 + i} at $cell is off the ${screen.width}×${screen.height} screen',
    );
    expect(cell.height, greaterThanOrEqualTo(floorCellMinHeight));
  }
}

const _settings = AppSettings(
  serverUrl: 'http://localhost:1',
  mode: DisplayMode.kitchen,
  station: 'gril',
  cook: '',
  configured: true,
);

Future<void> _pump(WidgetTester tester, Widget w, Size size) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      locale: const Locale('cs'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
      home: Scaffold(body: w),
    ),
  );
  await tester.pump(const Duration(milliseconds: 500));
}

void main() {
  for (final size in const [Size(1920, 1080), Size(400, 800)]) {
    testWidgets('kuchyň ${size.width}', (tester) async {
      final c = _client();
      addTearDown(c.dispose);
      await _pump(tester, KitchenScreen(client: c, settings: _settings), size);
      expect(find.text('2× Svíčková'), findsOneWidget);
      expect(find.text('bez brusinek'), findsOneWidget);
      expect(find.text('Dort'), findsNothing); // jiná stanice
    });

    testWidgets('předávka ${size.width}', (tester) async {
      final c = _client();
      addTearDown(c.dispose);
      await _pump(tester, PassScreen(client: c), size);
      expect(find.text('Fire'), findsOneWidget);
      expect(find.text('Salát'), findsOneWidget);
    });

    testWidgets('plac ${size.width}', (tester) async {
      final c = _client();
      addTearDown(c.dispose);
      await _pump(tester, FloorScreen(client: c), size);
      expect(find.text('čeká na chod'), findsOneWidget);
    });
  }

  group('plac, kompaktní režim', () {
    test('mřížka: buňky co největší, všechny stoly se vejdou', () {
      expect(floorGrid(15, 1872, 970), (cols: 3, rows: 5));
      expect(floorGrid(7, 1872, 970), (cols: 2, rows: 4));
      expect(floorGrid(30, 1248, 610), (cols: 5, rows: 6));
      for (var n = 1; n <= 60; n++) {
        final g = floorGrid(n, 1872, 970);
        expect(g.cols * g.rows, greaterThanOrEqualTo(n), reason: '$n tables');
      }
    });

    for (final size in const [Size(1920, 1080), Size(1280, 720)]) {
      testWidgets('15 stolů je vidět najednou, ${size.width.toInt()}×${size.height.toInt()}', (tester) async {
        final c = _clientWithTables(15);
        addTearDown(c.dispose);
        await _pump(tester, FloorScreen(client: c), size);
        _expectAllTablesVisible(tester, 15, size);
        expect(find.byType(FloorRow), findsNothing);
      });
    }

    testWidgets('30 stolů je vidět najednou na 1920×1080', (tester) async {
      final c = _clientWithTables(30);
      addTearDown(c.dispose);
      await _pump(tester, FloorScreen(client: c), const Size(1920, 1080));
      _expectAllTablesVisible(tester, 30, const Size(1920, 1080));
    });

    testWidgets('šest stolů zůstává ve velkých řádcích', (tester) async {
      final c = _clientWithTables(6);
      addTearDown(c.dispose);
      await _pump(tester, FloorScreen(client: c), const Size(1920, 1080));
      expect(find.byType(FloorCell), findsNothing);
      expect(find.byType(FloorRow), findsWidgets);
    });

    testWidgets('telefon nechává seznam s posouváním', (tester) async {
      final c = _clientWithTables(15);
      addTearDown(c.dispose);
      await _pump(tester, FloorScreen(client: c), const Size(400, 800));
      expect(find.byType(FloorCell), findsNothing);
      expect(find.byType(FloorRow), findsWidgets);
    });

    testWidgets('buňka ukazuje číslo stolu, čas a stav', (tester) async {
      final c = _clientWithTables(7);
      addTearDown(c.dispose);
      await _pump(tester, FloorScreen(client: c), const Size(1920, 1080));
      final cell = find.ancestor(of: find.text('103'), matching: find.byType(FloorCell)); // i = 3 → waiting, ETA 3 min
      expect(find.descendant(of: cell, matching: find.text('za 3 min')), findsOneWidget);
      expect(find.descendant(of: cell, matching: find.text('ve frontě')), findsOneWidget);
    });
  });
}
