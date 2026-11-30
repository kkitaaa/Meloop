import 'package:flutter/material.dart';
import 'package:flutter_app/features/gamification/presentation/level_up_feedback_overlay.dart';
import 'package:flutter_app/features/gamification/presentation/gamification_demo_controller.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';
import 'package:flutter_app/widgets/post_card.dart';
import 'package:flutter_app/widgets/post_interactions/post_interaction.dart';

// Mock para simular la función onDelete
class MockDeleteCallback extends Mock {
  void call();
}

class _SuccessfulPostInteractionService implements PostInteractionService {
  @override
  Future<void> setLike({required String postId, required bool liked}) async {}
}

void main() {
  const Color tealAccent = Color(0xFF1ABC9C);

  Widget createWidgetUnderTest(
    Map<String, dynamic> postData, {
    VoidCallback? onDelete,
    PostInteractionService? interactionService,
  }) {
    return MaterialApp(
      builder: (context, child) =>
          LevelUpFeedbackOverlay(onEquip: () {}, child: child!),
      home: Scaffold(
        body: SingleChildScrollView(
          child: PostCard(
            postData: postData,
            tealAccent: tealAccent,
            onDelete: onDelete,
            interactionService: interactionService,
          ),
        ),
      ),
    );
  }

  group('PostCard Widget Tests', () {
    testWidgets(
      'Renderiza contenido básico (texto, autor, likes y comentarios)',
      (WidgetTester tester) async {
        final postData = {
          "id": 1,
          "user": "VicenteTest",
          "time": "Hace 5 min",
          "content": "Contenido de prueba automatizada",
          "likes": 42,
          "comments": 5,
          "isAuthor": true,
        };

        await tester.pumpWidget(createWidgetUnderTest(postData));

        expect(find.text("VicenteTest"), findsOneWidget);
        expect(find.text("Contenido de prueba automatizada"), findsOneWidget);
        expect(find.text("42 Likes"), findsOneWidget);
        expect(find.text("5 Comentarios"), findsOneWidget);
      },
    );

    testWidgets('Muestra reproductor musical e imagen si vienen en los datos', (
      WidgetTester tester,
    ) async {
      final postData = {
        "id": 2,
        "user": "Camila",
        "content": "Escuchando mi canción favorita",
        "song": "Bohemian Rhapsody",
        "artist": "Queen",
        "image_url": "https://via.placeholder.com/150",
        "isAuthor": false,
      };

      await tester.pumpWidget(createWidgetUnderTest(postData));

      // Verifica componente musical
      expect(find.text("Bohemian Rhapsody"), findsOneWidget);
      expect(find.text("Queen"), findsOneWidget);
      expect(find.byIcon(Icons.graphic_eq), findsOneWidget);

      // Verifica que el widget de Imagen se intenta renderizar
      expect(find.byType(Image), findsOneWidget);
    });

    testWidgets('like actualiza el contador y muestra la XP animada', (
      tester,
    ) async {
      GamificationDemoController.instance.resetSyncState();
      final postData = {
        "id": 20,
        "user": "Camila",
        "content": "Post con interacción demo",
        "likes": 4,
        "isAuthor": false,
      };
      final xpBefore = GamificationDemoController.instance.xp;

      await tester.pumpWidget(
        createWidgetUnderTest(
          postData,
          interactionService: _SuccessfulPostInteractionService(),
        ),
      );
      await tester.tap(find.byTooltip('Dar like'));
      await tester.pump(const Duration(milliseconds: 220));

      expect(find.text('5 Likes'), findsOneWidget);
      expect(find.text('+10 XP'), findsOneWidget);
      expect(postData['is_liked'], isTrue);
      expect(GamificationDemoController.instance.xp, xpBefore + 10);

      // Spamear quitar y volver a dar like en la misma publicación NO da más XP
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Quitar like'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Dar like'));
      await tester.pump(const Duration(milliseconds: 220));

      expect(find.text('+10 XP'), findsNothing);
      expect(GamificationDemoController.instance.xp, xpBefore + 10);
    });

    testWidgets('al completar XP muestra alerta de nivel y permite equipar', (
      tester,
    ) async {
      final postData = {
        "id": 21,
        "user": "Camila",
        "content": "Post de subida de nivel",
        "likes": 0,
        "isAuthor": false,
      };
      final progress = GamificationDemoController.instance;
      progress.resetSyncState();
      progress.xp = progress.experienceNeeded - 10;
      final startingLevel = progress.level;

      await tester.pumpWidget(
        createWidgetUnderTest(
          postData,
          interactionService: _SuccessfulPostInteractionService(),
        ),
      );

      await tester.tap(find.byTooltip('Dar like'));
      await tester.pump(const Duration(milliseconds: 220));
      expect(progress.level, greaterThan(startingLevel));

      expect(find.byKey(const ValueKey('level-up-confetti')), findsOneWidget);
      expect(
        find.descendant(
          of: find.byKey(const ValueKey('level-up-confetti')),
          matching: find.byType(IgnorePointer),
        ),
        findsOneWidget,
      );
      expect(find.byType(Dialog), findsNothing);
      await tester.pump(const Duration(milliseconds: 3200));
      expect(find.text('Marco RGB'), findsOneWidget);
      expect(find.text('Marco de perfil'), findsOneWidget);
      expect(find.byType(LinearProgressIndicator), findsOneWidget);
      await tester.tap(find.text('Equipar'));
      await tester.pumpAndSettle();
      expect(progress.rgbFrameEquipped, isTrue);
    });

    testWidgets(
      'Muestra opciones correctas en el menú según el ROL (No Autor = Guardar/Reportar)',
      (WidgetTester tester) async {
        final postData = {
          "id": 3,
          "user": "OtroUsuario",
          "content": "Post ajeno",
          "isAuthor": false,
        };

        await tester.pumpWidget(createWidgetUnderTest(postData));

        // Abrir menú
        await tester.tap(find.byIcon(Icons.more_horiz));
        await tester.pumpAndSettle();

        expect(find.text("Guardar publicación"), findsOneWidget);
        expect(find.text("Reportar"), findsOneWidget);
        expect(find.text("Eliminar"), findsNothing); // No debe poder eliminar
      },
    );

    testWidgets('Elimina publicación exitosamente mediante el callback', (
      WidgetTester tester,
    ) async {
      final mockOnDelete = MockDeleteCallback();
      final postData = {
        "id": 4,
        "user": "Autor_Post",
        "content": "Publicación a eliminar",
        "isAuthor": true,
      };

      await tester.pumpWidget(
        createWidgetUnderTest(postData, onDelete: mockOnDelete.call),
      );

      await tester.tap(find.byIcon(Icons.more_horiz));
      await tester.pumpAndSettle();

      // Tocar eliminar
      await tester.tap(find.text("Eliminar"));
      await tester.pumpAndSettle();

      // Confirmar en el AlertDialog
      await tester.tap(find.widgetWithText(ElevatedButton, "Eliminar"));
      await tester.pump(); // Dispara estado de carga
      await tester.pump(const Duration(seconds: 1)); // Pasa la simulación HTTP
      await tester.pumpAndSettle();

      // Verificar que se llamó al callback y salió el Snackbar
      verify(() => mockOnDelete.call()).called(1);
      expect(find.text("Publicación eliminada correctamente."), findsOneWidget);
    });

    testWidgets('dar like a una publicación propia no otorga XP', (
      tester,
    ) async {
      final progress = GamificationDemoController.instance;
      progress.resetSyncState();
      final xpBefore = progress.xp;
      final postData = {
        "id": 99,
        "user": "MiCuenta",
        "content": "Mi propio post",
        "likes": 1,
        "isAuthor": true,
      };

      await tester.pumpWidget(
        createWidgetUnderTest(
          postData,
          interactionService: _SuccessfulPostInteractionService(),
        ),
      );
      await tester.tap(find.byTooltip('Dar like'));
      await tester.pump(const Duration(milliseconds: 220));

      expect(find.text('2 Likes'), findsOneWidget);
      expect(find.text('+10 XP'), findsNothing);
      expect(progress.xp, xpBefore);
    });
  });
}
