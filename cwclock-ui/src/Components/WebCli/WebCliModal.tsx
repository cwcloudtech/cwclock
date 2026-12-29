import React, { useEffect, useRef, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { FiTerminal, FiSquare, FiSlash } from "react-icons/fi";
import Modal from "../common/Modal";
import { useI18n } from "../../i18n/I18nContext";
import { requestTerminalTokenApi, revokeTerminalKeyApi } from "../../Redux/WebCli/WebCli.actions";
import styles from "./Styles/WebCli.module.css";

type Chunk = { text: string; error?: boolean };

// Strip the ANSI escape sequences (colors, cursor moves) the CLI's "pretty"
// output carries, so the plain-text terminal shows readable lines and tables
// instead of raw \x1b[…m codes.
// eslint-disable-next-line no-control-regex
const ANSI = /\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g;
const strip = (s: string) => s.replace(ANSI, "");

// Split a command line into argv, honouring single and double quotes so a
// value with spaces (e.g. a label) stays one argument. No shell features
// beyond that: this terminal only runs the cwclock CLI.
const tokenize = (line: string): string[] => {
  const out: string[] = [];
  const re = /"([^"]*)"|'([^']*)'|(\S+)/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(line))) out.push(m[1] ?? m[2] ?? m[3]);
  return out;
};

