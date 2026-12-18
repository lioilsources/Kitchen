import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../api.dart';
import '../l10n/gen/app_localizations.dart';
import '../models.dart';
import '../widgets/breathing.dart';
import '../widgets/format.dart';
import '../widgets/palette.dart';

/// Up to this many tables the floor display shows one large row per table.
const floorRowsMax = 6;

/// Narrower screens (phones) keep the scrolling list; a grid of small cells is no easier to read there.
const floorCompactMinWidth = 900.0;

/// Below this cell height the compact grid is no longer readable and the list scrolls instead.
const floorCellMinHeight = 64.0;

/// Strip kept free at the bottom of the compact grid for the announcement caption (one line),
/// which would otherwise cover the last row for most of a busy evening.
const floorCaptionRoom = 104.0;

/// Grid for the compact floor display: every table visible at once, cells as large as possible.
/// A cell is roughly 3.2× wider than tall (number, ETA, state side by side).
({int cols, int rows}) floorGrid(int n, double width, double height) {
  var best = (cols: 1, rows: math.max(n, 1));
  var bestScale = 0.0;
  for (var cols = 1; cols <= 6; cols++) {
    final rows = (n / cols).ceil();
    if (rows == 0) break;
    final scale = math.min(height / rows, width / cols / 3.2);
    if (scale > bestScale) {
      bestScale = scale;
      best = (cols: cols, rows: rows);
    }
  }
  return best;
}

/// Tabule na plac: jen čtení, čitelné z 3–5 m.
class FloorScreen extends StatelessWidget {
  const FloorScreen({super.key, required this.client});

  final PredavkaClient client;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: client,
      builder: (context, _) {
        final s = client.snapshot;
        return LayoutBuilder(
          builder: (context, c) {
            final scale = (c.maxWidth / 1280).clamp(0.55, 1.6);
            final l = AppLocalizations.of(context);
            if (s == null) {
              return _Message(l.connecting, scale: scale);
            }
            if (s.tables.isEmpty) {
              return _Message(l.nothingCooking, scale: scale);
            }
            if (s.tables.length > floorRowsMax && c.maxWidth >= floorCompactMinWidth) {
              final grid = _CompactGrid.fit(s.tables.length, c.maxWidth, c.maxHeight, scale);
              if (grid.cellHeight >= floorCellMinHeight) {
                return _CompactFloor(tables: s.tables, grid: grid);
              }
            }
            return ListView.separated(
              padding: EdgeInsets.fromLTRB(20 * scale, 8, 20 * scale, 140 * scale),
              itemCount: s.tables.length,
              separatorBuilder: (_, _) => SizedBox(height: 12 * scale),
              itemBuilder: (context, i) => FloorRow(key: ValueKey(s.tables[i].table), table: s.tables[i], scale: scale),
            );
          },
        );
      },
    );
  }
}

/// What a table shows on the floor display, shared by the large row and the compact cell.
class _TableLook {
  _TableLook(AppLocalizations l, TableView t)
    : ready = t.status == TableStatus.ready,
      hold = t.status == TableStatus.hold,
      alert = Palette.alertColor(t.alert),
      items = t.items.map((i) => qtyName(i.qty, i.name)).join(', '),
      state =
          tableStatusLabel(l, t.status) +
          (t.itemsTotal > 0 && t.status == TableStatus.partial ? ' ${t.itemsReady}/${t.itemsTotal}' : ''),
      stateColor = switch (t.status) {
        TableStatus.ready => Palette.ready,
        TableStatus.partial => Palette.text,
        TableStatus.hold || TableStatus.waiting => Palette.textDim,
        _ => Palette.text,
      },
      eta = switch (t.status) {
        TableStatus.ready => t.readyWaitS >= 60 ? l.minutesShort(minutesOf(t.readyWaitS)) : l.nowShort,
        TableStatus.hold => '',
        _ => etaText(l, t.etaMin),
      };

  final bool ready;
  final bool hold;
  final Color? alert;
  final String items;
  final String state;
  final Color stateColor;
  final String eta;

  Color get base => ready ? Color.alphaBlend(Palette.ready.withValues(alpha: 0.20), Palette.surface) : Palette.surface;
  Color get etaColor => ready ? (alert ?? Palette.ready) : Palette.text;
}

class FloorRow extends StatelessWidget {
  const FloorRow({super.key, required this.table, this.scale = 1});

  final TableView table;
  final double scale;

