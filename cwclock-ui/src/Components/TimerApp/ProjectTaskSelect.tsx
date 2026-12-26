import React, { useMemo, useState } from "react";
import { FiChevronRight, FiChevronDown, FiPlus } from "react-icons/fi";
import Dropdown, { DropdownText } from "../common/Dropdown";
import projectLabel from "../common/projectLabel";
import { useI18n } from "../../i18n/I18nContext";
import selectStyles from "../common/Styles/MultiSelect.module.css";
import styles from "./Styles/ProjectTaskSelect.module.css";

// Clockify-style project picker for the record composer: a searchable list of
// projects, each expandable to its task types ("tasks"). Picking a project
// selects it; picking a task selects its project AND reports the task name so
// the caller can set the record label. "+ Task" / "+ Project" rows (shown only
// when their handler is provided, i.e. to admins/owners) open creation modals.
const ProjectTaskSelect = ({
  label,
  placeholder,
  projects,
  clients,
  taskTypes,
  value,
  onPickProject,
  onPickTask,
  onAddProject,
  onAddTask,
  disabled,
  className = "",
}: any) => {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const [expanded, setExpanded] = useState(() => new Set());

  const tasksByProject = useMemo(() => {
    const map = new Map();
    for (const tk of taskTypes) {
      if (!map.has(tk.projectId)) map.set(tk.projectId, []);
      map.get(tk.projectId).push(tk);
    }
    return map;
  }, [taskTypes]);

  const sortedProjects = useMemo(
    () => [...projects].sort((a, b) => projectLabel(a, clients).localeCompare(projectLabel(b, clients))),
    [projects, clients]
  );

  const q = query.trim().toLowerCase();

  // For each visible project, which of its tasks to show, whether it matched
  // the query itself, and whether to render it expanded.
  const rows = useMemo(() => {
    return sortedProjects
      .map((p) => {
        const projLabel = projectLabel(p, clients);
        const projMatch = !q || projLabel.toLowerCase().includes(q);
        const allTasks = tasksByProject.get(p.id) || [];
        const matchingTasks = q ? allTasks.filter((tk) => tk.name.toLowerCase().includes(q)) : allTasks;
        const visibleTasks = projMatch ? allTasks : matchingTasks;
        const show = projMatch || matchingTasks.length > 0;
        // Auto-expand a project when a search surfaced one of its tasks, so the
        // match is visible without a click. Otherwise honor the manual toggle —
        // crucially also while searching, so a project matched by name (even one
        // with no tasks yet) can still be unfolded to reach its "+ Task" row.
        const isOpen = expanded.has(p.id) || (q !== "" && matchingTasks.length > 0);
        return { project: p, projLabel, visibleTasks, show, isOpen };
      })
      .filter((r) => r.show);
  }, [sortedProjects, clients, q, tasksByProject, expanded]);

  const selectedLabel = useMemo(() => {
    const p = projects.find((x) => x.id === value);
    return p ? projectLabel(p, clients) : "";
  }, [projects, clients, value]);

  const toggle = (id) =>
    setExpanded((prev) => {
      const next = new Set(prev);
      next.has(id) ? next.delete(id) : next.add(id);
      return next;
    });

  return (
    <Dropdown
      title={label}
      className={className}
      triggerClassName={selectStyles.trigger}
      disabled={disabled}
      trigger={
        <>
          <span className={selectStyles.triggerLabel}>{label}</span>
          <span className={selectStyles.triggerSummary}>{selectedLabel || placeholder}</span>
        </>
      }
    >
      {(close) => (
        <div className={selectStyles.panel}>
          <input
            className={`cw-input ${selectStyles.search}`}
            type="text"
            placeholder={t("common.search")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            autoFocus
          />
          <div className={selectStyles.list}>
            {rows.length === 0 && <DropdownText>{t("common.noResults")}</DropdownText>}
            {rows.map(({ project, projLabel, visibleTasks, isOpen }: any) => (
              <div key={project.id}>
                <div className={styles.projectRow}>
                  <button
                    type="button"
                    className={styles.chevron}
                    onClick={() => toggle(project.id)}
                    aria-label={isOpen ? t("common.collapse") : t("common.expand")}
                    tabIndex={-1}
                  >
                    {isOpen ? <FiChevronDown /> : <FiChevronRight />}
                  </button>
                  <button
                    type="button"
                    className={`${styles.projectName} ${project.id === value ? styles.active : ""}`}
                    onClick={() => {
                      onPickProject(project.id);
                      setQuery("");
                      close();
                    }}
                  >
                    <span className={styles.swatch} style={{ backgroundColor: project.color }} />
                    <span className={styles.name}>{projLabel}</span>
                  </button>
                </div>
                {isOpen && (
                  <div className={styles.tasks}>
                    {visibleTasks.length === 0 && (
                      <div className={styles.noTasks}>{t("timeTracker.noTasksForProject")}</div>
                    )}
                    {visibleTasks.map((tk) => (
                      <button
                        key={tk.id}
                        type="button"
                        className={styles.taskRow}
                        onClick={() => {
                          onPickTask(project.id, tk.name);
                          setQuery("");
                          close();
                        }}
                      >
                        {tk.name}
                      </button>
                    ))}
                    {onAddTask && (
                      <button
                        type="button"
                        className={styles.addRow}
                        onClick={() => {
                          onAddTask(project);
                          close();
                        }}
                      >
                        <FiPlus /> {t("timeTracker.addTask")}
                      </button>
                    )}
                  </div>
                )}
              </div>
            ))}
          </div>
          {onAddProject && (
            <button
              type="button"
              className={styles.addProject}
              onClick={() => {
                onAddProject();
                close();
              }}
            >
              <FiPlus /> {t("timeTracker.addProject")}
            </button>
          )}
          {value && (
            <button
              type="button"
              className={selectStyles.clear}
              onClick={() => {
                onPickProject("");
                setQuery("");
                close();
              }}
            >
              {t("common.clearFilter")}
            </button>
          )}
        </div>
      )}
    </Dropdown>
  );
};

export default ProjectTaskSelect;
