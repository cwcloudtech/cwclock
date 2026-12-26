import React, { useState } from "react";
import { FiEdit, FiPlus, FiTrash } from "react-icons/fi";
import Button from "./Button";
import Modal from "./Modal";
import Tooltip from "./Tooltip";
import { useI18n } from "../../i18n/I18nContext";
import styles from "./Styles/AiHeadersTable.module.css";

// The extra headers of an AI subscription as a datatable (global/ai-instruct-3),
// the UX of CWCloud's external adapters (HttpHeadersTable + HttpHeaderModal):
// a title bar with an add icon, then #, name, value, actions (edit, delete).
// Values are write-only: a stored one shows masked and is never displayed,
// editing it with a blank value keeps it.

// At most this many extra headers per subscription (the API refuses more).
export const MAX_HEADERS = 20;

// The headers the application sets itself (the API refuses them too).
const RESERVED = [
  "authorization",
  "x-api-key",
  "x-goog-api-key",
  "anthropic-version",
  "content-type",
  "accept",
  "x-auth-token",
];

// An RFC 7230 token.
const HEADER_NAME = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;

const MASK = "••••••";

// validateHeader mirrors the API's rules; returns the i18n key of the refusal,
// or "" when the row is fine. index is the edited row (-1 when adding).
export const validateHeader = (headers, index, name, value) => {
  if (index < 0 && headers.length >= MAX_HEADERS) return "errors.aiHeadersTooMany";
  if (!HEADER_NAME.test(name)) return "errors.aiInvalidHeaderName";
  const lower = name.toLowerCase();
  if (RESERVED.includes(lower)) return "errors.aiReservedHeader";
  if (headers.some((h, i) => i !== index && h.name.toLowerCase() === lower)) return "errors.aiDuplicateHeader";
  if (/[\r\n]/.test(value)) return "errors.aiInvalidHeaderValue";
  return "";
};

const AiHeadersTable = ({ headers, onChange }: any) => {
  const { t } = useI18n();
  // editing: { index (-1 = new), name, value, hasValue } while the modal is open
  const [editing, setEditing] = useState(null);
  const [error, setError] = useState("");

  const openAdd = () => {
    setError("");
    setEditing({ index: -1, name: "", value: "", hasValue: false });
  };
  const openEdit = (index) => {
    setError("");
    setEditing({ index, name: headers[index].name, value: headers[index].value, hasValue: headers[index].hasValue });
  };
  const remove = (index) => onChange(headers.filter((_, i) => i !== index));

  const apply = (e) => {
    e.preventDefault();
    e.stopPropagation(); // the modal sits inside the subscription form
    const name = editing.name.trim();
    const refusal = validateHeader(headers, editing.index, name, editing.value);
    if (refusal) {
      setError(t(refusal));
      return;
    }
    // A blank value on a stored header keeps the stored value (the API finds
    // it by name, so not once renamed).
    const original = editing.index >= 0 ? headers[editing.index].name.toLowerCase() : "";
    const keeps = editing.hasValue && original === name.toLowerCase();
    const row = { name, value: editing.value, hasValue: keeps || !!editing.value };
    onChange(editing.index < 0 ? [...headers, row] : headers.map((h, i) => (i === editing.index ? row : h)));
    setEditing(null);
  };

  return (
    <div className={styles.table}>
      <div className={styles.titleBar}>
        <span className={styles.title}>{t("ai.headers.title")}</span>
        <Tooltip label={t("ai.headers.add")}>
          <button
            type="button"
            className={styles.iconBtn}
            onClick={openAdd}
            disabled={headers.length >= MAX_HEADERS}
            aria-label={t("ai.headers.add")}
          >
            <FiPlus />
          </button>
        </Tooltip>
      </div>
      {headers.length === 0 ? (
        <p className={styles.empty}>{t("ai.headers.empty")}</p>
      ) : (
        <table className={styles.grid}>
          <thead>
            <tr>
              <th className={styles.num}>#</th>
              <th>{t("ai.headers.name")}</th>
              <th>{t("ai.headers.value")}</th>
              <th className={styles.actions}>{t("ai.headers.actions")}</th>
            </tr>
          </thead>
          <tbody>
            {headers.map((h, index) => (
              <tr key={`${h.name}-${index}`}>
                <td className={styles.num}>{index + 1}</td>
                <td className={styles.name}>{h.name}</td>
                <td className={styles.value}>{h.value || h.hasValue ? MASK : "—"}</td>
                <td className={styles.actions}>
                  <div className={styles.actionIcons}>
                    <Tooltip label={t("common.edit")}>
                      <button
                        type="button"
                        className={styles.iconBtn}
                        onClick={() => openEdit(index)}
                        aria-label={t("common.edit")}
                      >
                        <FiEdit />
                      </button>
                    </Tooltip>
                    <Tooltip label={t("ai.headers.remove")}>
                      <button
                        type="button"
                        className={styles.iconBtnDanger}
                        onClick={() => remove(index)}
                        aria-label={t("ai.headers.remove")}
                      >
                        <FiTrash />
                      </button>
                    </Tooltip>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      <Modal
        show={!!editing}
        title={editing && editing.index >= 0 ? t("ai.headers.edit") : t("ai.headers.add")}
        onClose={() => setEditing(null)}
      >
        {editing && (
          <div>
            <div className="cw-field">
              <label className="cw-label">{t("ai.headers.name")}</label>
              <input
                className="cw-input"
                type="text"
                autoComplete="off"
                spellCheck={false}
                value={editing.name}
                onChange={(e) => setEditing((d) => ({ ...d, name: e.target.value }))}
                onKeyDown={(e) => e.key === "Enter" && apply(e)}
                placeholder="X-Tenant"
                autoFocus
              />
            </div>
            <div className="cw-field">
              <label className="cw-label">{t("ai.headers.value")}</label>
              <input
                className="cw-input"
                type="password"
                autoComplete="new-password"
                value={editing.value}
                onChange={(e) => setEditing((d) => ({ ...d, value: e.target.value }))}
                onKeyDown={(e) => e.key === "Enter" && apply(e)}
                placeholder={editing.hasValue ? t("ai.headers.valueLeaveBlank") : t("ai.headers.value")}
              />
            </div>
            <p className={styles.hint}>{t("ai.headers.hint")}</p>
            {error && <p className="cw-error">{error}</p>}
            <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 16 }}>
              <Button type="button" variant="secondary" onClick={() => setEditing(null)}>
                {t("common.cancel")}
              </Button>
              <Button type="button" onClick={apply}>
                {t("common.ok")}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
};

export default AiHeadersTable;
