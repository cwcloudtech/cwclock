import React, { useEffect, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { MdDeleteForever, MdEdit, MdStar, MdStarBorder } from "react-icons/md";
import { FiShare2 } from "react-icons/fi";
import { FaExternalLinkAlt } from "react-icons/fa";
import Button from "./Button";
import Modal from "./Modal";
import SingleSelect from "./SingleSelect";
import ConfirmModal from "./ConfirmModal";
import CollapsiblePanel from "./CollapsiblePanel";
import Tooltip from "./Tooltip";
import AiHeadersTable from "./AiHeadersTable";
import TroubleshootingConsole from "./TroubleshootingConsole";
import { errorConsoleText, reproduceText, testConsoleText } from "./aiTroubleshooting";
import { toast } from "react-toastify";
import toastOptions from "../../Redux/toastOptions";
import {
  listProvidersApi,
  listConnectionsApi,
  createConnectionApi,
  updateConnectionApi,
  deleteConnectionApi,
  reorderConnectionsApi,
  listSharesApi,
  shareConnectionApi,
  unshareConnectionApi,
  searchShareableEmailsApi,
  testConnectionApi,
  connectionsEndpoint,
} from "../../Redux/AI/AI.actions";
import { useI18n } from "../../i18n/I18nContext";
import { apiErrorMessage } from "../../i18n/translate";
import memberLabel from "./memberLabel";
import { cwcloudSignupUrl } from "./cwcloudConsole";
import styles from "./Styles/AiSubscriptions.module.css";

const CwcloudSignupLink = ({ label }: any) => (
  <a
    href={cwcloudSignupUrl()}
    target="_blank"
    rel="noreferrer"
    className="cw-button cw-button--secondary cw-button--sm"
    title={label}
    style={{ display: "inline-flex", alignItems: "center", gap: 6, textDecoration: "none" }}
  >
    <FaExternalLinkAlt style={{ fontSize: "12px" }} />
    {label}
  </a>
);

const emptyForm = {
  provider: "",
  name: "",
  token: "",
  model: "",
  baseUrl: "",
  maxTokens: "",
  // litellm and litellm-oidc-pkjwt only
  standard: "openai",
  tokenUrl: "",
  credentials: "",
  clientId: "",
  keyId: "",
  p12Password: "",
  scopes: "",
  // optional extra HTTP headers sent with every request to the model API
  // (global/ai-instruct-2): rows { name, value, hasValue }. Values are
  // write-only: blank on edit keeps the stored value.
  headers: [],
};

// The provider authenticating with OIDC + private_key_jwt instead of an API key.
const OIDC_PROVIDER = "litellm-oidc-pkjwt";
// The same gateway without OIDC (global/ai-instruct-4): a standard and an
// optional API key sent as Bearer.
const LITELLM_PROVIDER = "litellm";

// hasAdvancedOidc: a stored connection with one of the optional OIDC settings
// set, so the "Advanced configuration" panel opens instead of hiding it.
const hasAdvancedOidc = (c) =>
  !!(
    c?.oidc &&
    (c.oidc.standard === "anthropic" ||
      c.oidc.tokenUrl ||
      c.oidc.clientId ||
      c.oidc.keyId ||
      c.oidc.scopes ||
      c.hasP12Password ||
      (c.maxTokens && c.maxTokens !== 4096))
  );

// isAdvancedOidcError: a refusal about one of the panel's fields.
const isAdvancedOidcError = (err) => {
  const data = err?.response?.data;
  if (data?.i18n_code === "errors.aiInvalidTokenUrl") return true;
  return (
    data?.i18n_code === "errors.aiInvalidOidcCredentials" &&
    /client ID|key ID|password|token URL/i.test(data?.message || "")
  );
};

// decodeBase64 is atob tolerant of whitespace, line breaks and missing padding;
// null when the value is not base64.
const decodeBase64 = (value) => {
  const compact = value.replace(/\s+/g, "");
  if (!compact || !/^[A-Za-z0-9+/]+=*$/.test(compact)) return null;
  const unpadded = compact.replace(/=+$/, "");
  try {
    return window.atob(unpadded + "=".repeat((4 - (unpadded.length % 4)) % 4));
  } catch (e) {
    return null;
  }
};

const isJsonObject = (value) => {
  if (!value.startsWith("{")) return false;
  try {
    return typeof JSON.parse(value) === "object";
  } catch (e) {
    return false;
  }
};

// detectOidcCredentials mirrors the API's detection, for the form's hint:
// "json" (credentials JSON, raw or base64), "p12" (PKCS#12 bundle in base64,
// possibly twice), "pem" (a PEM private key, raw or base64), "invalid", or ""
// when empty. The API validates for real on save.
const detectOidcCredentials = (raw) => {
  const value = (raw || "").trim();
  if (!value) return "";
  if (isJsonObject(value)) return "json";
  if (value.includes("-----BEGIN ")) return "pem";
  const decoded = decodeBase64(value);
  if (!decoded) return "invalid";
  if (isJsonObject(decoded.trim())) return "json";
  if (decoded.includes("-----BEGIN ")) return "pem";
  if (decoded.charCodeAt(0) === 0x30) return "p12";
  const inner = decodeBase64(decoded);
  if (inner && inner.charCodeAt(0) === 0x30) return "p12";
  return "invalid";
};

// randomSuffix is eight random hex chars, the tail of a suggested subscription
// name, so "gpt-4o-mini" twice over reads as two different subscriptions (same
// idea as uprodit's AiConnections).
const randomSuffix = () => {
  const bytes = new Uint8Array(4);
  if (window.crypto?.getRandomValues) {
    window.crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i += 1) bytes[i] = Math.floor(Math.random() * 256);
  }
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
};

