import {
  AdditionalCostLOADING,
  AdditionalCostERROR,
  AdditionalCostListSUCCESS,
  AdditionalCostCreateSUCCESS,
  AdditionalCostUpdateSUCCESS,
  AdditionalCostDeleteSUCCESS,
} from "./AdditionalCost.types";

const initialState = {
  additionalCosts: [],
  isLoading: false,
  error: null,
};

const AdditionalCostReducer = (state = initialState, action) => {
  switch (action.type) {
    case AdditionalCostLOADING:
      return {
        ...state,
        isLoading: true,
        error: null,
      };
    case AdditionalCostERROR:
      return {
        ...state,
        isLoading: false,
        error: action.payload,
      };
    case AdditionalCostListSUCCESS:
      return {
        ...state,
        additionalCosts: action.payload,
        isLoading: false,
        error: null,
      };
    case AdditionalCostCreateSUCCESS:
      return {
        ...state,
        additionalCosts: [action.payload, ...state.additionalCosts],
        isLoading: false,
        error: null,
      };
    case AdditionalCostUpdateSUCCESS:
      return {
        ...state,
        additionalCosts: state.additionalCosts.map((cost) =>
          cost.id === action.payload.id ? action.payload : cost
        ),
        isLoading: false,
        error: null,
      };
    case AdditionalCostDeleteSUCCESS:
      return {
        ...state,
        additionalCosts: state.additionalCosts.filter((cost) => cost.id !== action.payload),
        isLoading: false,
        error: null,
      };
    default:
      return state;
  }
};

export default AdditionalCostReducer;
