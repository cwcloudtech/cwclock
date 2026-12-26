import React, { useEffect, useRef } from "react";
import Tooltip from "./Tooltip";
import styles from "./Styles/Modal.module.css";

const Modal = ({ show, title, onClose, children, footer, wide }: any) => {
  const dialogRef = useRef(null);
  useEffect(() => {
    if (!show) return;
    // Escape closes the topmost dialog only (a modal opened from a modal).
    const onKeyDown = (e) => {
      if (e.key !== "Escape") return;
      const dialogs = document.querySelectorAll('[role="dialog"]');
      if (dialogs.length && dialogs[dialogs.length - 1] !== dialogRef.current) return;
      onClose?.();
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [show, onClose]);

  if (!show) return null;

  return (
    <div className={styles.backdrop} onMouseDown={onClose}>
      <div
        ref={dialogRef}
        className={`${styles.dialog} ${wide ? styles.wide : ""}`}
        role="dialog"
        aria-modal="true"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className={styles.header}>
          <h3 className={styles.title}>{title}</h3>
          <Tooltip label="Close">
            <button type="button" className={styles.close} onClick={onClose} aria-label="Close">
              &times;
            </button>
          </Tooltip>
        </div>
        <div className={styles.body}>{children}</div>
        {footer && <div className={styles.footer}>{footer}</div>}
      </div>
    </div>
  );
};

export default Modal;
