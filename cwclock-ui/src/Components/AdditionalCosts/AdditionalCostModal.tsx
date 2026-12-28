import React, { useState, useEffect } from "react";
import { useSelector } from "react-redux";
import { useI18n } from "../../i18n/I18nContext";
import Modal from "../common/Modal";
import Button from "../common/Button";
import RequiredMark from "../common/RequiredMark";
import AutocompleteSelect from "../common/AutocompleteSelect";
import styles from "./Styles/AdditionalCosts.module.css";

// today returns the local date as YYYY-MM-DD, the shape a native date input
// and the API's `day` field both use.
const today = () => {
  const d = new Date();
  const pad = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};

const emptyFormData = {
  clientId: "",
  label: "",
  amountHT: "",
  day: today(),
};

const AdditionalCostModal = ({ show, cost, onSave, onClose }: any) => {
  const { t } = useI18n();
  const { clients } = useSelector((state: any) => state.clients);

  const [formData, setFormData] = useState<any>(emptyFormData);
  const [errors, setErrors] = useState<any>({});

  useEffect(() => {
    if (cost) {
      setFormData({
        clientId: cost.clientId || "",
        label: cost.label || "",
        amountHT: cost.amountHT ?? "",
        day: cost.day || today(),
      });
    } else {
      setFormData({ ...emptyFormData, day: today() });
    }
    setErrors({});
  }, [cost, show]);

  const validateForm = () => {
    const newErrors: any = {};
    if (!formData.clientId) {
      newErrors.clientId = t("additionalCosts.clientRequired");
    }
    if (!String(formData.label).trim()) {
      newErrors.label = t("additionalCosts.labelRequired");
    }
    if (!formData.day) {
      newErrors.day = t("additionalCosts.dayRequired");
    }
    if (formData.amountHT === "" || isNaN(Number(formData.amountHT))) {
      newErrors.amountHT = t("additionalCosts.amountRequired");
    }
    return newErrors;
  };

  const handleSubmit = (e) => {
    e.preventDefault();
    const newErrors = validateForm();
    if (Object.keys(newErrors).length > 0) {
      setErrors(newErrors);
      return;
    }
    onSave({
      clientId: formData.clientId,
      label: String(formData.label).trim(),
      amountHT: Number(formData.amountHT),
      day: formData.day,
    });
  };

  if (!show) return null;

  return (
    <Modal show={show} title={cost ? t("additionalCosts.editCost") : t("additionalCosts.newCost")} onClose={onClose}>
      <form onSubmit={handleSubmit} className={styles.form}>
        <div className="cw-field">
          <label className="cw-label">
            {t("additionalCosts.client")}
            <RequiredMark />
          </label>
          <AutocompleteSelect
            label=""
            placeholder={t("additionalCosts.selectClient")}
            options={[...clients]
              .sort((a, b) => a.name.localeCompare(b.name))
              .map((c) => ({ value: c.id, label: c.name }))}
            value={formData.clientId}
            onChange={(v) => setFormData({ ...formData, clientId: v })}
            className={styles.clientSelect}
          />
          {errors.clientId && <p className="cw-error">{errors.clientId}</p>}
        </div>

        <div className="cw-field">
          <label htmlFor="ac-label" className="cw-label">
            {t("additionalCosts.label")}
            <RequiredMark />
          </label>
          <input
            id="ac-label"
            type="text"
            className="cw-input"
            value={formData.label}
            onChange={(e) => setFormData({ ...formData, label: e.target.value })}
            placeholder={t("additionalCosts.labelPlaceholder")}
          />
          {errors.label && <p className="cw-error">{errors.label}</p>}
        </div>

        <div className="cw-field">
          <label htmlFor="ac-amount" className="cw-label">
            {t("additionalCosts.amountHT")}
            <RequiredMark />
          </label>
          <input
            id="ac-amount"
            type="number"
            step="0.01"
            className="cw-input"
            value={formData.amountHT}
            onChange={(e) => setFormData({ ...formData, amountHT: e.target.value })}
            placeholder="0.00"
          />
          {errors.amountHT && <p className="cw-error">{errors.amountHT}</p>}
        </div>

        <div className="cw-field">
          <label htmlFor="ac-day" className="cw-label">
            {t("additionalCosts.day")}
            <RequiredMark />
          </label>
          <input
            id="ac-day"
            type="date"
            className="cw-input"
            value={formData.day}
            onChange={(e) => setFormData({ ...formData, day: e.target.value })}
          />
          {errors.day && <p className="cw-error">{errors.day}</p>}
        </div>

        <div className={styles.actions}>
          <Button onClick={onClose} variant="secondary">
            {t("common.cancel")}
          </Button>
          <Button type="submit" variant="primary">
            {cost ? t("common.edit") : t("common.create")}
          </Button>
        </div>
      </form>
    </Modal>
  );
};

export default AdditionalCostModal;
