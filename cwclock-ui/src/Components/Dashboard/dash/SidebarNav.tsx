import React from "react";
import { NavLink } from "react-router-dom";
import { FiClock, FiKey, FiCalendar, FiTerminal } from "react-icons/fi";
import { FaFileAlt, FaRegUserCircle, FaBuilding, FaUserShield, FaChartBar, FaFileInvoiceDollar, FaDownload, FaClipboardList, FaNetworkWired, FaRegCalendarCheck, FaRobot, FaCoins, FaTerminal } from "react-icons/fa";
import { FaBuildingShield } from "react-icons/fa6";
import Tooltip from "../../common/Tooltip";
import useAppVersion from "../../common/useAppVersion";
import { useI18n } from "../../../i18n/I18nContext";
import styles from "./STYLE/SidebarNav.module.css";

const items = [
  { to: "/dashboard/timetracker", labelKey: "nav.timeTracker", Icon: FiClock },
  { to: "/dashboard/calendar", labelKey: "nav.calendar", Icon: FiCalendar },
  { to: "/dashboard/reports", labelKey: "nav.reports", Icon: FaChartBar },
  { to: "/dashboard/organizations", labelKey: "nav.organizations", Icon: FaBuilding },
  { to: "/dashboard/clients", labelKey: "nav.clients", Icon: FaRegUserCircle },
  { to: "/dashboard/projects", labelKey: "nav.projects", Icon: FaFileAlt },
  { to: "/dashboard/api-keys", labelKey: "nav.apiKeys", Icon: FiKey },
];

const additionalCostsItem = { to: "/dashboard/additional-costs", labelKey: "nav.additionalCosts", Icon: FaCoins };
const invoicesItem = { to: "/dashboard/invoices", labelKey: "nav.invoices", Icon: FaFileInvoiceDollar };
const exportJobsItem = { to: "/dashboard/export-jobs", labelKey: "nav.exportJobs", Icon: FaDownload };
const aiItems = [
  { to: "/dashboard/assistant", labelKey: "nav.assistant", Icon: FaRobot },
  { to: "/dashboard/ai-prompt", labelKey: "nav.aiPrompt", Icon: FiTerminal },
];

// The Web CLI opens a modal (the cwclock CLI in WebAssembly) rather than
// navigating, so it carries an `action` instead of a `to`.
const webCliItem = { action: "web-cli", labelKey: "nav.webCli", Icon: FaTerminal };

const adminItems = [
  { to: "/dashboard/admin", labelKey: "nav.users", Icon: FaUserShield },
  { to: "/dashboard/admin/organizations", labelKey: "nav.organizationsAdmin", Icon: FaBuildingShield },
  { to: "/dashboard/admin/ip-bans", labelKey: "nav.ipManagement", Icon: FaNetworkWired },
  { to: "/dashboard/admin/audit", labelKey: "nav.auditTrail", Icon: FaClipboardList },
  { to: "/dashboard/admin/holidays", labelKey: "nav.holidays", Icon: FaRegCalendarCheck },
];

// Single sidebar nav that renders either as an icon rail or an expanded
// rail with labels, replacing the previously separate Slideopen/Slideclose
// components that duplicated the same link list. Additional costs, Invoices
// and Export Jobs only show for an admin/owner of the current organization
// (showInvoices), unlike the admin section below which is
// global-superuser-only (isSuperuser).
const SidebarNav = ({ expanded, isSuperuser, showInvoices, onOpenWebCli }: any) => {
  const { t } = useI18n();
  const appVersion = useAppVersion();
  // items = [timeTracker, calendar, reports, organizations, clients, projects, apiKeys].
  // Calendar comes before the AI items; Additional costs sits right after
  // Calendar (admin/owner only, like invoices). Invoices + Export Jobs keep
  // their slot before Reports, also admin/owner only. Web CLI follows the AI
  // items (it is the cwclock CLI as a terminal), available to every user.
  const afterCalendar = showInvoices ? [additionalCostsItem] : [];
  const billingItems = showInvoices ? [invoicesItem, exportJobsItem] : [];
  let links = [
    items[0], // time tracker
    items[1], // calendar
    ...afterCalendar, // additional costs
    ...aiItems, // AI assistant, AI prompt
    webCliItem, // Web CLI (modal)
    items[2], // reports
    ...billingItems, // invoices, export jobs
    ...items.slice(3), // organizations, clients, projects, api keys
  ];
  if (isSuperuser) links = [...links, ...adminItems];
  return (
    <nav className={styles.nav}>
      {links.map(({ to, action, labelKey, Icon }: any) => {
        const label = t(labelKey);
        const inner = (
          <>
            <Icon className={styles.icon} />
            {expanded && <span className={styles.label}>{label}</span>}
          </>
        );
        if (action === "web-cli") {
          return (
            <Tooltip key="web-cli" label={expanded ? null : label} position="right" className={styles.tooltipWrapper}>
              <button type="button" className={`${styles.link} ${styles.linkButton}`} onClick={onOpenWebCli}>
                {inner}
              </button>
            </Tooltip>
          );
        }
        return (
          <Tooltip key={to} label={expanded ? null : label} position="right" className={styles.tooltipWrapper}>
            <NavLink
              to={to}
              end
              className={({ isActive }: any) => `${styles.link} ${isActive ? styles.linkActive : ""}`}
            >
              {inner}
            </NavLink>
          </Tooltip>
        );
      })}
      {appVersion && (
        <div
          className={styles.version}
          style={{ marginTop: "auto", padding: "10px 6px", textAlign: "center", color: "var(--cw-text-muted)", fontSize: "0.72rem", fontStyle: "italic" }}
          title={`v${appVersion}`}
        >
          v{appVersion}
        </div>
      )}
    </nav>
  );
};

export default SidebarNav;
