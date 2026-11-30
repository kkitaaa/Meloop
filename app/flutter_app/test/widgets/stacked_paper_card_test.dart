import 'package:flutter/material.dart';
import 'package:flutter_app/widgets/paper/stacked_paper_card.dart';
import 'package:flutter_test/flutter_test.dart';

class _SampleTabScreen extends StatelessWidget {
  const _SampleTabScreen();

  @override
  Widget build(BuildContext context) {
    return const Scaffold(
      body: Center(
        child: SizedBox(
          width: 300,
          height: 200,
          child: StackedPaperCard(
            padding: EdgeInsets.all(20),
            child: Text('Contenido de pestaña'),
          ),
        ),
      ),
    );
  }
}

void main() {
  testWidgets(
    'StackedPaperCard keeps the same back-sheet angle when unmounted and remounted across tab switches',
    (tester) async {
      await tester.pumpWidget(const MaterialApp(home: _SampleTabScreen()));
      await tester.pumpAndSettle();

      final firstTransform = tester.widget<Transform>(
        find.descendant(
          of: find.byType(StackedPaperCard),
          matching: find.byType(Transform),
        ),
      );
      final initialMatrix = firstTransform.transform.clone();

      // Simula desmontar la pestaña al navegar a otra y volver a abrirla.
      await tester.pumpWidget(const MaterialApp(home: SizedBox.shrink()));
      await tester.pumpAndSettle();

      await tester.pumpWidget(const MaterialApp(home: _SampleTabScreen()));
      await tester.pumpAndSettle();

      final secondTransform = tester.widget<Transform>(
        find.descendant(
          of: find.byType(StackedPaperCard),
          matching: find.byType(Transform),
        ),
      );
      expect(secondTransform.transform, equals(initialMatrix));
    },
  );
}
