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

// AdditionalCostHandler manages additional costs: flat one-off amounts billed
// to a client for a given day, independent of any time record. At invoice
// generation each one in the billed client's period becomes an extra line (see
// report.AdditionalCostLineItems). Owner/admin-only, like invoices and the
// other billing screens — managing them sets what a client is billed.
type AdditionalCostHandler struct {
	auditor
	costs   *store.AdditionalCostStore
	clients *store.ClientStore
	disc    *notify.Discord // [COST] creation alert (optional)
}

func NewAdditionalCostHandler(costs *store.AdditionalCostStore, clients *store.ClientStore, audit *store.AuditStore) *AdditionalCostHandler {
	return &AdditionalCostHandler{auditor: newAuditor(audit), costs: costs, clients: clients}
}

// WithNotifier wires the Discord transport so a new cost posts a [COST] alert.
// Optional and best-effort.
func (h *AdditionalCostHandler) WithNotifier(disc *notify.Discord) *AdditionalCostHandler {
	h.disc = disc
	return h
}

type additionalCostPayload struct {
	ClientID string  `json:"clientId"`
	Label    string  `json:"label"`
	AmountHT float64 `json:"amountHT"`
	Day      string  `json:"day"`
}

func (p additionalCostPayload) fields() store.AdditionalCostFields {
	return store.AdditionalCostFields{Label: p.Label, AmountHT: p.AmountHT, Day: p.Day}
}

// auditCostDetail names a cost and the client it bills. The client is named
// rather than referenced: deleting a client takes its costs with it, so the id
// would be unresolvable exactly when the trail is read.
func (h *AdditionalCostHandler) auditCostDetail(ctx context.Context, c models.AdditionalCost) map[string]any {
	detail := map[string]any{"label": c.Label, "amountHT": c.AmountHT, "day": c.Day}
	if client, err := h.clients.FindByID(ctx, c.ClientID); err == nil {
		detail["client"] = client.Name
	}
	return detail
}

// ensureClientInOrg guards against attaching a cost to a client of another
// organization. Returns false (and writes the error) when the client is
// missing or belongs elsewhere.
func (h *AdditionalCostHandler) ensureClientInOrg(w http.ResponseWriter, r *http.Request, orgID, clientID string) bool {
	client, err := h.clients.FindByID(r.Context(), clientID)
	if err != nil {
		writeStoreError(w, err)
		return false
	}
	if client.OrganizationID != orgID {
		writeError(w, http.StatusBadRequest, "That client does not belong to this organization", CodeInvalidClientForOrg)
		return false
	}
	return true
}

func (h *AdditionalCostHandler) List(w http.ResponseWriter, r *http.Request) {
	orgID, _ := middleware.OrgIDFromContext(r.Context())

	costs, err := h.costs.List(r.Context(), orgID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, costs)
}

func (h *AdditionalCostHandler) Create(w http.ResponseWriter, r *http.Request) {
	orgID, _ := middleware.OrgIDFromContext(r.Context())

	var p additionalCostPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil || utils.IsBlank(p.ClientID) || utils.IsBlank(p.Label) || utils.IsBlank(p.Day) {
		writeError(w, http.StatusBadRequest, "Please add a clientId, a label and a day", CodeInvalidAdditionalCost)
		return
	}

	if !h.ensureClientInOrg(w, r, orgID, p.ClientID) {
		return
	}

	cost, err := h.costs.Create(r.Context(), orgID, p.ClientID, p.fields())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditAdditionalCostCreated, models.AuditSubjectAdditionalCost, cost.ID, h.auditCostDetail(r.Context(), cost))
	notifyDiscord(h.disc, fmt.Sprintf("[COST] :money_with_wings: label = %s, amountHT = %.2f, day = %s, client = %s, org = %s, by = %s", cost.Label, cost.AmountHT, cost.Day, p.ClientID, orgID, actingEmail(r)))
	writeJSON(w, http.StatusCreated, cost)
}

func (h *AdditionalCostHandler) Update(w http.ResponseWriter, r *http.Request) {
	orgID, _ := middleware.OrgIDFromContext(r.Context())
	id := chi.URLParam(r, "costId")

	var p additionalCostPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil || utils.IsBlank(p.Label) || utils.IsBlank(p.Day) {
		writeError(w, http.StatusBadRequest, "Please add a label and a day", CodeInvalidAdditionalCost)
		return
	}

	// Moving a cost to another client is allowed, but only to one of this
	// organization's clients.
	if utils.IsNotBlank(p.ClientID) && !h.ensureClientInOrg(w, r, orgID, p.ClientID) {
		return
	}

	cost, err := h.costs.Update(r.Context(), id, p.ClientID, p.fields())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditAdditionalCostUpdated, models.AuditSubjectAdditionalCost, id, h.auditCostDetail(r.Context(), cost))
	writeJSON(w, http.StatusOK, cost)
}

func (h *AdditionalCostHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "costId")

	// Described before the delete: afterwards nothing is left to say what was
	// removed.
	detail := map[string]any{}
	if cost, err := h.costs.FindByID(r.Context(), id); err == nil {
		detail = h.auditCostDetail(r.Context(), cost)
	}

	if err := h.costs.Delete(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditAdditionalCostDeleted, models.AuditSubjectAdditionalCost, id, detail)
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}
