/// A reusable record-label template attached to a project ("task" publicly).
/// Picking one in the time tracker just fills the record's label; records stay
/// tied to their project. Mirrors cwclock-ui's Redux/TaskTypes slice and the
/// API's models.Task (table `tasks`). Named TaskType here to avoid confusion
/// with time entries, which the web calls "tasks" in its own Redux/Tasks slice.
class TaskType {
  final String id;
  final String projectId;
  final String name;

  const TaskType({
    required this.id,
    required this.projectId,
    required this.name,
  });

  factory TaskType.fromJson(Map<String, dynamic> json) {
    return TaskType(
      id: json['id'] as String,
      projectId: json['projectId'] as String? ?? '',
      name: json['name'] as String? ?? '',
    );
  }
}
