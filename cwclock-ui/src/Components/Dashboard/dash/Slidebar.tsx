import React, { useState, useEffect } from "react";
import styles from "./STYLE/Slidebar.module.css";
import { FaChevronLeft, FaChevronRight, FaUserCheck, FaGitAlt, FaBook, FaEnvelope, FaAndroid } from "react-icons/fa";
import { FiLogOut, FiSun, FiMoon, FiGlobe, FiCopy } from "react-icons/fi";
import { Route, Routes, useNavigate, Link } from "react-router-dom";
import Dropdown, { DropdownItem, DropdownText, DropdownDivider } from "../../common/Dropdown";
import EditProfileModal from "../../common/EditProfileModal";
import DisabledNotice from "../../common/DisabledNotice";
import memberLabel from "../../common/memberLabel";
import copyToClipboard from "../../common/copyToClipboard";
import Tooltip from "../../common/Tooltip";
import useAppVersion from "../../common/useAppVersion";
import isAndroidDevice from "../../common/isAndroidDevice";
import AndroidQrModal from "../../common/AndroidQrModal";
import WebCliModal from "../../WebCli/WebCliModal";
import { useTheme } from "../../common/ThemeContext";
import { useI18n, LANGUAGES } from "../../../i18n/I18nContext";
import logo from "../../../assets/images/cwclock-logo.svg";
import TimeTracker from "../pages/TimeTracker";
import AiAssistantdiv from "../pages/AiAssistant";
import ExternalPrompt from "../../AiAssistant/ExternalPrompt";
import SidebarNav from "./SidebarNav";

import Calendardiv from "../pages/Calendar";
import Clientdiv from "../pages/Client";
import Organizationsdiv from "../pages/Organizations";
import Projectsdiv from "../pages/Projects";
import Reportsdiv from "../pages/Reports";
import Invoicesdiv from "../pages/Invoices";
import ExportJobsdiv from "../pages/ExportJobs";
import AdditionalCostsdiv from "../pages/AdditionalCosts";
import Admindiv from "../pages/Admin";
import AdminOrganizationsdiv from "../pages/AdminOrganizations";
import AdminAuditdiv from "../pages/AdminAudit";
import AdminIpsdiv from "../pages/AdminIps";
import AdminHolidaysdiv from "../pages/AdminHolidays";
import ApiKeysdiv from "../pages/ApiKeys";
import { useSelector, useDispatch } from "react-redux";
import { meApi, logoutUser, logoutApi } from "../../../Redux/Auth/Auth.actions";
import { listOrgsApi, selectOrg, listMembersApi } from "../../../Redux/Organizations/Org.actions";
import { listConnectionsApi } from "../../../Redux/AI/AI.actions";
import { isAdminOrOwner as computeIsAdminOrOwner } from "../../common/permissions";

