import axios from "axios";

// requestTerminalTokenApi mints a short-lived (2h) API key for a Web CLI
// terminal and returns { id, token, expiresIn }. It takes a signed-in session
// (Bearer), never an API key: the backend refuses X-Api-Key here. The id lets
// the modal revoke the key the moment it closes.
export const requestTerminalTokenApi = (token) => async () => {
  const { data } = await axios.post(
    `${process.env.REACT_APP_APIURL}/v1/users/me/terminal-token`,
    {},
    { headers: { Authorization: `Bearer ${token}` } }
  );
  return data;
};

// revokeTerminalKeyApi deletes the terminal's API key when the modal closes, so
// the credential never outlives the terminal (the 2h expiry is only the
// fallback for a close that never reaches the server). Best-effort: a failed
// revoke is bounded by that expiry and purged on the next terminal open.
export const revokeTerminalKeyApi = (keyId, token) => async () => {
  try {
    await axios.delete(`${process.env.REACT_APP_APIURL}/v1/users/me/api-keys/${keyId}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
  } catch (e) {
    // ignored on purpose: the key expires in 2h and is purged on next open
  }
};
