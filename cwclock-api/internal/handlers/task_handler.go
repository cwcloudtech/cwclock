package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"cwclock-api/internal/middleware"
	"cwclock-api/internal/models"
	"cwclock-api/internal/notify"
	"cwclock-api/internal/store"
	"cwclock-api/internal/utils"
)

// TaskHandler manages task types ("tasks" in the UI): reusable label templates
// attached to a project. They carry no time; picking one only pre-fills a
// record's label (see models/task.go).
type TaskHandler struct {
	auditor
	tasks    *store.TaskStore
	projects *store.ProjectStore
	disc     *notify.Discord // [TASK] creation alert (optional)
}

func NewTaskHandler(tasks *store.TaskStore, projects *store.ProjectStore, audit *store.AuditStore) *TaskHandler {
	return &TaskHandler{auditor: newAuditor(audit), tasks: tasks, projects: projects}
}

// WithNotifier wires the Discord transport so a new task posts a [TASK] alert.
// Optional and best-effort.
func (h *TaskHandler) WithNotifier(disc *notify.Discord) *TaskHandler {
	h.disc = disc
	return h
}

type taskPayload struct {
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
}

// auditTaskDetail names a task type and the project it templates labels for.
// The project is named rather than referenced: deleting a project takes its
// tasks with it, so the id would be unresolvable exactly when it matters.
func (h *TaskHandler) auditTaskDetail(ctx context.Context, tk models.Task) map[string]any {
	detail := map[string]any{"name": tk.Name}
	if project, err := h.projects.FindByID(ctx, tk.ProjectID); err == nil {
		detail["project"] = project.Name
	}
	return detail
}

// ensureProjectInOrg guards against attaching a task to a project of another
// organization. Returns false (and writes the error) when the project is
// missing or belongs elsewhere.
func (h *TaskHandler) ensureProjectInOrg(w http.ResponseWriter, r *http.Request, orgID, projectID string) bool {
	project, err := h.projects.FindByID(r.Context(), projectID)
	if err != nil {
		writeStoreError(w, err)
		return false
	}
	if project.OrganizationID != orgID {
		writeError(w, http.StatusBadRequest, "That project does not belong to this organization", CodeInvalidProjectForOrg)
		return false
	}
	return true
}

func (h *TaskHandler) List(w http.ResponseWriter, r *http.Request) {
	orgID, _ := middleware.OrgIDFromContext(r.Context())
	projectID := r.URL.Query().Get("projectId")

	tasks, err := h.tasks.List(r.Context(), orgID, projectID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (h *TaskHandler) Create(w http.ResponseWriter, r *http.Request) {
	orgID, _ := middleware.OrgIDFromContext(r.Context())
	projectID := chi.URLParam(r, "projectId")

	var p taskPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil || utils.IsBlank(p.Name) {
		writeError(w, http.StatusBadRequest, "Please add a name field", CodeNameRequired)
		return
	}

	if !h.ensureProjectInOrg(w, r, orgID, projectID) {
		return
	}

	task, err := h.tasks.Create(r.Context(), orgID, projectID, p.Name)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditTaskCreated, models.AuditSubjectTask, task.ID, h.auditTaskDetail(r.Context(), task))
	notifyDiscord(h.disc, fmt.Sprintf("[TASK] :label: name = %s, id = %s, project = %s, org = %s, by = %s", task.Name, task.ID, projectID, orgID, actingEmail(r)))
	writeJSON(w, http.StatusCreated, task)
}

func (h *TaskHandler) Update(w http.ResponseWriter, r *http.Request) {
	orgID, _ := middleware.OrgIDFromContext(r.Context())
	id := chi.URLParam(r, "taskId")

	var p taskPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil || utils.IsBlank(p.Name) {
		writeError(w, http.StatusBadRequest, "Please add a name field", CodeNameRequired)
		return
	}

	if utils.IsNotBlank(p.ProjectID) && !h.ensureProjectInOrg(w, r, orgID, p.ProjectID) {
		return
	}

	task, err := h.tasks.Update(r.Context(), id, p.ProjectID, p.Name)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditTaskUpdated, models.AuditSubjectTask, id, h.auditTaskDetail(r.Context(), task))
	writeJSON(w, http.StatusOK, task)
}

func (h *TaskHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "taskId")

	// Described before the delete: afterwards nothing is left to say what was
	// removed.
	detail := map[string]any{}
	if task, err := h.tasks.FindByID(r.Context(), id); err == nil {
		detail = h.auditTaskDetail(r.Context(), task)
	}

	if err := h.tasks.Delete(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditTaskDeleted, models.AuditSubjectTask, id, detail)
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}