const WebCliModal = ({ show, onClose }: any) => {
  const { t } = useI18n();
  const dispatch = useDispatch<any>();
  const { user } = useSelector((state: any) => state.auth);
  const { currentOrgId } = useSelector((state: any) => state.organizations);

  const [chunks, setChunks] = useState<Chunk[]>([]);
  const [input, setInput] = useState("");
  const [running, setRunning] = useState(false);

  const workerRef = useRef<Worker | null>(null);
  const keyIdRef = useRef<string | null>(null);
  const tokenRef = useRef<string>("");
  const historyRef = useRef<string[]>([]);
  const histIdxRef = useRef<number>(-1);
  const outRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const promptUser = (user?.email?.split("@")[0] || "cwclock").toLowerCase();
  const prompt = `${promptUser}@cwclock:~$`;

  const append = (text: string, error = false) => setChunks((c) => [...c, { text, error }]);

  // (Re)create the worker. Called on open and after a Stop (terminate is the
  // only way to cancel a running WASM command).
  const spawnWorker = () => {
    workerRef.current?.terminate();
    const w = new Worker("/cli/worker.js");
    w.onmessage = ({ data }) => {
      if (data.loading) append(t("webCli.loading") + "\n");
      else if (typeof data.out === "string") append(data.out, data.error);
      else if (typeof data.code === "number") setRunning(false);
    };
    w.onerror = (e) => {
      append(`cwclock: ${e.message}\n`, true);
      setRunning(false);
    };
    workerRef.current = w;
  };

  // On open: a fresh terminal + a fresh 2h token. On close/unmount: revoke the
  // token and stop the worker so nothing outlives the modal.
  useEffect(() => {
    if (!show) return;
    let cancelled = false;
    setChunks([]);
    setInput("");
    setRunning(false);
    historyRef.current = [];
    histIdxRef.current = -1;
    spawnWorker();

    dispatch(requestTerminalTokenApi(user.token))
      .then((data: any) => {
        if (cancelled) return;
        keyIdRef.current = data.id;
        tokenRef.current = data.token;
        append(
          t("webCli.welcome", { cmd: "cwclock --help" }) + "\n",
        );
        inputRef.current?.focus();
      })
      .catch(() => {
        if (!cancelled) append(t("webCli.tokenError") + "\n", true);
      });

    return () => {
      cancelled = true;
      workerRef.current?.terminate();
      workerRef.current = null;
      const id = keyIdRef.current;
      keyIdRef.current = null;
      tokenRef.current = "";
      if (id) dispatch(revokeTerminalKeyApi(id, user.token));
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [show]);

  // Keep the view pinned to the newest output.
  useEffect(() => {
    if (outRef.current) outRef.current.scrollTop = outRef.current.scrollHeight;
  }, [chunks]);

  const clear = () => setChunks([]);

  const stop = () => {
    append("^C\n");
    spawnWorker(); // terminate + recreate: the only way to cancel the WASM run
    setRunning(false);
    inputRef.current?.focus();
  };

  const runLine = (raw: string) => {
    const line = raw.trim();
    append(`${prompt} ${raw}\n`);
    if (line) {
      historyRef.current = [...historyRef.current, line];
      histIdxRef.current = historyRef.current.length;
    }
    if (!line) return;

    const [name, ...rest] = tokenize(line);
    if (name === "clear") return clear();
    if (name === "exit") return onClose();
    if (name === "history") {
      historyRef.current.forEach((h, i) => append(`${String(i + 1).padStart(4)}  ${h}\n`));
      return;
    }
    if (name === "help") {
      append(t("webCli.help", { cmd: "cwclock --help" }) + "\n");
      return;
    }
    if (name !== "cwclock") {
      append(`${name}: ${t("webCli.notFound")}\n`, true);
      return;
    }
    if (!tokenRef.current) {
      append(t("webCli.tokenError") + "\n", true);
      return;
    }
    setRunning(true);
    workerRef.current?.postMessage({
      run: {
        args: rest,
        input: null,
        env: {
          CWCLOCK_API_URL: process.env.REACT_APP_APIURL || "",
          CWCLOCK_API_KEY: tokenRef.current,
          CWCLOCK_ORG_ID: currentOrgId || "",
          CWCLOCK_FORMAT: "pretty",
        },
      },
    });
  };

  const onInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (running) {
      if (e.key === "c" && e.ctrlKey) stop();
      return;
    }
    if (e.key === "Enter") {
      const v = input;
      setInput("");
      runLine(v);
    } else if (e.key === "l" && e.ctrlKey) {
      e.preventDefault();
      clear();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      const h = historyRef.current;
      if (!h.length) return;
      histIdxRef.current = Math.max(0, histIdxRef.current - 1);
      setInput(h[histIdxRef.current]);
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      const h = historyRef.current;
      if (histIdxRef.current >= h.length - 1) {
        histIdxRef.current = h.length;
        setInput("");
      } else {
        histIdxRef.current += 1;
        setInput(h[histIdxRef.current]);
      }
    }
  };

  const title = (
    <span className={styles.title}>
      <FiTerminal aria-hidden /> {t("nav.webCli")}
    </span>
  );

  const footer = (
    <div className={styles.footerActions}>
      {running && (
        <button type="button" className={styles.actionBtn} onClick={stop} title={t("webCli.stop")}>
          <FiSquare /> {t("webCli.stop")}
        </button>
      )}
      <button type="button" className={styles.actionBtn} onClick={clear} title={t("webCli.clear")}>
        <FiSlash /> {t("webCli.clear")}
      </button>
    </div>
  );

  return (
    <Modal show={show} title={title} onClose={onClose} footer={footer} wide>
      <div className={styles.terminal} onClick={() => inputRef.current?.focus()}>
        <div className={styles.output} ref={outRef}>
          {chunks.map((c, i) => (
            <span key={i} className={c.error ? styles.err : undefined}>
              {strip(c.text)}
            </span>
          ))}
        </div>
        <div className={styles.inputLine}>
          <span className={styles.prompt}>{prompt}</span>
          <input
            ref={inputRef}
            className={styles.input}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={onInputKeyDown}
            disabled={running}
            spellCheck={false}
            autoCapitalize="off"
            autoCorrect="off"
            autoComplete="off"
            placeholder={running ? t("webCli.runningHint") : ""}
            aria-label={t("nav.webCli")}
          />
        </div>
      </div>
    </Modal>
  );
};

export default WebCliModal;