// AiSubscriptions is the self-service "AI subscriptions" section shown in
// EditProfileModal (ai-instruct-132): add a connection to an AI provider with your
// own key, share it with other users, and pick which one is the default. Once at
// least one exists, the assistant chat appears in the sidebar.
const AiSubscriptions = ({ token }: any) => {
  const { t, locale } = useI18n();
  const dispatch = useDispatch<any>();
  const { user } = useSelector((state: any) => state.auth);
  const { providers, connections } = useSelector((state: any) => state.ai);

  const [showForm, setShowForm] = useState(false);
  const [editing, setEditing] = useState(null); // connection being edited, or null
  const [form, setForm] = useState(emptyForm);
  const [formSuffix, setFormSuffix] = useState(randomSuffix);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [deleting, setDeleting] = useState(null);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  // headers datatable panel, collapsed when there's no header
  const [headersOpen, setHeadersOpen] = useState(false);
  // "Test the connection" (global/ai-instruct-3): the troubleshooting console
  // of a failed test or save, and the request to reproduce of the last test.
  const [testing, setTesting] = useState(false);
  const [failure, setFailure] = useState("");
  const [reproduce, setReproduce] = useState("");

  // sharing modal state
  const [sharing, setSharing] = useState(null); // connection whose shares are open
  const [shares, setShares] = useState([]);
  const [shareEmail, setShareEmail] = useState("");
  const [shareSuggestions, setShareSuggestions] = useState([]);
  const [shareBusy, setShareBusy] = useState(false);

  useEffect(() => {
    dispatch(listProvidersApi(token));
    dispatch(listConnectionsApi(token));
  }, [dispatch, token]);

  // Debounced autocomplete of people the user may share with (admin: everyone;
  // otherwise the members of the organizations they own).
  useEffect(() => {
    if (!sharing) return undefined;
    const term = shareEmail.trim();
    if (term.length < 2) {
      setShareSuggestions([]);
      return undefined;
    }
    let cancelled = false;
    const handle = setTimeout(async () => {
      const results = await dispatch(searchShareableEmailsApi(term, token));
      if (!cancelled) setShareSuggestions(results);
    }, 300);
    return () => {
      cancelled = true;
      clearTimeout(handle);
    };
  }, [shareEmail, sharing, dispatch, token]);

  const selectedProvider = providers.find((p) => p.name === form.provider);
  const isOidc = form.provider === OIDC_PROVIDER;
  const isLiteLLM = form.provider === LITELLM_PROVIDER;
  const credentialsKind = detectOidcCredentials(form.credentials);
  const standardOptions = [
    { value: "openai", label: "OpenAI" },
    { value: "anthropic", label: "Anthropic" },
  ];
  const providerOptions = providers.map((p) => ({ value: p.name, label: p.label }));

  // The default name a blank field falls back to: "<model>-<random>", so two
  // connections on the same model still read apart.
  const effectiveModel = form.model.trim() || selectedProvider?.defaultModel || "";
  const suggestedName = effectiveModel ? `${effectiveModel}-${formSuffix}` : "";

  const clearConsoles = () => {
    setFailure("");
    setReproduce("");
  };

  const openAdd = () => {
    setEditing(null);
    setForm(emptyForm);
    setFormSuffix(randomSuffix());
    setError("");
    setAdvancedOpen(false);
    setHeadersOpen(false);
    clearConsoles();
    setShowForm(true);
  };

  const openEdit = (c) => {
    setEditing(c);
    setForm({
      provider: c.provider || "",
      name: c.name || "",
      token: "",
      model: c.model || "",
      baseUrl: c.baseUrl || "",
      maxTokens: c.maxTokens ? String(c.maxTokens) : "",
      standard: c.oidc?.standard || c.litellm?.standard || "openai",
      tokenUrl: c.oidc?.tokenUrl || "",
      credentials: "",
      clientId: c.oidc?.clientId || "",
      keyId: c.oidc?.keyId || "",
      p12Password: "",
      scopes: c.oidc?.scopes || "",
      headers: (c.headers || []).map((h) => ({ name: h.name, value: "", hasValue: !!h.hasValue })),
    });
    setError("");
    setAdvancedOpen(hasAdvancedOidc(c));
    setHeadersOpen((c.headers || []).length > 0);
    clearConsoles();
    setShowForm(true);
  };

  const closeForm = () => {
    clearConsoles();
    setShowForm(false);
  };

  const setField = (key, value) => setForm((f) => ({ ...f, [key]: value }));

  // validateForm checks what the API would refuse before any call; returns
  // false (with the error shown) when the form isn't ready.
  const validateForm = () => {
    setError("");
    if (!form.provider) {
      setError(t("ai.pickProviderError"));
      return false;
    }
    if (!isOidc && !isLiteLLM && !editing && !form.token.trim()) {
      setError(t("ai.keyRequired"));
      return false;
    }
    if (isOidc && !editing && !form.credentials.trim()) {
      setError(t("ai.oidc.credentialsRequired"));
      return false;
    }
    return true;
  };

  const buildPayload = () => {
    const payload: any = {
      provider: form.provider,
      name: form.name.trim() || suggestedName,
      token: isOidc ? "" : form.token.trim(),
      model: form.model.trim(),
      baseUrl: form.baseUrl.trim(),
      maxTokens: form.maxTokens ? Number(form.maxTokens) : 0,
      // a blank value keeps the stored one
      headers: form.headers.map((h) => ({ name: h.name.trim(), value: h.value })),
    };
    if (isLiteLLM) payload.standard = form.standard || "openai";
    if (isOidc) {
      Object.assign(payload, {
        standard: form.standard || "openai",
        tokenUrl: form.tokenUrl.trim(),
        credentials: form.credentials.trim(),
        clientId: form.clientId.trim(),
        keyId: form.keyId.trim(),
        p12Password: form.p12Password,
        scopes: form.scopes.trim(),
      });
    }
    return payload;
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    clearConsoles();
    if (!validateForm()) return;
    const payload = buildPayload();
    setBusy(true);
    try {
      if (editing) {
        await dispatch(updateConnectionApi(editing.id, payload, token));
      } else {
        await dispatch(createConnectionApi(payload, token));
      }
      setShowForm(false);
      setForm(emptyForm);
    } catch (err) {
      setError(apiErrorMessage(err, locale));
      setFailure(errorConsoleText(err, connectionsEndpoint(editing?.id), t("ai.console.steps.save"), t));
      if (isOidc && isAdvancedOidcError(err)) setAdvancedOpen(true);
    } finally {
      setBusy(false);
    }
  };

  // handleTest sends the form's values, unsaved, to the test endpoint (with the
  // id when editing, so blank secrets are the stored ones).
  const handleTest = async () => {
    clearConsoles();
    if (!validateForm()) return;
    const payload = buildPayload();
    if (editing) payload.id = editing.id;
    setTesting(true);
    try {
      const result = await dispatch(testConnectionApi(payload, token));
      setReproduce(reproduceText(result, t));
      if (result.ok) {
        toast.success(
          t("ai.test.ok", { code: result.http_code ?? "-", duration: result.duration_ms ?? 0 }),
          toastOptions
        );
      } else {
        setFailure(testConsoleText(result, t));
        toast.error(t("ai.test.failed"), toastOptions);
      }
    } catch (err) {
      setError(apiErrorMessage(err, locale));
      setFailure(errorConsoleText(err, `${connectionsEndpoint()}/test`, t("ai.console.steps.validation"), t));
      if (isOidc && isAdvancedOidcError(err)) setAdvancedOpen(true);
    } finally {
      setTesting(false);
    }
  };

  const handleDelete = async () => {
    const c = deleting;
    setDeleting(null);
    try {
      await dispatch(deleteConnectionApi(c.id, token));
    } catch (err) {
      /* toast already shown */
    }
  };

  const handleSetDefault = async (c) => {
    try {
      await dispatch(reorderConnectionsApi([c.id], token));
    } catch (err) {
      /* toast already shown */
    }
  };

  const openShares = async (c) => {
    setSharing(c);
    setShareEmail("");
    try {
      setShares(await dispatch(listSharesApi(c.id, token)));
    } catch (err) {
      setShares([]);
    }
  };

  const handleAddShare = async (e) => {
    e.preventDefault();
    if (!shareEmail.trim()) return;
    setShareBusy(true);
    try {
      const updated = await dispatch(shareConnectionApi(sharing.id, shareEmail.trim(), token));
      setShares(updated);
      setShareEmail("");
    } catch (err) {
      /* toast already shown */
    } finally {
      setShareBusy(false);
    }
  };

  const handleRemoveShare = async (userId) => {
    try {
      await dispatch(unshareConnectionApi(sharing.id, userId, token));
      setShares((prev) => prev.filter((s) => s.userId !== userId));
    } catch (err) {
      /* toast already shown */
    }
  };

  const owned = (c) => c.ownerId === user.id || c.role === "owner";

  const modelField = (
    <div className="cw-field">
      <label className="cw-label">{t("ai.model")}</label>
      {/* Suggestions, not a fixed list — a vendor may ship a model the day
          before the catalogue hears of it, and the API takes whatever is typed. */}
      <input
        className="cw-input"
        type="text"
        list="ai-model-suggestions"
        value={form.model}
        onChange={(e) => setField("model", e.target.value)}
        placeholder={
          selectedProvider?.defaultModel ||
          (isOidc || isLiteLLM ? t("ai.modelRequiredPlaceholder") : t("ai.modelPlaceholder"))
        }
      />
      <datalist id="ai-model-suggestions">
        {(selectedProvider?.models || []).map((m) => (
          <option key={m} value={m} />
        ))}
      </datalist>
    </div>
  );
  const baseUrlField = (
    <div className="cw-field">
      <label className="cw-label">{t("ai.baseUrl")}</label>
      <input
        className="cw-input"
        type="text"
        value={form.baseUrl}
        onChange={(e) => setField("baseUrl", e.target.value)}
        placeholder={selectedProvider?.defaultUrl || "https://..."}
      />
    </div>
  );
  const maxTokensField = (
    <div className="cw-field">
      <label className="cw-label">{t("ai.maxTokens")}</label>
      <input
        className="cw-input"
        type="number"
        min="1"
        value={form.maxTokens}
        onChange={(e) => setField("maxTokens", e.target.value)}
        placeholder={t("ai.maxTokensPlaceholder")}
      />
    </div>
  );
  const standardField = (
    <div className="cw-field">
      <label className="cw-label">{t("ai.oidc.standard")}</label>
      <SingleSelect
        label={t("ai.oidc.standard")}
        allLabel="OpenAI"
        options={standardOptions}
        value={form.standard}
        onChange={(v) => setField("standard", v || "openai")}
      />
    </div>
  );
  // The extra headers: a datatable in a collapsible section (global/ai-instruct-3).
  const headersPanel = (
    <CollapsiblePanel
      title={t("ai.headers.panel", { count: form.headers.length })}
      open={headersOpen}
      onToggle={setHeadersOpen}
    >
      <p className={styles.intro} style={{ marginBottom: 8 }}>
        {t("ai.headers.hint")}
      </p>
      <AiHeadersTable headers={form.headers} onChange={(headers) => setField("headers", headers)} />
    </CollapsiblePanel>
  );

  return (
    <div id="ai-subscriptions" className={styles.container}>
      <div className={styles.headingRow}>
        <h3 className={styles.heading}>{t("ai.title")}</h3>
        <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
          <CwcloudSignupLink label={t("ai.createCwcloudAccount")} />
          <Button type="button" size="sm" onClick={openAdd} title={t("ai.addSubscription")}>
            {t("ai.addSubscription")}
          </Button>
        </div>
      </div>
      <p className={styles.intro}>{t("ai.intro")}</p>

      {connections.length === 0 ? (
        <p className={styles.empty}>{t("ai.noSubscriptions")}</p>
      ) : (
        <ul className={styles.list}>
          {connections.map((c, index) => (
            <li key={c.id} className={styles.row}>
              <div className={styles.rowInfo}>
                <span className={styles.rowName}>
                  {c.name || c.provider}
                  {index === 0 && <span className={styles.defaultBadge}>{t("ai.default")}</span>}
                  {!owned(c) && <span className={styles.sharedBadge}>{t("ai.shared")}</span>}
                </span>
                <span className={styles.rowMeta}>
                  {c.provider}
                  {c.model ? ` · ${c.model}` : ""}
                </span>
              </div>
              <div className={styles.rowActions}>
                {index !== 0 && (
                  <Tooltip label={t("ai.setDefault")}>
                    <button type="button" className={styles.iconBtn} onClick={() => handleSetDefault(c)}>
                      <MdStarBorder style={{ fontSize: "18px" }} />
                    </button>
                  </Tooltip>
                )}
                {index === 0 && <MdStar className={styles.defaultStar} style={{ fontSize: "18px" }} />}
                {owned(c) && (
                  <>
                    <Tooltip label={t("ai.share")}>
                      <button type="button" className={styles.iconBtn} onClick={() => openShares(c)}>
                        <FiShare2 style={{ fontSize: "16px" }} />
                      </button>
                    </Tooltip>
                    <Tooltip label={t("common.edit")}>
                      <button type="button" className={styles.iconBtn} onClick={() => openEdit(c)}>
                        <MdEdit style={{ fontSize: "18px" }} />
                      </button>
                    </Tooltip>
                    <Tooltip label={t("common.delete")}>
                      <button type="button" className={styles.iconBtnDanger} onClick={() => setDeleting(c)}>
                        <MdDeleteForever style={{ fontSize: "18px" }} />
                      </button>
                    </Tooltip>
                  </>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}

      {/* add / edit form */}
      <Modal
        show={showForm}
        title={editing ? t("ai.editSubscription") : t("ai.addSubscription")}
        onClose={closeForm}
        wide
      >
        <form onSubmit={handleSubmit}>
          <div className="cw-field">
            <label className="cw-label">{t("ai.provider")}</label>
            <SingleSelect
              label={t("ai.provider")}
              allLabel={t("ai.pickProvider")}
              options={providerOptions}
              value={form.provider}
              onChange={(v) => setField("provider", v)}
            />
            <div style={{ marginTop: 8 }}>
              <CwcloudSignupLink label={t("ai.createCwcloudAccount")} />
            </div>
          </div>
          <div className="cw-field">
            <label className="cw-label">{t("ai.name")}</label>
            <input
              className="cw-input"
              type="text"
              value={form.name}
              onChange={(e) => setField("name", e.target.value)}
              placeholder={suggestedName || t("ai.namePlaceholder")}
            />
          </div>
          {isOidc ? (
            <>
              {modelField}
              {baseUrlField}
              <div className="cw-field">
                <label className="cw-label">{t("ai.oidc.credentials")}</label>
                <textarea
                  className="cw-input"
                  rows={5}
                  autoComplete="off"
                  spellCheck={false}
                  value={form.credentials}
                  onChange={(e) => setField("credentials", e.target.value)}
                  placeholder={
                    editing && editing.hasCredentials
                      ? t("ai.oidc.credentialsLeaveBlank")
                      : t("ai.oidc.credentialsPlaceholder")
                  }
                />
                <p className={styles.intro}>
                  {credentialsKind
                    ? t(`ai.oidc.detected.${credentialsKind}`)
                    : editing?.oidc?.credentialsKind
                      ? t("ai.oidc.stored", { kind: t(`ai.oidc.detected.${editing.oidc.credentialsKind}`) })
                      : t("ai.oidc.credentialsHint")}
                </p>
              </div>
              {headersPanel}
              {/* Every optional OIDC setting: the credentials JSON usually carries
                  client_id, kid, password and scope already. */}
              <CollapsiblePanel title={t("ai.oidc.advanced")} open={advancedOpen} onToggle={setAdvancedOpen}>
                {standardField}
                <div className="cw-field">
                  <label className="cw-label">{t("ai.oidc.tokenUrl")}</label>
                  <input
                    className="cw-input"
                    type="text"
                    value={form.tokenUrl}
                    onChange={(e) => setField("tokenUrl", e.target.value)}
                    placeholder="https://auth.example.com/oauth2/token"
                  />
                  <p className={styles.intro}>{t("ai.oidc.tokenUrlHint")}</p>
                </div>
                <div className="cw-field">
                  <label className="cw-label">{t("ai.oidc.clientId")}</label>
                  <input
                    className="cw-input"
                    type="text"
                    value={form.clientId}
                    onChange={(e) => setField("clientId", e.target.value)}
                    placeholder={t("ai.oidc.fromJson")}
                  />
                </div>
                <div className="cw-field">
                  <label className="cw-label">{t("ai.oidc.keyId")}</label>
                  <input
                    className="cw-input"
                    type="text"
                    value={form.keyId}
                    onChange={(e) => setField("keyId", e.target.value)}
                    placeholder={t("ai.oidc.fromJson")}
                  />
                </div>
                <div className="cw-field">
                  <label className="cw-label">{t("ai.oidc.p12Password")}</label>
                  <input
                    className="cw-input"
                    type="password"
                    autoComplete="new-password"
                    value={form.p12Password}
                    onChange={(e) => setField("p12Password", e.target.value)}
                    placeholder={
                      editing && editing.hasP12Password ? t("ai.keyLeaveBlank") : t("ai.oidc.fromJson")
                    }
                  />
                </div>
                <div className="cw-field">
                  <label className="cw-label">{t("ai.oidc.scopes")}</label>
                  <input
                    className="cw-input"
                    type="text"
                    value={form.scopes}
                    onChange={(e) => setField("scopes", e.target.value)}
                    placeholder={t("ai.oidc.scopesPlaceholder")}
                  />
                </div>
                {maxTokensField}
              </CollapsiblePanel>
            </>
          ) : isLiteLLM ? (
            <>
              {modelField}
              {baseUrlField}
              <div className="cw-field">
                <label className="cw-label">{t("ai.litellm.apiKey")}</label>
                <input
                  className="cw-input"
                  type="password"
                  autoComplete="off"
                  value={form.token}
                  onChange={(e) => setField("token", e.target.value)}
                  placeholder={editing && editing.hasToken ? t("ai.keyLeaveBlank") : t("ai.litellm.apiKey")}
                />
                <p className={styles.intro}>{t("ai.litellm.apiKeyHint")}</p>
              </div>
              {standardField}
              {maxTokensField}
              {headersPanel}
            </>
          ) : (
            <>
              <div className="cw-field">
                <label className="cw-label">{t("ai.apiKey")}</label>
                <input
                  className="cw-input"
                  type="password"
                  autoComplete="off"
                  value={form.token}
                  onChange={(e) => setField("token", e.target.value)}
                  placeholder={
                    editing
                      ? t("ai.keyLeaveBlank")
                      : selectedProvider?.keyHint || t("ai.apiKey")
                  }
                />
              </div>
              {modelField}
              {baseUrlField}
              {maxTokensField}
              {headersPanel}
            </>
          )}
          {error && <p className="cw-error">{error}</p>}
          <div style={{ display: "flex", flexWrap: "wrap", justifyContent: "space-between", gap: 8, marginTop: 16 }}>
            <Button type="button" variant="secondary" onClick={handleTest} disabled={testing || busy}>
              {testing ? t("ai.test.testing") : t("ai.test.button")}
            </Button>
            <div style={{ display: "flex", gap: 8 }}>
              <Button type="button" variant="secondary" onClick={closeForm}>
                {t("common.cancel")}
              </Button>
              <Button type="submit" disabled={busy || testing}>
                {editing ? t("common.save") : t("ai.addSubscription")}
              </Button>
            </div>
          </div>
          <TroubleshootingConsole title={t("ai.console.title")} text={failure} />
          <TroubleshootingConsole title={t("ai.console.reproduce")} text={reproduce} variant="info" />
        </form>
      </Modal>

      {/* sharing */}
      <Modal show={!!sharing} title={t("ai.shareTitle")} onClose={() => setSharing(null)}>
        <p className={styles.intro}>{t("ai.shareIntro")}</p>
        <form onSubmit={handleAddShare} className={styles.shareForm}>
          <input
            className="cw-input"
            type="email"
            list="ai-share-suggestions"
            value={shareEmail}
            onChange={(e) => setShareEmail(e.target.value)}
            placeholder={t("ai.shareEmailPlaceholder")}
          />
          <datalist id="ai-share-suggestions">
            {shareSuggestions.map((s) => (
              <option key={s.email} value={s.email} label={memberLabel(s)} />
            ))}
          </datalist>
          <Button type="submit" size="sm" disabled={shareBusy || !shareEmail.trim()}>
            {t("ai.shareAdd")}
          </Button>
        </form>
        {shares.length === 0 ? (
          <p className={styles.empty}>{t("ai.shareEmpty")}</p>
        ) : (
          <ul className={styles.shareList}>
            {shares.map((s) => (
              <li key={s.userId} className={styles.shareRow}>
                <span className={styles.shareWho}>{memberLabel(s) || s.email}</span>
                <Tooltip label={t("ai.shareRemove")}>
                  <button type="button" className={styles.iconBtnDanger} onClick={() => handleRemoveShare(s.userId)}>
                    <MdDeleteForever style={{ fontSize: "18px" }} />
                  </button>
                </Tooltip>
              </li>
            ))}
          </ul>
        )}
      </Modal>

      <ConfirmModal
        show={!!deleting}
        title={t("ai.deleteTitle")}
        body={deleting ? t("ai.deleteBody", { name: deleting.name || deleting.provider }) : ""}
        confirmLabel={t("common.delete")}
        onConfirm={handleDelete}
        onCancel={() => setDeleting(null)}
      />
    </div>
  );
};

export default AiSubscriptions;
