package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
)

// AdditionalCost mirrors cwclock-api's models.AdditionalCost: a flat one-off
// amount billed to a client for a given day, turned into an extra invoice line
// at generation.
type AdditionalCost struct {
	ID             string  `json:"id"`
	OrganizationID string  `json:"organizationId"`
	ClientID       string  `json:"clientId"`
	Label          string  `json:"label"`
	AmountHT       float64 `json:"amountHT"`
	Day            string  `json:"day"`
	CreatedAt      string  `json:"createdAt"`
	UpdatedAt      string  `json:"updatedAt"`
}

// AdditionalCostPayload mirrors cwclock-api's additionalCostPayload. ClientID
// is required by Create and optional by Update (as a reassignment).
type AdditionalCostPayload struct {
	ClientID string  `json:"clientId,omitempty"`
	Label    string  `json:"label"`
	AmountHT float64 `json:"amountHT"`
	Day      string  `json:"day"`
}

func additionalCostsPath(orgID string) string {
	return "/organizations/" + url.PathEscape(orgID) + "/additional-costs"
}

func additionalCostPath(orgID string, id string) string {
	return additionalCostsPath(orgID) + "/" + url.PathEscape(id)
}

func (c *Client) ListAdditionalCosts(orgID string) ([]AdditionalCost, error) {
	responseBody, err := c.httpRequest(additionalCostsPath(orgID), "GET", bytes.Buffer{})
	if err != nil {
		return nil, err
	}
	defer responseBody.Close()

	var costs []AdditionalCost
	if err := json.NewDecoder(responseBody).Decode(&costs); err != nil {
		return nil, fmt.Errorf("failed to decode additional costs response: %w", err)
	}
	return costs, nil
}

func (c *Client) CreateAdditionalCost(orgID string, payload AdditionalCostPayload) (AdditionalCost, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return AdditionalCost{}, err
	}

	var body bytes.Buffer
	body.Write(encoded)

	responseBody, err := c.httpRequest(additionalCostsPath(orgID), "POST", body)
	if err != nil {
		return AdditionalCost{}, err
	}
	defer responseBody.Close()

	var cost AdditionalCost
	if err := json.NewDecoder(responseBody).Decode(&cost); err != nil {
		return AdditionalCost{}, fmt.Errorf("failed to decode created additional cost response: %w", err)
	}
	return cost, nil
}

func (c *Client) UpdateAdditionalCost(orgID string, id string, payload AdditionalCostPayload) (AdditionalCost, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return AdditionalCost{}, err
	}

	var body bytes.Buffer
	body.Write(encoded)

	responseBody, err := c.httpRequest(additionalCostPath(orgID, id), "PUT", body)
	if err != nil {
		return AdditionalCost{}, err
	}
	defer responseBody.Close()

	var cost AdditionalCost
	if err := json.NewDecoder(responseBody).Decode(&cost); err != nil {
		return AdditionalCost{}, fmt.Errorf("failed to decode updated additional cost response: %w", err)
	}
	return cost, nil
}

func (c *Client) DeleteAdditionalCost(orgID string, id string) error {
	responseBody, err := c.httpRequest(additionalCostPath(orgID, id), "DELETE", bytes.Buffer{})
	if err != nil {
		return err
	}
	defer responseBody.Close()

	_, err = io.ReadAll(responseBody)
	return err
}
