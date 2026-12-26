// Text of the AI subscription form's consoles (global/ai-instruct-3): the
// troubleshooting console of a failed test or save, and the request to
// reproduce a test with curl or Postman.

// prettyBody pretty-prints a JSON body, leaves anything else as is.
export const prettyBody = (body) => {
  if (body === undefined || body === null || body === "") return "";
  if (typeof body !== "string") return JSON.stringify(body, null, 2);
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch (e) {
    return body;
  }
};

const lines = (rows, body) =>
  [...rows.filter(([, v]) => v !== undefined && v !== null && v !== "").map(([k, v]) => `${k}: ${v}`), "", body]
    .join("\n")
    .trim();

// testConsoleText is the troubleshooting console of a failed test.
export const testConsoleText = (result, t) =>
  lines(
    [
      [t("ai.console.httpCode"), result.http_code ?? t("ai.console.noHttpCode")],
      [t("ai.console.endpoint"), result.endpoint],
      [t("ai.console.step"), result.step ? t(`ai.console.steps.${result.step}`) : ""],
      ["Cid", result.cid],
      [t("ai.console.duration"), result.duration_ms !== undefined ? `${result.duration_ms} ms` : ""],
    ],
    prettyBody(result.body)
  );

// errorConsoleText is the troubleshooting console of a refused or failed
// API call (a save, or a test refused like a save).
export const errorConsoleText = (err, endpoint, step, t) =>
  lines(
    [
      [t("ai.console.httpCode"), err?.response?.status ?? t("ai.console.noHttpCode")],
      [t("ai.console.endpoint"), endpoint],
      [t("ai.console.step"), step],
      ["Cid", err?.response?.headers?.["x-cid"]],
    ],
    err?.response ? prettyBody(err.response.data) : err?.message || ""
  );

// shellQuote single-quotes a value for a POSIX shell.
const shellQuote = (value) => `'${String(value).replace(/'/g, `'\\''`)}'`;

const headerEntries = (request) => Object.entries(request.headers || {}).sort(([a], [b]) => a.localeCompare(b));

const curlOf = (request) => {
  const parts = [`curl -X ${request.method} ${shellQuote(request.url)}`];
  headerEntries(request).forEach(([name, value]) => parts.push(`-H ${shellQuote(`${name}: ${value}`)}`));
  if (request.body) parts.push(`--data-raw ${shellQuote(request.body)}`);
  return parts.join(" \\\n  ");
};

const rawOf = (request) =>
  [
    `${request.method} ${request.url}`,
    ...headerEntries(request).map(([name, value]) => `${name}: ${value}`),
    "",
    prettyBody(request.body),
  ].join("\n");

// reproduceText is the "Request to reproduce" console: the model request (or
// the OIDC token request when that one failed) as curl, then as raw text for
// Postman. API key and header values are placeholders the user fills in; an
// OIDC Bearer is in clear, with its expiry.
export const reproduceText = (result, t) => {
  const request = result.step === "token" || !result.request ? result.token_request : result.request;
  if (!request) return "";
  const out = [];
  if (request === result.token_request) out.push(`# ${t("ai.console.tokenRequest")}`);
  if (request.bearer_expires_at) {
    out.push(`# ${t("ai.console.bearerExpires", { date: new Date(request.bearer_expires_at).toLocaleString() })}`);
  }
  if (Object.values(request.headers || {}).some((v: any) => /<API key>|<value of /.test(v))) {
    out.push(`# ${t("ai.console.placeholders")}`);
  }
  out.push("", "# curl", curlOf(request), "", "# Postman", rawOf(request));
  return out.join("\n").trim();
};

// --- failed chat prompt (global/ai-instruct-5) ---

// chatFailedRequest is the request of a failed chat prompt to reproduce: the
// OIDC token request when that call failed, else the model request; null when
// the error carries none (not the provider's failure).
const chatFailedRequest = (data) => data?.token_request || data?.request || null;

// chatConsoleText is the troubleshooting console of a chat prompt the AI
// provider failed: our HTTP code, the provider endpoint, the step, the cid and
// the provider's answer: its HTTP code and its response body (masked by the
// API), or the network error when none came back. The request is shown in its
// own console.
export const chatConsoleText = (err, t) => {
  const data = err?.response?.data;
  const request = chatFailedRequest(data);
  if (!request) return "";
  const upstream = data.upstream || {};
  return lines(
    [
      [t("ai.console.httpCode"), upstream.http_code ?? t("ai.console.noAnswer")],
      [t("ai.console.endpoint"), request.url],
      [t("ai.console.step"), t(`ai.console.steps.${data.token_request ? "token" : "model"}`)],
      ["Cid", err.response.headers?.["x-cid"]],
      [t("ai.console.message"), data.message],
    ],
    `${t("ai.console.body")}:\n${prettyBody(upstream.body) || t("ai.console.noAnswer")}`
  );
};

// chatReproduceText is the "Request to reproduce" console of a failed chat
// prompt: curl, then raw for Postman, every key and secret as *******.
export const chatReproduceText = (err, t) => {
  const data = err?.response?.data;
  const request = chatFailedRequest(data);
  if (!request) return "";
  const out = [];
  if (data.token_request) out.push(`# ${t("ai.console.chatTokenRequest")}`);
  out.push(`# ${t("ai.console.masked")}`, "", "# curl", curlOf(request), "", "# Postman", rawOf(request));
  return out.join("\n").trim();
};
