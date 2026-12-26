import React, { useEffect, useState } from "react";
import { useSelector } from "react-redux";
import { Link } from "react-router-dom";
import { FaExclamationTriangle, FaRegCopy } from "react-icons/fa";
import { getExternalPromptApi } from "../../Redux/AI/AI.actions";
import { apiErrorMessage } from "../../i18n/translate";
import { useI18n } from "../../i18n/I18nContext";
import copyToClipboard from "../common/copyToClipboard";
import styles from "./Styles/ExternalPrompt.module.css";

// Each request expires the key of the previous one: they run one after the
// other, so that the prompt shown last is the one whose key works, and a page
// left before its turn creates no key.
let queue = Promise.resolve();

// The beginning of a prompt to paste in any chat, which can then use CWClock
// through the MCP server with plain HTTP requests. The API gives it with a new
// 24-hour key each time the page is opened.
const ExternalPrompt = () => {
  const { locale, t } = useI18n();
  const { user } = useSelector((state: any) => state.auth);
  const [template, setTemplate] = useState(null);
  const [error, setError] = useState(null);

  useEffect(() => {
    let left = false;
    setTemplate(null);
    setError(null);
    queue = queue.then(async () => {
      if (left) return;
      try {
        const prompt = await getExternalPromptApi(locale, user.token);
        if (!left) setTemplate(prompt);
      } catch (e) {
        if (!left) setError(e);
      }
    });
    return () => {
      left = true;
    };
  }, [locale, user.token]);

  const docUrl = process.env[`REACT_APP_${locale.toUpperCase()}_DOCURL`] || process.env.REACT_APP_EN_DOCURL;

  return (
    <div className={styles.main}>
      <h1 className="cw-title">{t("aiPrompt.title")}</h1>
      <p className={styles.intro}>
        {t("aiPrompt.intro")}{" "}
        <a href={`${docUrl}#ai-prompt`} target="_blank" rel="noopener noreferrer">
          {t("aiPrompt.learnMore")}
        </a>
      </p>

      {error && (
        <p role="alert" className={styles.error}>
          {apiErrorMessage(error, locale)}
        </p>
      )}
      {!template && !error && <p className={styles.intro}>{t("common.loading")}</p>}

      {template && (
        <>
          <div className={styles.warning}>
            <FaExclamationTriangle className={styles.warningIcon} aria-hidden="true" />
            <p>
              {t("aiPrompt.warning", { name: template.keyName })}{" "}
              {t("aiPrompt.expiration", {
                date: new Date(template.expiresAt).toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" }),
              })}{" "}
              <Link to="/dashboard/api-keys">{t("aiPrompt.manageKeys")}</Link>
            </p>
          </div>
          <div className={styles.block}>
            <div className={styles.bar}>
              <span>markdown</span>
              <button
                type="button"
                className={`cw-button cw-button--secondary cw-button--sm ${styles.copy}`}
                onClick={() => copyToClipboard(template.prompt, t)}
              >
                <FaRegCopy /> {t("common.copy")}
              </button>
            </div>
            <pre className={styles.prompt}>
              <code>{template.prompt}</code>
            </pre>
          </div>
        </>
      )}
    </div>
  );
};

export default ExternalPrompt;
