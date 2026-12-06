import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../models/task_type.dart';
import 'api_providers.dart';

class TaskTypesState {
  final List<TaskType> items;

  const TaskTypesState({this.items = const []});

  TaskTypesState copyWith({List<TaskType>? items}) => TaskTypesState(items: items ?? this.items);
}

/// Lists the organization's task types (GET /v1/organizations/{orgId}/tasks/),
/// the web-only feature's read side ported to mobile so the time tracker can
/// offer a per-project task picker. Read is open to any member; creation lives
/// on the web admin screens, so there is no create/update/delete here.
class TaskTypesNotifier extends Notifier<TaskTypesState> {
  @override
  TaskTypesState build() => const TaskTypesState();

  Future<List<TaskType>> listTaskTypes(String orgId) async {
    final response = await ref.read(apiClientProvider).dio.get('/organizations/$orgId/tasks/');
    final data = response.data as List? ?? const [];
    final items = data.map((e) => TaskType.fromJson(e as Map<String, dynamic>)).toList();
    state = state.copyWith(items: items);
    return items;
  }
}

final taskTypesProvider = NotifierProvider<TaskTypesNotifier, TaskTypesState>(TaskTypesNotifier.new);
