package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"cwclock-api/internal/models"
)

type AdditionalCostStore struct {
	pool *pgxpool.Pool
}

func NewAdditionalCostStore(pool *pgxpool.Pool) *AdditionalCostStore {
	return &AdditionalCostStore{pool: pool}
}

type additionalCostData struct {
	Label    string  `json:"label"`
	AmountHT float64 `json:"amountHT"`
	Day      string  `json:"day"`
}

// AdditionalCostFields holds the editable, non-relational fields of a cost.
type AdditionalCostFields struct {
	Label    string
	AmountHT float64
	Day      string
}

func scanAdditionalCost(row pgx.Row) (models.AdditionalCost, error) {
	var c models.AdditionalCost
	var raw []byte
	if err := row.Scan(&c.ID, &c.OrganizationID, &c.ClientID, &raw, &c.CreatedAt, &c.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.AdditionalCost{}, ErrNotFound
		}
		return models.AdditionalCost{}, err
	}
	var d additionalCostData
	if err := json.Unmarshal(raw, &d); err != nil {
		return models.AdditionalCost{}, err
	}
	c.Label = d.Label
	c.AmountHT = d.AmountHT
	c.Day = d.Day
	return c, nil
}

func (s *AdditionalCostStore) Create(ctx context.Context, orgID, clientID string, f AdditionalCostFields) (models.AdditionalCost, error) {
	data, err := json.Marshal(additionalCostData{Label: f.Label, AmountHT: f.AmountHT, Day: f.Day})
	if err != nil {
		return models.AdditionalCost{}, err
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO additional_costs (organization_id, client_id, data)
		VALUES ($1, $2, $3)
		RETURNING id, organization_id, client_id, data, created_at, updated_at
	`, orgID, clientID, data)
	return scanAdditionalCost(row)
}

func (s *AdditionalCostStore) FindByID(ctx context.Context, id string) (models.AdditionalCost, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, organization_id, client_id, data, created_at, updated_at
		FROM additional_costs WHERE id = $1
	`, id)
	return scanAdditionalCost(row)
}

// List returns an organization's additional costs, most recent day first.
func (s *AdditionalCostStore) List(ctx context.Context, orgID string) ([]models.AdditionalCost, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, organization_id, client_id, data, created_at, updated_at
		FROM additional_costs WHERE organization_id = $1
		ORDER BY data->>'day' DESC, created_at DESC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	costs := []models.AdditionalCost{}
	for rows.Next() {
		c, err := scanAdditionalCost(rows)
		if err != nil {
			return nil, err
		}
		costs = append(costs, c)
	}
	return costs, rows.Err()
}

// ListForInvoice returns a client's additional costs whose day falls within
// [start, end] (inclusive, "YYYY-MM-DD") - the ones an invoice generated for
// that client and period must bill as extra lines.
func (s *AdditionalCostStore) ListForInvoice(ctx context.Context, orgID, clientID, start, end string) ([]models.AdditionalCost, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, organization_id, client_id, data, created_at, updated_at
		FROM additional_costs
		WHERE organization_id = $1 AND client_id = $2
		  AND data->>'day' >= $3 AND data->>'day' <= $4
		ORDER BY data->>'day' ASC, created_at ASC
	`, orgID, clientID, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	costs := []models.AdditionalCost{}
	for rows.Next() {
		c, err := scanAdditionalCost(rows)
		if err != nil {
			return nil, err
		}
		costs = append(costs, c)
	}
	return costs, rows.Err()
}

// Update overwrites a cost's fields, optionally moving it to another client of
// the same organization (a non-empty clientID; the caller must have authorized
// the reassignment).
func (s *AdditionalCostStore) Update(ctx context.Context, id, clientID string, f AdditionalCostFields) (models.AdditionalCost, error) {
	data, err := json.Marshal(additionalCostData{Label: f.Label, AmountHT: f.AmountHT, Day: f.Day})
	if err != nil {
		return models.AdditionalCost{}, err
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE additional_costs
		SET data = $2,
		    client_id = COALESCE(NULLIF($3, '')::uuid, client_id),
		    updated_at = now()
		WHERE id = $1
		RETURNING id, organization_id, client_id, data, created_at, updated_at
	`, id, data, clientID)
	return scanAdditionalCost(row)
}

func (s *AdditionalCostStore) Delete(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM additional_costs WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
