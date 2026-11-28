// The CWCloud console behind every "Create a CWCloud account" link (the AI
// subscriptions card and the assistant's "no subscription" modal). Overridable at
// deploy time through CWCLOCK_CWCLOUD_CONSOLE_URL (REACT_APP_CWCLOUD_CONSOLE_URL in
// .env.react, substituted by the nginx entrypoint); when that is unset the
// placeholder survives verbatim, so anything still holding "${" or blank falls
// back to the public console.
export const DEFAULT_CWCLOUD_CONSOLE_URL = "https://console.cwcloud.tech";

export const cwcloudSignupUrl = () => {
  const raw = (process.env.REACT_APP_CWCLOUD_CONSOLE_URL || "").trim();
  const base = raw && !raw.includes("${") ? raw : DEFAULT_CWCLOUD_CONSOLE_URL;
  return `${base.replace(/\/+$/, "")}/signup`;
};
