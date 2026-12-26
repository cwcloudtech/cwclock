import React, { useEffect, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import Modal from "./Modal";
import ConfigForm from "./ConfigForm";
import projectLabel from "./projectLabel";
import { createTaskTypeApi, updateTaskTypeApi } from "../../Redux/TaskTypes/TaskType.actions";
import { useI18n } from "../../i18n/I18nContext";
import { apiErrorMessage } from "../../i18n/translate";

// Create or edit a task type ("task"): a reusable label template attached to a
// project. targetTask null = create; otherwise edit. presetProjectId pre-fills
// the project when opened from a project's "+ Task". onSaved gets the saved
// task so a caller can pick it right away.
const TaskTypeModal = ({ show, onClose, targetTask, presetProjectId, onSaved, orgId, token }: any) => {
  const { t, locale } = useI18n();
  const dispatch = useDispatch<any>();
  const { projects } = useSelector((state: any) => state.projects);
  const { clients } = useSelector((state: any) => state.clients);
  const [fields, setFields] = useState({ projectId: "", name: "" });
  const [error, setError] = useState("");

  const isEdit = !!targetTask;

  useEffect(() => {
    if (show) {
      setFields({
        projectId: targetTask?.projectId || presetProjectId || "",
        name: targetTask?.name || "",
      });
      setError("");
    }
  }, [show, targetTask, presetProjectId]);

  const setField = (key, value) => setFields((f) => ({ ...f, [key]: value }));

  const projectOptions = [...projects]
    .map((p) => ({ value: p.id, label: projectLabel(p, clients) }))
    .sort((a, b) => a.label.localeCompare(b.label));

  const formConfig = {
    name: "Task",
    fields: [
      {
        name: "projectId",
        type: "autocomplete",
        label: t("timeTracker.project"),
        required: true,
        placeholder: t("timeTracker.project"),
        options: projectOptions,
      },
      { name: "name", type: "text", label: t("projects.taskName"), required: true },
    ],
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    setError("");
    if (!fields.name || !fields.projectId || !orgId) return;
    try {
      const saved = isEdit
        ? await dispatch(updateTaskTypeApi(orgId, targetTask.id, fields.projectId, fields.name, token))
        : await dispatch(createTaskTypeApi(orgId, fields.projectId, fields.name, token));
      onSaved?.(saved);
      onClose();
    } catch (err) {
      setError(apiErrorMessage(err, locale));
    }
  };

  const title = isEdit ? t("projects.editTaskTitle", { name: targetTask.name }) : t("projects.createTaskTitle");

  if (projects.length === 0) {
    return (
      <Modal show={show} title={title} onClose={onClose}>
        <p>{t("projects.taskNeedProject")}</p>
      </Modal>
    );
  }

  return (
    <Modal show={show} title={title} onClose={onClose}>
      <ConfigForm
        config={formConfig}
        values={fields}
        onChange={setField}
        onSubmit={handleSubmit}
        submitLabel={isEdit ? t("common.save") : t("common.add")}
        onCancel={onClose}
        error={error}
      />
    </Modal>
  );
};

export default TaskTypeModal;
