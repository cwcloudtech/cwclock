import React, { useRef, useState, useEffect } from "react";
import { useDispatch, useSelector } from "react-redux";
import { FiCalendar, FiUpload, FiGrid } from "react-icons/fi";
import styles from "./Styles/TaskInput.module.css";
import useTimer from "./useTimer";
import useDateHook from "./useDateHook";
import { postTasksApi, startTask, clearResume } from "../../Redux/Tasks/Task.actions";
import useTime from "./useTime";
import ProjectTaskSelect from "./ProjectTaskSelect";
import CreateProjectModal from "../common/CreateProjectModal";
import TaskTypeModal from "../common/TaskTypeModal";
import Tooltip from "../common/Tooltip";
import padTimeString from "../common/padTimeString";
import FillWorkingDaysModal from "./FillWorkingDaysModal";
import { useI18n } from "../../i18n/I18nContext";

const TaskInput = ({ isAdminOrOwner, onImportClick }: any) => {
  const { t } = useI18n();
  const { timerOn, sec, min, hrs, handleTimer, startFresh } = useTimer();
  const { hours, minutes, seconds } = useDateHook();
  const { hours2, minutes2, seconds2 } = useTime();
  const [name, setName] = useState("");
  const [projectId, setProjectId] = useState("");
  const [allDayDate, setAllDayDate] = useState("");
  const [showFill, setShowFill] = useState(false);
  const [showCreateProject, setShowCreateProject] = useState(false);
  const [taskModal, setTaskModal] = useState({ show: false, presetProjectId: "" });
  const allDayInputRef = useRef(null);
  const { start, resumeRequest } = useSelector((state: any) => state.tasks);
  const { user } = useSelector((state: any) => state.auth);
  const { currentOrgId } = useSelector((state: any) => state.organizations);
  const { projects } = useSelector((state: any) => state.projects);
  const { clients } = useSelector((state: any) => state.clients);
  const { taskTypes } = useSelector((state: any) => state.taskTypes);
  const dispatch = useDispatch<any>();

  // handleAllDayDate creates an all-day time entry on the picked day for the
  // currently selected project, as soon as a date is chosen - no separate
  // "create" click needed (ai-instruct-60).
  const handleAllDayDate = (e) => {
    const day = e.target.value;
    setAllDayDate(day);
    if (!day) return;
    const project = projects.find((p) => p.id === projectId);
    if (!project) return;
    const taskObj = {
      text: name || project.name,
      day,
      allDay: true,
      clientId: project.clientId,
      projectId: project.id,
    };
    dispatch(postTasksApi(taskObj, currentOrgId, user.token));
    setAllDayDate("");
  };

  // Opens the (visually hidden) native date input's picker from the icon
  // button - showPicker() is the modern, no-visible-input way to trigger it;
  // .click() is the fallback for browsers that don't support it yet.
  const openAllDayPicker = () => {
    const el = allDayInputRef.current;
    if (!el) return;
    if (el.showPicker) {
      el.showPicker();
    } else {
      el.click();
    }
  };

  const handleSubmit = () => {
    if (timerOn) {
      const project = projects.find((p) => p.id === projectId);
      if (!project) {
        return;
      }
      let taskObj = {
        text: name || project.name,
        day: new Date().toISOString().slice(0, 10),
        start: start,
        end: padTimeString(`${hours2}:${minutes2}:${seconds2}`),
        allDay: false,
        clientId: project.clientId,
        projectId: project.id,
      };
      dispatch(postTasksApi(taskObj, currentOrgId, user.token));
      handleTimer();
    } else {
      handleTimer();
      dispatch(startTask(padTimeString(`${hours}:${minutes}:${seconds}`)));
    }
  };

  // The "play" button on a past entry (TaskComponent) drops a resumeRequest in
  // the store; here we prefill the composer with its label + project and start
  // the chrono, so stopping it later logs a fresh entry today for that task.
  // If a timer is already running we close its segment first (same as pressing
  // Stop, so no in-progress time is lost) and leave the request in place: that
  // post flips isLoading, which remounts this composer with the timer off, and
  // the start branch below then runs on the picked task.
  useEffect(() => {
    if (!resumeRequest) return;
    if (timerOn) {
      const prevProject = projects.find((p) => p.id === projectId);
      if (prevProject) {
        dispatch(
          postTasksApi(
            {
              text: name || prevProject.name,
              day: new Date().toISOString().slice(0, 10),
              start: start,
              end: padTimeString(`${hours2}:${minutes2}:${seconds2}`),
              allDay: false,
              clientId: prevProject.clientId,
              projectId: prevProject.id,
            },
            currentOrgId,
            user.token
          )
        );
      }
      handleTimer();
      return;
    }
    setName(resumeRequest.text || "");
    setProjectId(resumeRequest.projectId || "");
    startFresh();
    dispatch(startTask(padTimeString(`${hours}:${minutes}:${seconds}`)));
    dispatch(clearResume());
    window.scrollTo({ top: 0, behavior: "smooth" });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resumeRequest, timerOn]);

  return (
    <div className={styles.Task}>
      <div className={styles.Desc}>
        <input
          className={styles.textInput}
          type="text"
          placeholder={t("timeTracker.whatAreYouWorkingOn")}
          title={t("timeTracker.whatAreYouWorkingOn")}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <ProjectTaskSelect
          className={styles.Projects}
          label={t("timeTracker.project")}
          placeholder={t("timeTracker.project")}
          projects={projects}
          clients={clients}
          taskTypes={taskTypes}
          value={projectId}
          onPickProject={setProjectId}
          onPickTask={(pickedProjectId, taskName) => {
            setProjectId(pickedProjectId);
            setName(taskName);
          }}
          onAddProject={isAdminOrOwner ? () => setShowCreateProject(true) : undefined}
          onAddTask={
            isAdminOrOwner ? (project) => setTaskModal({ show: true, presetProjectId: project.id }) : undefined
          }
          disabled={timerOn}
        />
        <div className={styles.Timer}>
          <span className={styles.clock} title={t("timeTracker.elapsedTime")}>
            {hrs < 10 ? "0" + hrs : hrs}:{min < 10 ? "0" + min : min}:
            {sec < 10 ? "0" + sec : sec}
          </span>
          <button
            className={timerOn ? styles.Red : styles.Blue}
            onClick={handleSubmit}
            disabled={!projectId}
            title={timerOn ? t("timeTracker.stopTimer") : t("timeTracker.startTimer")}
          >
            {timerOn ? t("timeTracker.stop") : t("timeTracker.start")}
          </button>
          {isAdminOrOwner && (
            <Tooltip label={t("timeTracker.importCsvTitle")} position="bottom">
              <button
                type="button"
                className={styles.AllDayIconBtn}
                onClick={onImportClick}
                aria-label={t("timeTracker.importCsvTitle")}
              >
                <FiUpload fontSize="16px" />
              </button>
            </Tooltip>
          )}
          <input
            ref={allDayInputRef}
            type="date"
            className={styles.AllDayPickerHidden}
            value={allDayDate}
            onChange={handleAllDayDate}
            disabled={!projectId || timerOn}
            aria-hidden="true"
            tabIndex={-1}
          />
          <Tooltip label={t("timeTracker.allDay")} position="bottom">
            <button
              type="button"
              className={styles.AllDayIconBtn}
              onClick={openAllDayPicker}
              disabled={!projectId || timerOn}
              aria-label={t("timeTracker.allDay")}
            >
              <FiCalendar fontSize="16px" />
            </button>
          </Tooltip>
          {/* Fill every working day in a range (skipping weekends & holidays)
              for a client/project — its own modal picks them, so unlike the
              all-day button it needs no selected project. */}
          <Tooltip label={t("timeTracker.fillWorkingDays")} position="bottom">
            <button
              type="button"
              className={styles.AllDayIconBtn}
              onClick={() => setShowFill(true)}
              disabled={timerOn}
              aria-label={t("timeTracker.fillWorkingDays")}
            >
              <FiGrid fontSize="16px" />
            </button>
          </Tooltip>
        </div>
      </div>
      <FillWorkingDaysModal show={showFill} onClose={() => setShowFill(false)} />
      <CreateProjectModal
        show={showCreateProject}
        onClose={() => setShowCreateProject(false)}
        onCreated={(project) => project && setProjectId(project.id)}
        orgId={currentOrgId}
        token={user.token}
      />
      <TaskTypeModal
        show={taskModal.show}
        onClose={() => setTaskModal({ show: false, presetProjectId: "" })}
        presetProjectId={taskModal.presetProjectId}
        onSaved={(task) => {
          if (!task) return;
          setProjectId(task.projectId);
          setName(task.name);
        }}
        orgId={currentOrgId}
        token={user.token}
      />
    </div>
  );
};

export default TaskInput;
