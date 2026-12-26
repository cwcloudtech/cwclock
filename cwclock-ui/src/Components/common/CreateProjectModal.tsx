import React, { useEffect, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import Modal from "./Modal";
import ConfigForm from "./ConfigForm";
import { createProjectApi } from "../../Redux/Projects/Project.actions";
import { useI18n } from "../../i18n/I18nContext";
import { apiErrorMessage } from "../../i18n/translate";

const emptyFields = { clientId: "", name: "", color: "#1cb9f7", dailyRate: "", subdivisions: [] };

// A lightweight "create a project" modal reused from the time tracker's
// project picker ("+ Project") so a record can be logged against a brand-new
// project without leaving the tracker. On success it calls onCreated with the
// created project so the caller can select it right away.
const CreateProjectModal = ({ show, onClose, onCreated, orgId, token }: any) => {
  const { t, locale } = useI18n();
  const dispatch = useDispatch<any>();
  const { clients } = useSelector((state: any) => state.clients);
  const [fields, setFields] = useState(emptyFields);
  const [error, setError] = useState("");

  useEffect(() => {
    if (show) {
      setFields(emptyFields);
      setError("");
    }
  }, [show]);

  const setField = (key, value) => setFields((f) => ({ ...f, [key]: value }));

  const projectFormConfig = {
    name: "Project",
    fields: [
      {
        name: "clientId",
        type: "autocomplete",
        label: t("common.client"),
        required: true,
        placeholder: t("common.selectAClient"),
        options: clients.map((client) => ({ value: client.id, label: client.name })),
      },
      { name: "name", type: "text", label: t("common.name"), required: true },
      { name: "color", type: "color", label: t("common.color") },
      { name: "dailyRate", type: "number", label: t("projects.dailyRate"), step: "0.01", min: "0" },
      {
        name: "subdivisions",
        type: "tags",
        label: t("projects.subdivisions"),
        placeholder: t("projects.subdivisionsPlaceholder"),
      },
    ],
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    setError("");
    if (!fields.name || !fields.clientId || !orgId) return;
    const dailyRate = fields.dailyRate === "" ? undefined : Number(fields.dailyRate);
    try {
      const project = await dispatch(
        createProjectApi(orgId, fields.clientId, fields.name, fields.color, dailyRate, fields.subdivisions, token)
      );
      onCreated?.(project);
      onClose();
    } catch (err) {
      setError(apiErrorMessage(err, locale));
    }
  };

  if (clients.length === 0) {
    return (
      <Modal show={show} title={t("projects.createProject")} onClose={onClose}>
        <p>{t("projects.needClient")}</p>
      </Modal>
    );
  }

  return (
    <Modal show={show} title={t("projects.createProject")} onClose={onClose}>
      <ConfigForm
        config={projectFormConfig}
        values={fields}
        onChange={setField}
        onSubmit={handleSubmit}
        submitLabel={t("common.add")}
        onCancel={onClose}
        error={error}
      />
    </Modal>
  );
};

export default CreateProjectModal;
