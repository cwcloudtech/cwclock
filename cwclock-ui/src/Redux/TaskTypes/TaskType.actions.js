import axios from "axios";
import { toast } from "react-toastify";
import {
  TaskTypeLOADING,
  TaskTypeERROR,
  TaskTypeListSUCCESS,
  TaskTypeCreateSUCCESS,
  TaskTypeUpdateSUCCESS,
  TaskTypeDeleteSUCCESS,
} from "./TaskType.types";
import toastOptions from "../toastOptions";
import { translate, getStoredLocale } from "../../i18n/translate";

const ENDPOINT = `${process.env.REACT_APP_APIURL}/v1/organizations/`;

const authConfig = (token) => ({ headers: { Authorization: `Bearer ${token}` } });

export const listTaskTypesApi = (orgId, token) => async (dispatch) => {
  dispatch({ type: TaskTypeLOADING });
  try {
    const { data } = await axios.get(`${ENDPOINT}${orgId}/tasks/`, authConfig(token));
    dispatch({ type: TaskTypeListSUCCESS, payload: data });
    return data;
  } catch (e) {
    dispatch({ type: TaskTypeERROR });
  }
};

export const createTaskTypeApi = (orgId, projectId, name, token) => async (dispatch) => {
  dispatch({ type: TaskTypeLOADING });
  try {
    const { data } = await axios.post(
      `${ENDPOINT}${orgId}/projects/${projectId}/tasks`,
      { name },
      authConfig(token)
    );
    dispatch({ type: TaskTypeCreateSUCCESS, payload: data });
    toast.success(translate(getStoredLocale(), "toasts.taskCreated"), toastOptions);
    return data;
  } catch (e) {
    dispatch({ type: TaskTypeERROR });
    throw e;
  }
};

export const updateTaskTypeApi = (orgId, taskId, projectId, name, token) => async (dispatch) => {
  dispatch({ type: TaskTypeLOADING });
  try {
    const { data } = await axios.put(
      `${ENDPOINT}${orgId}/tasks/${taskId}`,
      { projectId, name },
      authConfig(token)
    );
    dispatch({ type: TaskTypeUpdateSUCCESS, payload: data });
    toast.success(translate(getStoredLocale(), "toasts.taskUpdated"), toastOptions);
    return data;
  } catch (e) {
    dispatch({ type: TaskTypeERROR });
    throw e;
  }
};

export const deleteTaskTypeApi = (orgId, taskId, token) => async (dispatch) => {
  dispatch({ type: TaskTypeLOADING });
  try {
    await axios.delete(`${ENDPOINT}${orgId}/tasks/${taskId}`, authConfig(token));
    dispatch({ type: TaskTypeDeleteSUCCESS, payload: taskId });
    toast.success(translate(getStoredLocale(), "toasts.taskDeleted"), toastOptions);
  } catch (e) {
    dispatch({ type: TaskTypeERROR });
    throw e;
  }
};
