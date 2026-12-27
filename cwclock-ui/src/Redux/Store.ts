import { legacy_createStore, combineReducers, applyMiddleware } from "redux";
import { TaskReducer } from "./Tasks/TaskReducer";
import { CalendarReducer } from "./Calendar/Calendar.reducer";
import { AuthReducer } from "./Auth/Auth.Reducer";
import { OrgReducer } from "./Organizations/Org.reducer";
import { ClientReducer } from "./Clients/Client.reducer";
import { ProjectReducer } from "./Projects/Project.reducer";
import { TaskTypeReducer } from "./TaskTypes/TaskType.reducer";
import { AdminReducer } from "./Admin/Admin.reducer";
import { ReportReducer } from "./Reports/Report.reducer";
import { ApiKeyReducer } from "./ApiKeys/ApiKey.reducer";
import { InvoiceReducer } from "./Invoices/Invoice.reducer";
import ExportJobReducer from "./ExportJobs/ExportJob.reducer";
import AdditionalCostReducer from "./AdditionalCosts/AdditionalCost.reducer";
import { AIReducer } from "./AI/AI.reducer";
import thunk from "redux-thunk";

const rootRuducer = combineReducers({
  tasks: TaskReducer,
  calendar: CalendarReducer,
  auth: AuthReducer,
  organizations: OrgReducer,
  clients: ClientReducer,
  projects: ProjectReducer,
  taskTypes: TaskTypeReducer,
  admin: AdminReducer,
  reports: ReportReducer,
  apiKeys: ApiKeyReducer,
  invoices: InvoiceReducer,
  exportJobs: ExportJobReducer,
  additionalCosts: AdditionalCostReducer,
  ai: AIReducer,
});

export const Store = legacy_createStore(rootRuducer, applyMiddleware(thunk));