  @override
  Widget build(BuildContext context) {
    final t = table;
    final look = _TableLook(AppLocalizations.of(context), t);

    return Opacity(
      opacity: look.hold ? 0.6 : 1,
      child: Breathing(
        color: look.alert,
        baseColor: look.base,
        borderRadius: BorderRadius.circular(18 * scale),
        child: Padding(
          padding: EdgeInsets.symmetric(horizontal: 28 * scale, vertical: 16 * scale),
          child: Row(
            children: [
              SizedBox(
                width: 150 * scale,
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  alignment: AlignmentDirectional.centerStart,
                  child: Text(
                    t.table,
                    maxLines: 1,
                    style: TextStyle(fontSize: 84 * scale, height: 1, fontWeight: FontWeight.w800, color: Palette.text),
                  ),
                ),
              ),
              SizedBox(width: 20 * scale),
              Expanded(
                flex: 5,
                child: Text(
                  look.items,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 32 * scale, height: 1.2, color: Palette.textDim),
                ),
              ),
              SizedBox(width: 20 * scale),
              Expanded(
                flex: 3,
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  alignment: AlignmentDirectional.centerEnd,
                  child: Text(
                    look.eta,
                    maxLines: 1,
                    style: TextStyle(fontSize: 52 * scale, fontWeight: FontWeight.w700, color: look.etaColor),
                  ),
                ),
              ),
              SizedBox(width: 24 * scale),
              Expanded(
                flex: 4,
                child: Text(
                  look.state,
                  textAlign: TextAlign.end,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: (look.ready ? 36 : 32) * scale,
                    fontWeight: look.ready ? FontWeight.w800 : FontWeight.w500,
                    color: look.stateColor,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Geometry of the compact floor display.
class _CompactGrid {
  const _CompactGrid({
    required this.cols,
    required this.rows,
    required this.cellHeight,
    required this.gap,
    required this.padding,
  });

  /// Fits [n] tables into the screen, leaving [floorCaptionRoom] free at the bottom.
  factory _CompactGrid.fit(int n, double width, double height, double scale) {
    final gap = 10 * scale;
    final padding = EdgeInsets.fromLTRB(16 * scale, 6, 16 * scale, floorCaptionRoom);
    final w = width - padding.horizontal;
    final h = height - padding.vertical;
    final g = floorGrid(n, w, h);
    return _CompactGrid(
      cols: g.cols,
      rows: g.rows,
      cellHeight: (h - gap * (g.rows - 1)) / g.rows,
      gap: gap,
      padding: padding,
    );
  }

  final int cols;
  final int rows;
  final double cellHeight;
  final double gap;
  final EdgeInsets padding;
}

/// More than [floorRowsMax] tables: a grid without scrolling, so nobody on the floor has to guess
/// what is below the edge of the television. Order is the same as in the list (ready first),
/// read row by row.
class _CompactFloor extends StatelessWidget {
  const _CompactFloor({required this.tables, required this.grid});

  final List<TableView> tables;
  final _CompactGrid grid;

  @override
  Widget build(BuildContext context) {
    final g = grid;
    // Flex shares the space, so the cells always add up to the screen exactly; the last row is
    // padded with empty slots to keep the columns aligned.
    return Padding(
      padding: g.padding,
      child: Column(
        children: [
          for (var r = 0; r < g.rows; r++) ...[
            if (r > 0) SizedBox(height: g.gap),
            Expanded(
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  for (var c = 0; c < g.cols; c++) ...[
                    if (c > 0) SizedBox(width: g.gap),
                    Expanded(
                      child: r * g.cols + c < tables.length
                          ? FloorCell(key: ValueKey(tables[r * g.cols + c].table), table: tables[r * g.cols + c])
                          : const SizedBox.shrink(),
                    ),
                  ],
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }
}

/// One table in the compact grid: number, ETA and state; the dishes only when there is room.
class FloorCell extends StatelessWidget {
  const FloorCell({super.key, required this.table});

  final TableView table;

  @override
  Widget build(BuildContext context) {
    final t = table;
    final look = _TableLook(AppLocalizations.of(context), t);
    return LayoutBuilder(
      builder: (context, c) {
        final u = c.maxHeight; // every size derives from the cell height
        final showItems = u >= 120 && look.items.isNotEmpty;
        Widget line(String text, double size, Color color, FontWeight weight) => FittedBox(
          fit: BoxFit.scaleDown,
          alignment: AlignmentDirectional.centerEnd,
          child: Text(
            text,
            maxLines: 1,
            style: TextStyle(fontSize: size, height: 1.1, fontWeight: weight, color: color),
          ),
        );
        return Opacity(
          opacity: look.hold ? 0.6 : 1,
          child: Breathing(
            color: look.alert,
            baseColor: look.base,
            borderRadius: BorderRadius.circular(u * 0.12),
            child: Padding(
              padding: EdgeInsets.symmetric(horizontal: u * 0.14, vertical: u * 0.08),
              child: Row(
                children: [
                  SizedBox(
                    width: u * 1.05,
                    child: FittedBox(
                      fit: BoxFit.scaleDown,
                      alignment: AlignmentDirectional.centerStart,
                      child: Text(
                        t.table,
                        maxLines: 1,
                        style: TextStyle(
                          fontSize: u * 0.6,
                          height: 1,
                          fontWeight: FontWeight.w800,
                          color: Palette.text,
                        ),
                      ),
                    ),
                  ),
                  SizedBox(width: u * 0.1),
                  Expanded(
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.center,
                      crossAxisAlignment: CrossAxisAlignment.end,
                      children: [
                        if (look.eta.isNotEmpty) line(look.eta, u * 0.3, look.etaColor, FontWeight.w700),
                        line(look.state, u * 0.19, look.stateColor, look.ready ? FontWeight.w800 : FontWeight.w500),
                        if (showItems)
                          Text(
                            look.items,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            textAlign: TextAlign.end,
                            style: TextStyle(fontSize: u * 0.13, height: 1.2, color: Palette.textDim),
                          ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}

class _Message extends StatelessWidget {
  const _Message(this.text, {required this.scale});
  final String text;
  final double scale;

  @override
  Widget build(BuildContext context) => Center(
    child: Text(
      text,
      style: TextStyle(fontSize: 44 * scale, color: Palette.textFaint),
    ),
  );
}
