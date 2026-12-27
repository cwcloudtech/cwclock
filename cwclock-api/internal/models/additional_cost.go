package models

import "time"

// AdditionalCost is a flat, one-off amount billed to a client for a given day,
// independent of any time record. Like a time entry it carries the day it is
// entered for (its billing period) and is managed with the same
// create/edit/delete UX. At invoice generation, every additional cost of the
// billed client whose day falls in the selected period becomes one invoice
// line: "Additional cost - {label}", quantity 1, its HT amount (see
// report.AdditionalCostLineItems).
type AdditionalCost struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organizationId"`
	ClientID       string    `json:"clientId"`
	Label          string    `json:"label"`
	AmountHT       float64   `json:"amountHT"`
	Day            string    `json:"day"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
