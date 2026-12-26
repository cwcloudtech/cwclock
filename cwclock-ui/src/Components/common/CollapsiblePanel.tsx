import React, { useState } from "react";
import { FiChevronDown, FiChevronUp } from "react-icons/fi";
import { useI18n } from "../../i18n/I18nContext";
import styles from "./Styles/CollapsiblePanel.module.css";

// Uncontrolled by default; pass open + onToggle to drive it from the parent
// (e.g. to open it on a validation error).
const CollapsiblePanel = ({ title, defaultOpen = false, open: controlledOpen, onToggle, children }: any) => {
  const { t } = useI18n();
  const [ownOpen, setOwnOpen] = useState(defaultOpen);
  const open = controlledOpen ?? ownOpen;
  const setOpen = onToggle ?? setOwnOpen;

  return (
    <div className={styles.panel}>
      <button
        type="button"
        className={styles.header}
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        title={`${open ? t("common.collapse") : t("common.expand")} ${title}`}
      >
        <span className={styles.title}>{title}</span>
        {open ? <FiChevronUp /> : <FiChevronDown />}
      </button>
      {open && <div className={styles.body}>{children}</div>}
    </div>
  );
};

export default CollapsiblePanel;
