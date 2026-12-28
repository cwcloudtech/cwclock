import axios from "axios";
import { toast } from "react-toastify";
import {
  AdditionalCostLOADING,
  AdditionalCostERROR,
  AdditionalCostListSUCCESS,
  AdditionalCostCreateSUCCESS,
  AdditionalCostUpdateSUCCESS,
  AdditionalCostDeleteSUCCESS,
} from "./AdditionalCost.types";
import toastOptions from "../toastOptions";
import { translate, getStoredLocale, apiErrorMessage } from "../../i18n/translate";

export const listAdditionalCostsApi = (orgId, token) => async (dispatch) => {
  dispatch({ type: AdditionalCostLOADING });
  try {
    const { data } = await axios.get(`${process.env.REACT_APP_APIURL}/v1/organizations/${orgId}/additional-costs`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    dispatch({ type: AdditionalCostListSUCCESS, payload: data || [] });
  } catch (e) {
    dispatch({ type: AdditionalCostERROR });
    toast.error(apiErrorMessage(e, getStoredLocale()), toastOptions);
  }
};

// fetchLatestAdditionalCostDayApi resolves the organization's most recent
// additional-cost day ("YYYY-MM-DD"), or null when there are none. The list
// endpoint orders by day DESC, so the first item carries the latest day.
// Doesn't touch the shared list state (unlike listAdditionalCostsApi): it's a
// lookup the invoice screen uses to extend its default period end past the
// last time entry, so a freshly-added cost (dated today) still falls inside
// the billed period instead of being silently left off the invoice.
export const fetchLatestAdditionalCostDayApi = (orgId, token) => async () => {
  try {
    const { data } = await axios.get(`${process.env.REACT_APP_APIURL}/v1/organizations/${orgId}/additional-costs`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    return data?.[0]?.day ?? null;
  } catch (e) {
    return null;
  }
};

export const createAdditionalCostApi = (orgId, costData, token) => async (dispatch) => {
  dispatch({ type: AdditionalCostLOADING });
  try {
    const { data } = await axios.post(`${process.env.REACT_APP_APIURL}/v1/organizations/${orgId}/additional-costs/`, costData, {
      headers: { Authorization: `Bearer ${token}` },
    });
    dispatch({ type: AdditionalCostCreateSUCCESS, payload: data });
    toast.success(translate(getStoredLocale(), "additionalCosts.createdSuccessfully"), toastOptions);
    return data;
  } catch (e) {
    dispatch({ type: AdditionalCostERROR });
    toast.error(apiErrorMessage(e, getStoredLocale()), toastOptions);
    throw e;
  }
};

export const updateAdditionalCostApi = (orgId, costId, costData, token) => async (dispatch) => {
  dispatch({ type: AdditionalCostLOADING });
  try {
    const { data } = await axios.put(`${process.env.REACT_APP_APIURL}/v1/organizations/${orgId}/additional-costs/${costId}`, costData, {
      headers: { Authorization: `Bearer ${token}` },
    });
    dispatch({ type: AdditionalCostUpdateSUCCESS, payload: data });
    toast.success(translate(getStoredLocale(), "additionalCosts.updatedSuccessfully"), toastOptions);
    return data;
  } catch (e) {
    dispatch({ type: AdditionalCostERROR });
    toast.error(apiErrorMessage(e, getStoredLocale()), toastOptions);
    throw e;
  }
};

export const deleteAdditionalCostApi = (orgId, costId, token) => async (dispatch) => {
  dispatch({ type: AdditionalCostLOADING });
  try {
    await axios.delete(`${process.env.REACT_APP_APIURL}/v1/organizations/${orgId}/additional-costs/${costId}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    dispatch({ type: AdditionalCostDeleteSUCCESS, payload: costId });
    toast.success(translate(getStoredLocale(), "additionalCosts.deletedSuccessfully"), toastOptions);
  } catch (e) {
    dispatch({ type: AdditionalCostERROR });
    toast.error(apiErrorMessage(e, getStoredLocale()), toastOptions);
    throw e;
  }
};
