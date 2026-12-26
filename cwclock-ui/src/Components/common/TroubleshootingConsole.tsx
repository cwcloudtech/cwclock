import React, { useEffect, useState } from "react";
import { FiCheck, FiChevronDown, FiChevronUp, FiCopy } from "react-icons/fi";
import Tooltip from "./Tooltip";
import copyToClipboard from "./copyToClipboard";
import { useI18n } from "../../i18n/I18nContext";
import styles from "./Styles/TroubleshootingConsole.module.css";

// TroubleshootingConsole is a collapsible monospace block with a copy icon
// copying the whole text (global/ai-instruct-3), ported from CWCloud's
// ErrorConsole: what an AI provider (or the API) actually answered, or the
// request to reproduce, ready to paste into a ticket, a shell or Postman.
// Open by default: it only shows up when there is something to read.
const TroubleshootingConsole = ({ title, text, variant = "error", defaultOpen = true }: any) => {
  const { t } = useI18n();
  const [open, setOpen] = useState(defaultOpen);
  const [copied, setCopied] = useState(false);

  useEffect(() => setOpen(defaultOpen), [defaultOpen, text]);

  if (!text) return null;

  const copy = async () => {
    if (await copyToClipboard(text, t)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    }
  };

  return (
    <div className={`${styles.console} ${variant === "error" ? styles.error : styles.info}`}>
      <div className={styles.bar}>
        <button type="button" className={styles.toggle} onClick={() => setOpen(!open)} aria-expanded={open}>
          {open ? <FiChevronUp /> : <FiChevronDown />}
          <span>{title}</span>
        </button>
        <Tooltip label={t("ai.console.copy")}>
          <button type="button" className={styles.copy} onClick={copy} aria-label={t("ai.console.copy")}>
            {copied ? <FiCheck /> : <FiCopy />}
          </button>
        </Tooltip>
      </div>
      {open && (
        <pre className={styles.body} dir="ltr">
          {text}
        </pre>
      )}
    </div>
  );
};

export default TroubleshootingConsole;