const Slidebar = () => {
  const [expanded, setExpanded] = useState(false);
  const [showEditProfile, setShowEditProfile] = useState(false);
  // Which section of the profile modal to scroll to on open ("ai-subscriptions"
  // when the assistant sends the user there), or null.
  const [profileFocus, setProfileFocus] = useState(null);
  const openAiSubscriptions = () => {
    setProfileFocus("ai-subscriptions");
    setShowEditProfile(true);
  };
  const [showAndroidQr, setShowAndroidQr] = useState(false);
  const [showWebCli, setShowWebCli] = useState(false);
  const appVersion = useAppVersion();
  const androidDownloadUrl = appVersion
    ? process.env.REACT_APP_MOBILE_URL_PATTERN.replace("{version}", appVersion)
    : null;

  const handleclick = () => {
    setExpanded(!expanded);
  };

  const navigate = useNavigate();
  const dispatch = useDispatch<any>();
  const { theme, toggleTheme } = useTheme();
  const { locale, setLocale, t } = useI18n();
  const { user } = useSelector((state: any) => state.auth);
  const { organizations, currentOrgId, members } = useSelector((state: any) => state.organizations);
  const currentOrg = organizations.find((o) => o.id === currentOrgId);
  const isSuperuser = user.role === "superuser";
  const showInvoices = computeIsAdminOrOwner(user, members);

  useEffect(() => {
    if (currentOrgId) {
      dispatch(listMembersApi(currentOrgId, user.token));
    }
  }, [dispatch, currentOrgId, user.token]);

  useEffect(() => {
    if (!user.token) {
      navigate("/login");
      return;
    }
    dispatch(meApi(user.token));
    dispatch(listOrgsApi(user.token));
    dispatch(listConnectionsApi(user.token));
    // Depend on the token only: meApi syncs the profile (role, name, picture...)
    // into this same user object, so depending on the whole object would
    // re-trigger this effect on every successful sync, calling meApi again
    // in an infinite loop.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [user.token, dispatch, navigate]);

  // The account's own id isn't shown anywhere else in the UI, and it's what
  // the CLI, the API and the audit trail's subject filter all identify a
  // user by - so the profile menu is where it's reachable from.
  const handleCopyId = () => copyToClipboard(user.id, t);

  const handleLogout = async () => {
    // Tell the backend first so the sign-out lands in the audit trail; the
    // token is needed for that call and logoutUser drops it. It's
    // best-effort (logoutApi never throws): a failed call must not leave the
    // user stuck in a session they asked to end.
    await dispatch(logoutApi(user.token));
    dispatch(logoutUser());
    navigate("/login");
  };

  if (user.role === "disabled" || user.role === "ban") {
    return <DisabledNotice user={user} />;
  }

  return (
    <div className={styles.main}>
      <div className={styles.navbar}>
        <div className={styles.navbarleftmain}>
          <img src={logo} alt="cwclock logo" className={styles.logo} title={t("nav.cwclock")} />

          {organizations.length > 0 ? (
            <Dropdown
              title={t("nav.switchOrganization")}
              trigger={
                <>
                  {currentOrg?.picture && (
                    <img
                      src={currentOrg.picture}
                      alt=""
                      className={styles.orgAvatar}
                      style={{ objectPosition: `${currentOrg.pictureX ?? 50}% ${currentOrg.pictureY ?? 50}%` }}
                    />
                  )}
                  {currentOrg?.name}
                </>
              }
            >
              {(close) =>
                organizations.map((org) => (
                  <DropdownItem
                    key={org.id}
                    active={org.id === currentOrgId}
                    onClick={() => {
                      dispatch(selectOrg(org.id));
                      close();
                    }}
                  >
                    {org.picture && (
                      <img
                        src={org.picture}
                        alt=""
                        className={styles.orgAvatar}
                        style={{ objectPosition: `${org.pictureX ?? 50}% ${org.pictureY ?? 50}%` }}
                      />
                    )}
                    {org.name}
                  </DropdownItem>
                ))
              }
            </Dropdown>
          ) : (
            <Link className={styles.createOrgLink} to="/dashboard/organizations">
              {t("nav.createOrganization")}
            </Link>
          )}
        </div>

        <div className={styles.navbarrightmain}>
          {user.token ? (
            <>
            <Tooltip label={t("nav.documentation")} position="bottom">
              <a
                href={process.env[`REACT_APP_${locale.toUpperCase()}_DOCURL`] || process.env.REACT_APP_EN_DOCURL}
                target="_blank"
                rel="noopener noreferrer"
                className={styles.gitRepoLink}
              >
                <FaBook fontSize="18px" />
              </a>
            </Tooltip>
            <Tooltip label={t("nav.gitRepository")} position="bottom">
              <a
                href={process.env.REACT_APP_REPOURL}
                target="_blank"
                rel="noopener noreferrer"
                className={styles.gitRepoLink}
              >
                <FaGitAlt fontSize="18px" />
              </a>
            </Tooltip>
            <Tooltip label={t("nav.contactForm")} position="bottom">
              <Link to="/contact" className={styles.gitRepoLink}>
                <FaEnvelope fontSize="18px" />
              </Link>
            </Tooltip>
            {androidDownloadUrl && (
              <Tooltip label={t("nav.downloadAndroidApp")} position="bottom">
                {isAndroidDevice() ? (
                  <a href={androidDownloadUrl} className={styles.gitRepoLink}>
                    <FaAndroid fontSize="18px" />
                  </a>
                ) : (
                  <button
                    type="button"
                    className={`${styles.gitRepoLink} ${styles.androidButton}`}
                    onClick={() => setShowAndroidQr(true)}
                  >
                    <FaAndroid fontSize="18px" />
                  </button>
                )}
              </Tooltip>
            )}
            <Dropdown
              align="end"
              triggerClassName={styles.profileTrigger}
              trigger={
                user.picture ? (
                  <img
                    src={user.picture}
                    alt=""
                    className={styles.profileAvatar}
                    style={{ objectPosition: `${user.pictureX ?? 50}% ${user.pictureY ?? 50}%` }}
                  />
                ) : (
                  <FaUserCheck fontSize="18px" />
                )
              }
            >
              {(close) => (
                <>
                  <DropdownText>{memberLabel(user)}</DropdownText>
                  {(user.name || user.surname) && (
                    <DropdownText className={styles.profileEmail}>{user.email}</DropdownText>
                  )}
                  {user.id && (
                    <DropdownItem
                      onClick={() => {
                        handleCopyId();
                        close();
                      }}
                      title={user.id}
                    >
                      <FiCopy style={{ fontSize: "16px" }} />
                      {t("common.copyId")}
                    </DropdownItem>
                  )}
                  <DropdownItem
                    onClick={() => {
                      setShowEditProfile(true);
                      close();
                    }}
                    title={t("nav.editProfileTooltip")}
                  >
                    {t("nav.editProfile")}
                  </DropdownItem>
                  <Tooltip
                    label={theme === "dark" ? t("nav.switchToLightMode") : t("nav.switchToDarkMode")}
                    className={styles.menuItemTooltip}
                  >
                    <DropdownItem onClick={toggleTheme}>
                      {theme === "dark" ? (
                        <FiSun style={{ fontSize: "16px" }} />
                      ) : (
                        <FiMoon style={{ fontSize: "16px" }} />
                      )}
                      {theme === "dark" ? t("nav.lightMode") : t("nav.darkMode")}
                    </DropdownItem>
                  </Tooltip>
                  <DropdownText className={styles.languageLabel}>
                    <FiGlobe style={{ fontSize: "14px" }} /> {t("common.language")}
                  </DropdownText>
                  {LANGUAGES.map((lang) => (
                    <DropdownItem
                      key={lang.code}
                      active={lang.code === locale}
                      onClick={() => setLocale(lang.code)}
                      title={lang.label}
                    >
                      <span aria-hidden="true">{lang.flag}</span> {lang.label}
                    </DropdownItem>
                  ))}
                  <DropdownDivider />
                  {appVersion && (
                    <DropdownText className={styles.versionLabelWrap}>
                      <span className={styles.versionBadge}>v{appVersion}</span>
                    </DropdownText>
                  )}
                  <Tooltip label={t("nav.logout")} className={styles.menuItemTooltip}>
                    <DropdownItem onClick={handleLogout} className={styles.logoutItem}>
                      <FiLogOut style={{ fontSize: "16px" }} />
                    </DropdownItem>
                  </Tooltip>
                </>
              )}
            </Dropdown>
            </>
          ) : (
            <button className={styles.loginBtn} onClick={() => navigate("/login")} title={t("nav.goToLogin")}>
              {t("nav.login")}
            </button>
          )}
        </div>
      </div>

      <EditProfileModal
        show={showEditProfile}
        onClose={() => {
          setShowEditProfile(false);
          setProfileFocus(null);
        }}
        user={user}
        focusSection={profileFocus}
      />
      <AndroidQrModal show={showAndroidQr} onClose={() => setShowAndroidQr(false)} url={androidDownloadUrl} />
      <WebCliModal show={showWebCli} onClose={() => setShowWebCli(false)} />

      <div className={styles.Slideflex}>
        <div className={`${styles.sidebarCol} ${expanded ? styles.sidebarColExpanded : ""}`}>
          <Tooltip label={expanded ? t("nav.collapseSidebar") : t("nav.expandSidebar")} position="right" className={styles.toggleTooltip}>
            <button className={styles.sidebarToggle} onClick={handleclick}>
              {expanded ? <FaChevronLeft /> : <FaChevronRight />}
            </button>
          </Tooltip>
          <SidebarNav expanded={expanded} isSuperuser={isSuperuser} showInvoices={showInvoices} onOpenWebCli={() => setShowWebCli(true)} />
        </div>
        <div className={styles.pages}>
          <Routes>
            <Route path="/timetracker" element={<TimeTracker />}></Route>
            <Route
              path="/assistant"
              element={<AiAssistantdiv onOpenAiSubscriptions={openAiSubscriptions} />}
            ></Route>
            <Route path="/ai-prompt" element={<ExternalPrompt />}></Route>
            <Route path="/calendar" element={<Calendardiv />}></Route>
            <Route path="/reports" element={<Reportsdiv />}></Route>
            <Route path="/organizations" element={<Organizationsdiv />}></Route>
            <Route path="/clients" element={<Clientdiv />}></Route>
            <Route path="/projects" element={<Projectsdiv />}></Route>
            <Route path="/api-keys" element={<ApiKeysdiv />}></Route>
            {showInvoices && <Route path="/additional-costs" element={<AdditionalCostsdiv />}></Route>}
            {showInvoices && <Route path="/invoices" element={<Invoicesdiv />}></Route>}
            {showInvoices && <Route path="/export-jobs" element={<ExportJobsdiv />}></Route>}
            {isSuperuser && <Route path="/admin" element={<Admindiv />}></Route>}
            {isSuperuser && (
              <Route path="/admin/organizations" element={<AdminOrganizationsdiv />}></Route>
            )}
            {isSuperuser && <Route path="/admin/audit" element={<AdminAuditdiv />}></Route>}
            {isSuperuser && <Route path="/admin/holidays" element={<AdminHolidaysdiv />}></Route>}
            {isSuperuser && <Route path="/admin/ip-bans" element={<AdminIpsdiv />}></Route>}
          </Routes>
        </div>
      </div>
    </div>
  );
};

export default Slidebar;
