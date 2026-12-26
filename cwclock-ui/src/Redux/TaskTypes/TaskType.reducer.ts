import {
  TaskTypeLOADING,
  TaskTypeERROR,
  TaskTypeListSUCCESS,
  TaskTypeCreateSUCCESS,
  TaskTypeUpdateSUCCESS,
  TaskTypeDeleteSUCCESS,
} from "./TaskType.types";

const initialstate = {
  taskTypes: [],
  isLoading: false,
  isError: false,
};

export const TaskTypeReducer = (state = initialstate, { type, payload }: any) => {
  switch (type) {
    case TaskTypeLOADING: {
      return { ...state, isLoading: true };
    }
    case TaskTypeERROR: {
      return { ...state, isLoading: false, isError: true };
    }
    case TaskTypeListSUCCESS: {
      return { ...state, taskTypes: Array.isArray(payload) ? payload : [], isLoading: false };
    }
    case TaskTypeCreateSUCCESS: {
      return { ...state, taskTypes: [...state.taskTypes, payload], isLoading: false };
    }
    case TaskTypeUpdateSUCCESS: {
      const taskTypes = state.taskTypes.map((tk) => (tk.id === payload.id ? payload : tk));
      return { ...state, taskTypes, isLoading: false };
    }
    case TaskTypeDeleteSUCCESS: {
      const taskTypes = state.taskTypes.filter((tk) => tk.id !== payload);
      return { ...state, taskTypes, isLoading: false };
    }
    default: {
      return state;
    }
  }
};
